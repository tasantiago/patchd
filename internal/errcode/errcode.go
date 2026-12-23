// Package errcode diz, em português, o que quer dizer um código de erro (docs/codigos.md): o 0x80070005 do Windows,
// o 1603 de um instalador, o 0x0000011b da impressora, o 809 da VPN, o ERR_CERT_DATE_INVALID do navegador, o nome de
// uma tela azul. O dicionário vem junto (codigos.txt): nada é procurado na internet.
package errcode

import (
	"cmp"
	_ "embed"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"unicode"

	"github.com/tasantiago/patchd/internal/jobs"
)

//go:embed codigos.txt
var table string

// Entry é o que se sabe de um código.
type Entry struct {
	Code  string // como a pessoa o vê: "0x80070005", "1603", "ERR_CERT_DATE_INVALID"
	Name  string // o nome oficial; vazio: não há, ou não se sabe
	Where string // onde ele costuma aparecer
	Means string
	Do    string // o que a TI faz
	You   string // o que a própria pessoa pode fazer; vazio: abrir um chamado
	Fix   string // a correção rápida que resolve (internal/jobs)
	Known bool   // está no dicionário; falso: só se sabe de que família é
	Value uint32 // o número; 0 nos do navegador, que só têm nome
}

// As seções do dicionário, e onde o código costuma aparecer.
const (
	inWindows  = "windows"
	inHresult  = "hresult"
	inPrint    = "impressao"
	inSetup    = "instalador"
	inUpdate   = "atualizacao"
	inActivate = "ativacao"
	inCert     = "certificado"
	inVPN      = "vpn"
	inLogin    = "login"
	inProgram  = "programa"
	inStop     = "tela-azul"
	inBrowser  = "navegador"
	inHTTP     = "http"
	inEvent    = "evento"
)

var places = map[string]string{inWindows: "Windows", inHresult: "Windows", inPrint: "Ao imprimir ou adicionar impressora", inSetup: "Ao instalar um programa", inUpdate: "Windows Update",
	inActivate: "Ativação do Windows e do Office", inCert: "Certificado digital e token", inVPN: "VPN", inLogin: "Ao entrar no computador ou na rede", inProgram: "Programa que fechou ou não abriu",
	inStop: "Tela azul", inBrowser: "Navegador", inHTTP: "Resposta de um site", inEvent: "Visualizador de Eventos"}

var fixes = map[string]string{"$dns": jobs.QuickFixDNS, "$impressao": jobs.QuickFixPrint, "$relogio": jobs.QuickFixClock, "$servicos": jobs.QuickFixServices}

type dictionary struct {
	byNumber map[string]map[uint32]Entry // seção → código
	byName   map[string][]Entry          // nome oficial, em maiúsculas
}

var load = sync.OnceValues(func() (*dictionary, error) { return parse(table) })

func parse(text string) (*dictionary, error) {
	d := &dictionary{byNumber: map[string]map[uint32]Entry{}, byName: map[string][]Entry{}}
	section := ""
	n := 0
	for l := range strings.Lines(text) {
		n++
		l = strings.TrimSpace(l) // o checkout do Windows põe \r\n
		switch {
		case l == "" || strings.HasPrefix(l, "#"):
			continue
		case strings.HasPrefix(l, "["):
			if section = strings.Trim(l, "[]"); places[section] == "" {
				return nil, fmt.Errorf("linha %d: seção desconhecida %q", n, section)
			}
			d.byNumber[section] = map[uint32]Entry{}
			continue
		}
		f := strings.Split(strings.TrimSuffix(l, "|"), " | ")
		if len(f) == 4 {
			f = append(f, "")
		}
		if len(f) != 5 || section == "" {
			return nil, fmt.Errorf("linha %d: são cinco colunas, separadas por \" | \"", n)
		}
		for i := range f {
			f[i] = strings.TrimSpace(f[i])
		}
		e := Entry{Code: f[0], Name: strings.TrimSuffix(f[1], "-"), Where: places[section], Means: f[2], Do: f[3], You: f[4], Known: true}
		for mark, fix := range fixes {
			if rest, ok := strings.CutSuffix(e.Do, " "+mark); ok {
				e.Do, e.Fix = rest, fix
			}
		}
		if e.Means == "" || e.Do == "" || strings.Contains(e.Do, "$") && !strings.Contains(e.Do, "$WINDOWS") {
			return nil, fmt.Errorf("linha %d: falta o que quer dizer, ou o que fazer", n)
		}
		if section == inHTTP {
			e.Code = "HTTP " + e.Code
		} else if section == inEvent {
			e.Code = "evento " + e.Code
		}
		if v, err := strconv.ParseUint(f[0], 0, 32); err == nil {
			if _, dup := d.byNumber[section][uint32(v)]; dup {
				return nil, fmt.Errorf("linha %d: %s repetido", n, f[0])
			}
			e.Value = uint32(v)
			d.byNumber[section][e.Value] = e
		} else if section != inBrowser {
			return nil, fmt.Errorf("linha %d: código inválido %q", n, f[0])
		}
		if section != inHTTP && section != inEvent && e.Name != "" {
			d.byName[e.Name] = append(d.byName[e.Name], e)
		}
	}
	return d, nil
}

