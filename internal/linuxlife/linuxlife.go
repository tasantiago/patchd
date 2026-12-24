// Package linuxlife diz até quando uma versão de uma distribuição do Linux recebe correções (docs/linux.md). Vale primeiro o que o próprio
// sistema diz; a tabela daqui serve ao que ele não diz e aos agentes que ainda não informam.
package linuxlife

import (
	"cmp"
	"fmt"
	"strings"
	"time"

	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/texto"
)

// Soon: com quanto tempo de antecedência o fim do suporte vira assunto: dá para planejar a troca de um parque.
const Soon = 180 * 24 * time.Hour

// Kind é a situação de uma versão.
type Kind int

const (
	Unknown  Kind = iota // ninguém diz até quando
	Rolling              // de atualização contínua: não há versão que acabe
	Current              // recebe correções
	Extended             // o prazo comum acabou, e este computador recebe as do estendido
	Ending               // acaba em até Soon
	Ended                // não recebe mais
)

// Status é a situação de um computador.
type Status struct {
	Kind Kind
	End  time.Time // o dia em que este computador para de receber; zero: não se sabe
	Text string    // para a tela
}

// Bad: precisa de um plano.
func (s Status) Bad() bool { return s.Kind == Ended || s.Kind == Ending }

type life struct {
	version       string // "24.04"; "9" vale para 9.4
	end, extended string
}

type distro struct {
	name     string // o começo do nome no inventário, em minúsculas
	extended string // como se chama o prazo estendido
	free     bool   // ele vem de graça e sem fazer nada (o LTS do Debian)
	rolling  bool
	versions []life
}

// lookup acha a distribuição pelo começo do nome, e o prazo daquela versão. Vazios: a tabela não a conhece.
func lookup(name, version string) (distro, life) {
	low := strings.ToLower(strings.TrimSpace(name))
	for _, d := range distros {
		if !strings.HasPrefix(low, d.name) {
			continue
		}
		for _, l := range d.versions {
			if l.covers(version) {
				return d, l
			}
		}
		return d, life{}
	}
	return distro{}, life{}
}

// As datas são as publicadas por cada distribuição. Conferidas em 24/12/2026: Ubuntu e Debian no distro-info-data 2026.10.12; as outras,
// nas páginas de ciclo de vida reunidas pelo projeto endoflife.date.
var distros = []distro{
	{name: "ubuntu", extended: "o Ubuntu Pro", versions: []life{{"16.04", "2021-04-30", "2026-04-23"}, {"18.04", "2023-05-31", "2028-04-26"}, {"20.04", "2025-05-29", "2030-04-23"}, {"22.04", "2027-06-01", "2032-04-21"},
		{"22.10", "2023-07-20", ""}, {"23.04", "2024-01-25", ""}, {"23.10", "2024-07-11", ""}, {"24.04", "2029-05-31", "2034-04-25"}, {"24.10", "2025-07-10", ""}, {"25.04", "2026-01-15", ""},
		{"25.10", "2026-07-09", ""}, {"26.04", "2031-05-29", "2036-04-23"}, {"26.10", "2027-07-15", ""}}},
	{name: "debian", extended: "o LTS do Debian", free: true, versions: []life{{"9", "2020-07-18", "2022-06-30"}, {"10", "2022-09-10", "2024-06-30"}, {"11", "2024-08-14", "2026-08-31"},
		{"12", "2026-07-11", "2028-06-30"}, {"13", "2028-08-09", "2030-06-30"}}},
	{name: "linux mint", versions: []life{{"19", "2023-04-01", ""}, {"20", "2025-04-30", ""}, {"21", "2027-04-30", ""}, {"22", "2029-04-30", ""}, {"27", "2031-04-30", ""}}},
	{name: "lmde", versions: []life{{"5", "2024-07-01", ""}, {"6", "2026-01-01", ""}}},
	{name: "pop!_os", versions: []life{{"20.04", "2025-04-30", ""}, {"22.04", "2027-04-25", ""}, {"24.04", "2029-05-31", ""}, {"26.04", "2031-05-29", ""}}},
	{name: "devuan", extended: "o LTS do Debian", free: true, versions: []life{{"4", "2024-07-01", "2026-08-31"}, {"5", "2026-06-10", "2028-06-30"}, {"6", "2028-08-09", "2030-06-30"}}},
	{name: "kali", rolling: true},
	{name: "red hat enterprise linux", versions: []life{{"7", "2024-06-30", ""}, {"8", "2029-05-31", ""}, {"9", "2032-05-31", ""}, {"10", "2035-05-31", ""}}},
	{name: "rocky", versions: []life{{"8", "2029-05-31", ""}, {"9", "2032-05-31", ""}, {"10", "2035-05-31", ""}}},
	{name: "almalinux", versions: []life{{"8", "2029-05-31", ""}, {"9", "2032-05-31", ""}, {"10", "2035-05-31", ""}}},
	{name: "oracle linux", versions: []life{{"7", "2024-12-31", ""}, {"8", "2029-07-31", ""}, {"9", "2032-06-30", ""}, {"10", "2035-06-30", ""}}},
	{name: "centos stream", versions: []life{{"8", "2024-05-31", ""}, {"9", "2027-05-31", ""}, {"10", "2030-05-31", ""}}},
	{name: "centos", versions: []life{{"6", "2020-11-30", ""}, {"7", "2024-06-30", ""}, {"8", "2021-12-31", ""}}},
	{name: "fedora", versions: []life{{"38", "2024-05-21", ""}, {"39", "2024-11-26", ""}, {"40", "2025-05-13", ""}, {"41", "2025-12-15", ""}, {"42", "2026-05-27", ""}, {"43", "2026-12-02", ""},
		{"44", "2027-06-02", ""}, {"45", "2027-12-08", ""}}},
	{name: "opensuse leap", versions: []life{{"15.4", "2023-12-07", ""}, {"15.5", "2024-12-31", ""}, {"15.6", "2026-04-30", ""}, {"16.0", "2027-10-31", ""}, {"16.1", "2028-11-30", ""}}},
	{name: "opensuse tumbleweed", rolling: true}, {name: "arch", rolling: true}, {name: "manjaro", rolling: true}, {name: "endeavouros", rolling: true}, {name: "void", rolling: true},
}

