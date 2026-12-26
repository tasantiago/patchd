// Package coverage diz quem está sem o agente (docs/cobertura.md): confere o parque contra uma lista de computadores (o AD, o ITSM, o patrimônio) e
// contra o que as outras fontes viram (a Trend, a rede), e separa o agente parado do computador desligado.
package coverage

import (
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/tasantiago/patchd/internal/patrimonio"
	"github.com/tasantiago/patchd/internal/texto"
)

// Item é um computador da lista. Tem ao menos um dos três: o nome, o serial ou o tombo.
type Item struct {
	Name     string     `json:"name,omitempty"` // curto, sem o domínio
	Serial   string     `json:"serial,omitempty"`
	Tombo    string     `json:"tombo,omitempty"`
	System   string     `json:"system,omitempty"`
	LastUsed *time.Time `json:"last_used,omitempty"` // o último uso que a lista diz (o último logon, no AD)
}

// Label é o computador como a tela o chama.
func (i Item) Label() string {
	switch {
	case i.Name != "":
		return i.Name
	case i.Tombo != "":
		return "tombo " + i.Tombo
	}
	return "serial " + i.Serial
}

// Parsed é o arquivo lido.
type Parsed struct {
	Items      []Item
	Columns    []string // as colunas usadas, como estão no arquivo; vazio: sem cabeçalho
	Skipped    int      // linhas sem nome, serial nem tombo que sirvam
	Disabled   int      // contas desabilitadas no AD
	Duplicates int
}

// Limites do arquivo.
const (
	MaxBytes = 4 << 20
	MaxItems = 20000
)

// As colunas reconhecidas, na ordem em que valem: "Nome" pode ser o da pessoa, e o do computador vem antes. A comparação é sem acento, espaço
// nem pontuação.
var (
	nameColumns = []string{"nomedocomputador", "computador", "computername", "computer", "hostname", "nomedohost", "nomedamaquina", "maquina", "nomedoequipamento",
		"nomedodispositivo", "devicename", "endpointname", "endpoint", "host", "dnshostname", "name", "nome", "cn", "samaccountname", "dispositivo", "equipamento"}
	serialColumns  = []string{"serial", "serialnumber", "numerodeserie", "nserie", "ndeserie", "sn", "servicetag", "numeroserie"}
	tomboColumns   = []string{"tombo", "patrimonio", "numerodepatrimonio", "npatrimonio", "ndepatrimonio", "numerodotombo", "assettag", "tombamento"}
	systemColumns  = []string{"operatingsystem", "sistemaoperacional", "sistema", "so", "os", "osname"}
	usedColumns    = []string{"lastlogondate", "lastlogontimestamp", "lastlogon", "ultimologon", "datadoultimologon", "ultimoacesso", "ultimouso", "lastseen", "ultimocontato", "ultimaatividade"}
	enabledColumns = []string{"enabled", "habilitado", "ativo", "habilitada", "ativa"}
)

// ErrNoColumn: há um cabeçalho, e nenhuma coluna diz qual é o computador.
var ErrNoColumn = errors.New("não achei a coluna do computador: a primeira linha precisa ter Nome, Computador, Hostname, Name, Serial ou Tombo")

// Parse lê a lista: um nome por linha, um CSV com cabeçalho, ou as células copiadas de uma planilha. now serve às datas.
func Parse(r io.Reader, now time.Time) (Parsed, error) {
	data, err := io.ReadAll(io.LimitReader(r, MaxBytes+1))
	if err != nil {
		return Parsed{}, err
	}
	if len(data) > MaxBytes {
		return Parsed{}, fmt.Errorf("a lista passa de %d MB", MaxBytes>>20)
	}
	data, _ = texto.Decode(data)
	rows, err := split(string(data))
	if err != nil {
		return Parsed{}, err
	}
	if len(rows) == 0 {
		return Parsed{}, errors.New("a lista está vazia")
	}
	col := columnsOf(rows[0])
	var p Parsed
	if col.none() {
		if len(rows[0]) > 1 && !looksLikeNames(rows) {
			return Parsed{}, ErrNoColumn
		}
		col.name = 0
	} else {
		for _, i := range []int{col.name, col.serial, col.tombo, col.system, col.used, col.enabled} {
			if i >= 0 {
				p.Columns = append(p.Columns, clip(rows[0][i], 60))
			}
		}
		if rows = rows[1:]; col.name < 0 && col.serial < 0 && col.tombo < 0 {
			return Parsed{}, ErrNoColumn
		}
	}
	when := dateReader(rows, col.used, now)
	seen := map[string]int{}
	for _, rec := range rows {
		get := func(i int) string {
			if i < 0 || i >= len(rec) {
				return ""
			}
			return rec[i]
		}
		if v := fold(get(col.enabled)); v == "false" || v == "falso" || v == "nao" || v == "no" || v == "0" {
			p.Disabled++
			continue
		}
		it := Item{Name: ShortName(get(col.name)), Serial: serialKey(get(col.serial)), Tombo: patrimonio.Normalize(get(col.tombo)), System: clip(get(col.system), 80), LastUsed: when(get(col.used))}
		key := strings.ToLower(it.Name) + "\x00" + it.Serial + "\x00" + it.Tombo
		if key == "\x00\x00" {
			p.Skipped++
			continue
		}
		if i, dup := seen[key]; dup {
			p.Duplicates++
			if it.LastUsed != nil && (p.Items[i].LastUsed == nil || it.LastUsed.After(*p.Items[i].LastUsed)) {
				p.Items[i] = it
			}
			continue
		}
		if len(p.Items) == MaxItems {
			return Parsed{}, fmt.Errorf("a lista passa de %d computadores", MaxItems)
		}
		seen[key] = len(p.Items)
		p.Items = append(p.Items, it)
	}
	if len(p.Items) == 0 {
		return Parsed{}, errors.New("nenhuma linha da lista tem o nome, o serial ou o tombo de um computador")
	}
	return p, nil
}