// --- a procura ------------------------------------------------------------------------

var (
	nameWord = regexp.MustCompile(`\b[A-Z][A-Z0-9]*(?:_[A-Z0-9]+)+\b`)
	hexWord  = regexp.MustCompile(`(?i)\b0x([0-9a-f]{1,8})\b`)
	bareHex  = regexp.MustCompile(`(?i)\b([89c][0-9a-f]{7}|0{4}[0-9a-f]{4})\b`)
	decimal  = regexp.MustCompile(`-?\b\d{1,10}\b`)
	// context: as palavras em volta que dizem de onde o código veio.
	context = []struct {
		re      *regexp.Regexp
		section string
	}{
		{regexp.MustCompile(`(?i)impress|imprim|print|spool`), inPrint},
		{regexp.MustCompile(`(?i)\bvpn\b|discad|acesso remoto`), inVPN},
		{regexp.MustCompile(`(?i)tela azul|bug ?check|stop code|c[oó]digo de parada`), inStop},
		{regexp.MustCompile(`(?i)windows update|atualiza`), inUpdate},
		{regexp.MustCompile(`(?i)instala|\bmsi\b|setup|msiexec`), inSetup},
		{regexp.MustCompile(`(?i)evento|event id|event viewer`), inEvent},
		{regexp.MustCompile(`(?i)\bhttp\b|p[aá]gina|\bsite\b|navegador`), inHTTP},
		{regexp.MustCompile(`(?i)token|certificad|cart[aã]o`), inCert},
		{regexp.MustCompile(`(?i)ativa[cç]|licen[cç]a`), inActivate},
		{regexp.MustCompile(`(?i)\bsenha|\blogin|\blogon|\bentrar\b`), inLogin},
	}
)

const maxFound = 6

// Lookup acha os códigos dentro do texto, que pode ser a mensagem inteira. As palavras em volta ("ao imprimir",
// "VPN") escolhem qual sentido vem primeiro: o mesmo número quer dizer coisas diferentes em lugares diferentes.
func Lookup(text string) []Entry {
	d, err := load()
	if err != nil { // o teste do pacote não deixa isto sair
		return nil
	}
	hint := map[string]bool{}
	for _, c := range context {
		if c.re.MatchString(text) {
			hint[c.section] = true
		}
	}
	var out []Entry
	add := func(l ...Entry) {
		for _, e := range l {
			if len(out) < maxFound && !slices.ContainsFunc(out, func(x Entry) bool { return x.Code == e.Code && x.Where == e.Where }) {
				out = append(out, e)
			}
		}
	}
	for _, w := range nameWord.FindAllString(strings.ToUpper(text), -1) {
		add(d.byName[w]...)
	}
	rest := []byte(text) // o que já foi lido vira espaço, para não contar de novo como outro número
	blank := func(m []int) { copy(rest[m[0]:m[1]], strings.Repeat(" ", m[1]-m[0])) }
	for _, m := range hexWord.FindAllStringSubmatchIndex(text, -1) {
		if v, err := strconv.ParseUint(text[m[2]:m[3]], 16, 32); err == nil {
			add(d.hex(uint32(v), hint)...)
		}
		blank(m)
	}
	for _, m := range bareHex.FindAllIndex(rest, -1) {
		w := string(rest[m[0]:m[1]])
		if !strings.ContainsAny(strings.ToLower(w), "abcdef") && w[0] != '0' && (w[0] != '8' || w[1] != '0') {
			continue // oito algarismos quaisquer: um telefone, uma data
		}
		if v, err := strconv.ParseUint(w, 16, 32); err == nil {
			add(d.hex(uint32(v), hint)...)
		}
		blank(m)
	}
	for _, w := range decimal.FindAllString(string(rest), -1) {
		if v, err := strconv.ParseInt(w, 10, 64); err == nil {
			add(d.decimal(v, hint)...)
		}
	}
	return out
}