// codenames: a versão do Ubuntu e do Debian de cada codinome, para os derivados (protocol.LinuxState.Base).
var codenames = map[string]string{
	"ubuntu/xenial": "16.04", "ubuntu/bionic": "18.04", "ubuntu/focal": "20.04", "ubuntu/jammy": "22.04", "ubuntu/kinetic": "22.10", "ubuntu/lunar": "23.04", "ubuntu/mantic": "23.10",
	"ubuntu/noble": "24.04", "ubuntu/oracular": "24.10", "ubuntu/plucky": "25.04", "ubuntu/questing": "25.10", "ubuntu/resolute": "26.04", "ubuntu/stonking": "26.10",
	"debian/stretch": "9", "debian/buster": "10", "debian/bullseye": "11", "debian/bookworm": "12", "debian/trixie": "13",
}

// Base diz de que distribuição um derivado é feito: "ubuntu", "24.04". Vazias: não é derivado, ou é de uma versão que o servidor não conhece.
func Base(s *protocol.LinuxState) (id, version string) {
	if s == nil || codenames[s.Base] == "" {
		return "", ""
	}
	id, _, _ = strings.Cut(s.Base, "/")
	return id, codenames[s.Base]
}

// BaseLabel é a Base para pessoas: "Ubuntu 24.04"; vazio: não há.
func BaseLabel(s *protocol.LinuxState) string {
	id, version := Base(s)
	if id == "" {
		return ""
	}
	return texto.Capital(id) + " " + version
}

func day(s string) time.Time {
	t, err := time.Parse(time.DateOnly, s)
	if err != nil {
		return time.Time{}
	}
	return t
}

// covers: "9" cobre "9" e "9.4"; "22.04" cobre "22.04" e "22.04.5".
func (l life) covers(version string) bool {
	return version == l.version || strings.HasPrefix(version, l.version+".")
}

// Of diz a situação de um computador com aquele sistema. s é o que o agente informou; nil: agente anterior.
func Of(name, version string, s *protocol.LinuxState, now time.Time) Status {
	d, known := lookup(name, version)
	if d.rolling {
		return Status{Kind: Rolling, Text: "atualização contínua: não há versão que acabe"}
	}
	if s != nil {
		known.end, known.extended = cmp.Or(s.SupportEnd, known.end), cmp.Or(s.ExtendedEnd, known.extended)
	}
	what := "correções"
	if day(known.end).IsZero() { // não diz o próprio prazo: vale o da distribuição de que ela é feita, que é quem publica as correções
		if id, v := Base(s); id != "" {
			d, known = lookup(id, v)
			what = "as correções do " + BaseLabel(s)
			if !d.free { // o Ubuntu Pro não vale para os derivados
				d.extended, known.extended = "", ""
			}
		}
	}
	end, extended := day(known.end), day(known.extended)
	if end.IsZero() {
		return Status{Text: "a distribuição não diz até quando esta versão recebe correções"}
	}
	has := d.free || s != nil && s.Pro != nil && *s.Pro // o estendido vale neste computador
	last := end
	if has && extended.After(end) {
		last = extended
	}
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
	date := func(t time.Time) string { return t.Format("02/01/2006") }
	over := func(t time.Time) bool { return today.After(t) } // o último dia ainda conta
	st := Status{Kind: Current, End: last, Text: "recebe " + what + " até " + date(last)}
	switch {
	case over(last):
		st.Kind, st.Text = Ended, "não recebe "+what+" desde "+date(last)
		if !has && !over(extended) && d.extended != "" {
			st.Text += "; " + d.extended + " as estende até " + date(extended)
		}
	case last.Sub(today) <= Soon:
		st.Kind = Ending
		stops := "para de receber " + what
		switch days := int(last.Sub(today).Hours() / 24); days {
		case 0:
			st.Text = stops + " hoje"
		case 1:
			st.Text = stops + " amanhã"
		default:
			st.Text = fmt.Sprintf("%s em %d dias (%s)", stops, days, date(last))
		}
	case over(end):
		st.Kind, st.Text = Extended, "recebe as correções d"+d.extended+" até "+date(last)
	}
	return st
}

// Release: a versão de que se fala ao planejar: "Rocky Linux 9", e não 9.4; "Linux Mint 22"; "Ubuntu 24.04".
func Release(name, version string) string {
	name = strings.TrimSpace(name)
	d, l := lookup(name, version)
	switch {
	case d.rolling:
		return name
	case l.version != "":
		version = l.version
	case d.name != "" && d.name != "ubuntu" && d.name != "pop!_os" && d.name != "opensuse leap":
		version, _, _ = strings.Cut(version, ".")
	}
	return strings.TrimSpace(name + " " + version)
}