// split separa as linhas e as colunas. O separador é o que mais aparece na primeira linha: tabulação (a planilha copiada), ponto e vírgula ou vírgula.
func split(text string) ([][]string, error) {
	text = strings.TrimLeft(strings.ReplaceAll(text, "\x00", ""), "\r\n\t ")
	first, _, _ := strings.Cut(text, "\n")
	if strings.HasPrefix(first, "#TYPE ") { // a primeira linha do Export-Csv sem -NoTypeInformation
		_, text, _ = strings.Cut(text, "\n")
		first, _, _ = strings.Cut(text, "\n")
	}
	sep, most := ',', 0
	for _, r := range "\t;," {
		if n := strings.Count(first, string(r)); n > most {
			sep, most = r, n
		}
	}
	cr := csv.NewReader(strings.NewReader(text))
	cr.Comma, cr.FieldsPerRecord, cr.LazyQuotes = sep, -1, true
	var out [][]string
	for {
		rec, err := cr.Read()
		if errors.Is(err, io.EOF) {
			return out, nil
		}
		if err != nil {
			line, _ := cr.FieldPos(0)
			return nil, fmt.Errorf("a linha %d não se lê como uma tabela", max(1, line))
		}
		if !slices.ContainsFunc(rec, func(s string) bool { return strings.TrimSpace(s) != "" }) {
			continue
		}
		if out = append(out, rec); len(out) > 5*MaxItems {
			return nil, fmt.Errorf("a lista passa de %d linhas", 5*MaxItems)
		}
	}
}

type columns struct{ name, serial, tombo, system, used, enabled int }

// none: a primeira linha não é um cabeçalho.
func (c columns) none() bool { return c == columns{-1, -1, -1, -1, -1, -1} }

func columnsOf(header []string) columns {
	keys := make([]string, len(header))
	for i, h := range header {
		keys[i] = fold(h)
	}
	find := func(names []string) int {
		for _, n := range names {
			if i := slices.Index(keys, n); i >= 0 {
				return i
			}
		}
		return -1
	}
	return columns{find(nameColumns), find(serialColumns), find(tomboColumns), find(systemColumns), find(usedColumns), find(enabledColumns)}
}

var hostPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]{0,62}$`)

// looksLikeNames: sem cabeçalho e com várias colunas, a primeira é a do computador se quase toda ela parece ser: uma palavra só, com número ou
// traço. Sem essa exigência, uma tabela de pessoas e setores viraria uma lista de computadores.
func looksLikeNames(rows [][]string) bool {
	n := 0
	for _, r := range rows {
		if s := ShortName(r[0]); hostPattern.MatchString(s) && strings.ContainsAny(s, "0123456789-_") {
			n++
		}
	}
	return n*10 >= len(rows)*8
}

// ShortName é o nome do computador sem o domínio, na frente (EXEMPLO\PC01$, como o AD guarda) ou atrás (pc01.exemplo.local). Vazio: não serve.
func ShortName(s string) string {
	s = strings.Trim(strings.TrimSpace(texto.Clean(s)), `"'`)
	if i := strings.LastIndexByte(s, '\\'); i >= 0 {
		s = s[i+1:]
	}
	s = strings.TrimSuffix(s, "$")
	s, _, _ = strings.Cut(s, ".")
	s = clip(s, 64)
	if strings.EqualFold(s, "localhost") || !strings.ContainsFunc(s, func(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) }) {
		return ""
	}
	return s
}