// pick procura o número nas seções, as que o texto sugere na frente.
func (d *dictionary) pick(v uint32, hint map[string]bool, sections ...string) (out []Entry) {
	for _, hinted := range []bool{true, false} {
		for _, s := range sections {
			if e, ok := d.byNumber[s][v]; ok && hint[s] == hinted {
				out = append(out, e)
			}
		}
	}
	return out
}

// hex: um código em hexadecimal.
func (d *dictionary) hex(v uint32, hint map[string]bool) []Entry {
	code := fmt.Sprintf("0x%08X", v)
	if v>>16 == 0 { // 0x0000011b, 0x5: a impressão e a tela azul escrevem assim
		out := d.pick(v, hint, inPrint, inStop)
		if e, ok := d.byNumber[inWindows][v]; ok && (len(out) == 0 || !hint[inPrint] && !hint[inStop]) {
			e.Code = code
			out = append(out, e)
		}
		return out
	}
	out := d.pick(v, hint, inHresult, inPrint, inUpdate, inActivate, inCert, inLogin, inProgram, inStop)
	if len(out) > 0 {
		return out
	}
	if v>>16 == 0x8007 { // o erro do Windows dentro de um HRESULT
		low := v & 0xffff
		out = d.pick(low, hint, inWindows, inSetup)
		for i := range out {
			out[i].Code = code
		}
		if len(out) > 0 {
			return out
		}
	}
	return []Entry{unknown(code, v)}
}

// decimal: 1603, -2147024891, 2147942405.
func (d *dictionary) decimal(v int64, hint map[string]bool) []Entry {
	if v < 0 && v >= -1<<31 {
		return d.hex(uint32(v), hint) // #nosec G115 -- o HRESULT escrito com sinal
	}
	if v > 1<<31-1 && v <= 1<<32-1 {
		return d.hex(uint32(v), hint)
	}
	if v <= 0 || v > 1<<31-1 {
		return nil
	}
	n := uint32(v)
	out := d.pick(n, hint, inSetup, inVPN, inWindows)
	if hint[inEvent] {
		out = append(d.pick(n, hint, inEvent), out...)
	}
	if e, ok := d.byNumber[inHTTP][n]; ok {
		if hint[inHTTP] {
			return []Entry{e}
		}
		out = append(out, e)
	}
	return out
}

// families: de onde vem um código que não está no dicionário, pelo começo dele.
var families = []struct {
	mask, value  uint32
	where, means string
}{
	{0xffff0000, 0x80240000, places[inUpdate], "É um erro do Windows Update."},
	{0xffff0000, 0x800f0000, places[inUpdate], "É um erro da instalação de componentes do Windows."},
	{0xffff0000, 0x80070000, "Windows", "É o erro nº %d do Windows."},
	{0xffff0000, 0x80100000, places[inCert], "É um erro do cartão ou do token."},
	{0xffff0000, 0x80090000, places[inCert], "É um erro de segurança do Windows: certificado, chave ou conta."},
	{0xffff0000, 0x800b0000, places[inCert], "É um erro na conferência de um certificado ou de uma assinatura."},
	{0xffff0000, 0x80130000, places[inProgram], "É um erro do .NET, dentro de um programa."},
	{0xfffff000, 0xc004f000, places[inActivate], "É um erro da ativação do Windows ou do Office."},
	{0xfffff000, 0xc004c000, places[inActivate], "É um erro da ativação do Windows ou do Office."},
	{0xffff0000, 0xc1900000, places[inUpdate], "É um erro da mudança de versão do Windows."},
	{0xf0000000, 0xc0000000, "Windows", "É um erro do núcleo do Windows, dentro de um programa ou do login."},
	{0xf0000000, 0x80000000, "Windows", "É um erro do Windows ou de um programa."},
}

func unknown(code string, v uint32) Entry {
	e := Entry{Code: code, Value: v, Where: "Windows", Means: "Este código não está no dicionário.", Do: "Procure o código na documentação de quem o mostrou, com o texto inteiro da mensagem."}
	for _, f := range families {
		if v&f.mask == f.value {
			e.Where, e.Means = f.where, f.means
			if strings.Contains(e.Means, "%d") {
				e.Means = fmt.Sprintf(e.Means, v&0xffff)
			}
			e.Means += " Não está no dicionário."
			break
		}
	}
	return e
}

