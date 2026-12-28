// Package biosver compara a versão da BIOS de computadores do mesmo modelo (docs/bios-versoes.md). O patchd não pergunta ao fabricante qual é a mais nova: ele
// compara o parque com ele mesmo, e com a mínima que a casa escolheu.
package biosver

import (
	"cmp"
	"regexp"
	"strings"
	"time"
	"unicode"
)

// Version é a BIOS que um computador informou.
type Version struct {
	Text string    // como o fabricante escreve: "R07 Ver. 02.19.00", "1.21.0", "M1UKT70A"
	Date time.Time // a data de publicação; zero: não informada
}

// New monta a versão com o que o inventário traz. A data vem do jeito de cada sistema: "20250801000000.000000+000" (Windows), "08/01/2025" (Linux, mês primeiro).
func New(text, date string) Version {
	return Version{Text: strings.Join(strings.Fields(text), " "), Date: parseDate(strings.TrimSpace(date))}
}

func parseDate(s string) time.Time {
	if len(s) > 10 && s[4] != '-' {
		s = s[:min(len(s), 8)]
	}
	for _, layout := range []string{"20060102", "01/02/2006", "2006-01-02", "01/02/06"} {
		t, err := time.Parse(layout, s[:min(len(s), len(layout))])
		// O relógio da SMBIOS começa em 1980; uma data de depois é a que a placa inventou.
		if err == nil && t.Year() >= 1995 && t.Year() < 2100 {
			return t
		}
	}
	return time.Time{}
}

// Compare diz qual é a mais nova: negativo quando a é anterior a b. ok falso: não dá para saber. A data vem antes do número: o jeito de numerar muda de
// fabricante para fabricante, e às vezes no mesmo modelo.
func Compare(a, b Version) (n int, ok bool) {
	if strings.EqualFold(a.Text, b.Text) && a.Text != "" {
		return 0, true
	}
	if !a.Date.IsZero() && !b.Date.IsZero() && !a.Date.Equal(b.Date) {
		return a.Date.Compare(b.Date), true
	}
	return compareText(a.Text, b.Text)
}

var pieces = regexp.MustCompile(`[0-9]+|[A-Za-z]+`)

// compareText compara pedaço a pedaço. Letras diferentes antes do primeiro número diferente são outra família de BIOS: não há ordem entre elas. A letra do
// fim vale ("M1UKT70A" e "M1UKT70B"), e a da Dell antiga também ("A09" e "A12").
func compareText(a, b string) (int, bool) {
	x, y := pieces.FindAllString(strings.ToUpper(a), -1), pieces.FindAllString(strings.ToUpper(b), -1)
	for i := range min(len(x), len(y)) {
		if x[i] == y[i] {
			continue
		}
		dx, dy := unicode.IsDigit(rune(x[i][0])), unicode.IsDigit(rune(y[i][0]))
		switch {
		case dx && dy:
			p, q := strings.TrimLeft(x[i], "0"), strings.TrimLeft(y[i], "0")
			if n := cmp.Or(cmp.Compare(len(p), len(q)), cmp.Compare(p, q)); n != 0 {
				return n, true
			}
		case !dx && !dy && i > 0 && i == len(x)-1 && i == len(y)-1 && len(x[i]) == 1 && len(y[i]) == 1:
			return cmp.Compare(x[i], y[i]), true
		default:
			return 0, false
		}
	}
	if len(x) == 0 || len(y) == 0 {
		return 0, false
	}
	return cmp.Compare(len(x), len(y)), true // "1.21" e "1.21.1"
}

var (
	vendors = map[string]string{"hewlett-packard": "HP", "hp": "HP", "hp inc.": "HP", "dell inc.": "Dell", "dell": "Dell", "dell computer corporation": "Dell", "lenovo": "Lenovo"}
	mtm     = regexp.MustCompile(`^[0-9]{2}[A-Z0-9]{2}[A-Z0-9]{4,8}$`)
	noModel = map[string]bool{"": true, "system product name": true, "to be filled by o.e.m.": true, "default string": true, "all series": true, "not applicable": true, "none": true}
)

// Model junta os computadores do mesmo modelo. key serve de chave; name é como a tela o escreve. ok falso: a placa não diz qual é. O mesmo fabricante assina de
// vários jeitos; e a Lenovo põe no modelo o código da configuração (10T8S0AB00), em que só os quatro primeiros são o computador.
func Model(manufacturer, model string) (key, name string, ok bool) {
	maker, model := strings.Join(strings.Fields(manufacturer), " "), strings.Join(strings.Fields(model), " ")
	if noModel[strings.ToLower(model)] {
		return "", "", false
	}
	if v := vendors[strings.ToLower(maker)]; v != "" {
		maker = v
	}
	if maker == "Lenovo" && mtm.MatchString(strings.ToUpper(model)) {
		model = strings.ToUpper(model[:4])
	}
	name = model
	if maker != "" && !strings.HasPrefix(strings.ToLower(model), strings.ToLower(maker)+" ") {
		name = maker + " " + model
	}
	return strings.ToLower(name), name, true
}