// genericSerials: o que o fabricante deixa quando não grava o número.
var genericSerials = []string{"TOBEFILLEDBYOEM", "DEFAULTSTRING", "SYSTEMSERIALNUMBER", "NONE", "NA", "0", "NOTSPECIFIED", "UNKNOWN", "CHASSISSERIALNUMBER"}

// serialKey: o número de série para comparar: em maiúsculas, sem espaço nem pontuação. Vazio: não identifica ninguém.
func serialKey(s string) string {
	s = strings.Map(func(r rune) rune {
		if r = unicode.ToUpper(r); r < 0x80 && (unicode.IsLetter(r) || unicode.IsDigit(r)) {
			return r
		}
		return -1
	}, texto.Clip(s, 100))
	if len(s) < 4 || slices.Contains(genericSerials, s) || strings.Trim(s, s[:1]) == "" {
		return ""
	}
	return s
}

// fold: o texto para comparar com o nome de uma coluna: minúsculas, sem acento, espaço nem pontuação.
func fold(s string) string {
	return strings.Map(func(r rune) rune {
		r = unicode.ToLower(r)
		if i := strings.IndexRune(accented, r); i >= 0 {
			r = rune(plain[utf8.RuneCountInString(accented[:i])])
		}
		if r < 0x80 && (unicode.IsLetter(r) || unicode.IsDigit(r)) {
			return r
		}
		return -1
	}, texto.Clip(s, 200))
}

const (
	accented = "áàâãäéèêëíìîïóòôõöúùûüçñ"
	plain    = "aaaaaeeeeiiiiooooouuuucn"
)

// clip: uma linha, sem controles, com no máximo n bytes.
func clip(s string, n int) string {
	s = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return ' '
		}
		return r
	}, texto.Clean(s))
	return strings.TrimSpace(texto.Clip(strings.Join(strings.Fields(s), " "), n))
}

// dateReader devolve quem lê as datas da coluna. O dia e o mês trocam de lugar conforme o Windows de quem exportou: decide a coluna inteira, por um
// número maior que 12 ou pelo AM/PM; sem pista, dia/mês.
func dateReader(rows [][]string, col int, now time.Time) func(string) *time.Time {
	monthFirst := false
	if col >= 0 {
		for _, r := range rows {
			if col >= len(r) {
				continue
			}
			a, b, ok := slashed(r[col])
			if !ok {
				continue
			}
			if a > 12 {
				monthFirst = false
				break
			}
			if up := strings.ToUpper(r[col]); b > 12 || strings.HasSuffix(up, "AM") || strings.HasSuffix(up, "PM") {
				monthFirst = true
			}
		}
	}
	layouts := []string{time.RFC3339, "2006-01-02T15:04:05", "2006-01-02 15:04:05", "2006-01-02 15:04", "2006-01-02"}
	for _, clock := range []string{" 15:04:05", " 15:04", " 3:04:05 PM", " 3:04 PM", ""} {
		if monthFirst {
			layouts = append(layouts, "1/2/2006"+clock)
		} else {
			layouts = append(layouts, "2/1/2006"+clock)
		}
	}
	return func(s string) *time.Time {
		s = strings.TrimSpace(s)
		if s == "" || s == "0" {
			return nil
		}
		if n, err := strconv.ParseInt(s, 10, 64); err == nil {
			return plausible(fileTime(n), now) // o lastLogonTimestamp cru do AD
		}
		for _, l := range layouts {
			if t, err := time.Parse(l, s); err == nil {
				return plausible(t.UTC(), now)
			}
		}
		return nil
	}
}

// slashed: os dois primeiros números de uma data com barras.
func slashed(s string) (a, b int, ok bool) {
	p := strings.SplitN(strings.TrimSpace(s), "/", 3)
	if len(p) != 3 {
		return 0, 0, false
	}
	a, err1 := strconv.Atoi(p[0])
	b, err2 := strconv.Atoi(p[1])
	return a, b, err1 == nil && err2 == nil
}

// fileTime: a hora do Windows, em centésimos de microssegundo desde 1601.
func fileTime(n int64) time.Time {
	const to1970 = 116444736000000000
	return time.Unix((n-to1970)/1e7, 0).UTC()
}

// plausible descarta a data que não pode ser a do último uso: antes de haver o que instalar, ou no futuro.
func plausible(t, now time.Time) *time.Time {
	if t.Year() < 2000 || t.After(now.Add(48*time.Hour)) {
		return nil
	}
	return &t
}