// Looks diz se o texto é, ou traz, um código de erro sem dúvida: hexadecimal ou o nome de um. É o que a busca
// do topo usa: "1603" sozinho pode ser o nome de uma sala.
func Looks(text string) bool {
	d, err := load()
	if err != nil {
		return false
	}
	if hexWord.MatchString(text) {
		return true
	}
	for _, w := range nameWord.FindAllString(strings.ToUpper(text), -1) {
		if len(d.byName[w]) > 0 {
			return true
		}
	}
	return false
}

// written: o código como os programas do patchd o escrevem num resultado ("código 1603", "exit status 1603").
var written = regexp.MustCompile(`(?i)(?:c[oó]digo|sa[ií]da|erro|exit status|exit code)[ :]{1,3}(-?\d{3,10})\b`)

// In devolve o primeiro código conhecido do resultado de uma tarefa, para a tela oferecer a explicação; vazio: não
// há. Até 255, o número fica de fora: no Linux e no macOS ele quer dizer outra coisa.
func In(detail string) string {
	d, err := load()
	if err != nil {
		return ""
	}
	known := func(l []Entry) string {
		for _, e := range l {
			if e.Known {
				return e.Code
			}
		}
		return ""
	}
	for _, m := range hexWord.FindAllStringSubmatch(detail, -1) {
		if v, err := strconv.ParseUint(m[1], 16, 32); err == nil && len(m[1]) == 8 {
			if c := known(d.hex(uint32(v), nil)); c != "" {
				return c
			}
		}
	}
	for _, m := range written.FindAllStringSubmatch(detail, -1) {
		if v, err := strconv.ParseInt(m[1], 10, 64); err == nil && (v < 0 || v > 255) {
			if c := known(d.decimal(v, nil)); c != "" {
				return c
			}
		}
	}
	return ""
}

var gap = regexp.MustCompile(`%[0-9a-zA-Z.]`)

// tidy arruma a mensagem do Windows numa linha só, sem o título entre chaves que algumas têm. A que tem uma lacuna
// ("o arquivo %1 ...") pede um dado que só quem falhou conhece, e não serve.
func tidy(s string) string {
	s = strings.Join(strings.FieldsFunc(s, func(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) }), " ")
	if t, rest, ok := strings.Cut(s, "} "); ok && strings.HasPrefix(t, "{") {
		s = rest
	}
	if gap.MatchString(s) {
		return ""
	}
	return s
}

var saysError = regexp.MustCompile(`(?i)(?:\berro|\berror|c[oó]digo|\bcode)\D{0,12}-?\d|^\s*-?\d{3,10}\s*$|(?i:evento|event id)\D{0,5}\d`)

// Mentions diz se a frase fala de um código: além dos sem dúvida (Looks), "erro 1603", "código 691" ou só o
// número. "Cai 2 vezes por dia" não é um.
func Mentions(text string) bool { return Looks(text) || saysError.MatchString(text) }

// All: o dicionário inteiro, em ordem, para a página.
func All() (sections []Section) {
	d, err := load()
	if err != nil {
		return nil
	}
	for l := range strings.Lines(table) {
		l = strings.TrimSpace(l)
		if l == "" || strings.HasPrefix(l, "#") {
			continue
		}
		if strings.HasPrefix(l, "[") {
			x := Section{ID: strings.Trim(l, "[]")}
			if x.Name = places[x.ID]; x.ID == inHresult {
				x.Name += ", com 0x8 na frente"
			}
			sections = append(sections, x)
			continue
		}
		code, _, _ := strings.Cut(l, " | ")
		s := &sections[len(sections)-1]
		if v, err := strconv.ParseUint(code, 0, 32); err == nil {
			s.List = append(s.List, d.byNumber[s.ID][uint32(v)])
		} else if e := d.byName[code]; len(e) > 0 {
			s.List = append(s.List, e[0])
		}
	}
	for _, s := range sections {
		slices.SortStableFunc(s.List, func(a, b Entry) int { return cmp.Compare(a.Value, b.Value) })
	}
	return sections
}

// Section é um pedaço do dicionário.
type Section struct {
	ID, Name string
	List     []Entry
}
