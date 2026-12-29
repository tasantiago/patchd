// Package compare diz o que há de diferente entre dois computadores (docs/comparar.md): o que tem o
// problema e o que funciona. É puro: recebe o que o servidor já sabe dos dois e devolve só as diferenças.
package compare

import (
	"cmp"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/texto"
	"github.com/tasantiago/patchd/internal/thirdparty"
)

// Side é um dos computadores, como o servidor o conhece.
type Side struct {
	Inventory protocol.InventoryReport
	Scan      *protocol.PatchScanReport // nil: ainda não buscou atualizações
	State     *protocol.MachineState    // nil: agente anterior
	Checks    []Check                   // a segurança já avaliada; nil: sem leitura
	Agent     string
}

// Check: uma conferência de segurança.
type Check struct{ Label, Result string }

// Row é uma diferença. Vazio: não tem, ou não se sabe (o texto diz).
type Row struct{ What, A, B string }

// Section é um grupo de diferenças. Same: quantos itens iguais ficaram de fora.
type Section struct {
	Title string
	Note  string
	Rows  []Row
	Same  int
	More  int // além das mostradas
}

const (
	maxRows  = 60
	diskLow  = 10.0 // % livre
	notKnown = "não informado"
	absent   = "não tem"
)

// Compare devolve as diferenças, o que mais costuma explicar primeiro: o estado, os programas, as
// atualizações, os serviços, a segurança, o equipamento.
func Compare(a, b Side, now time.Time) []Section {
	return []Section{situation(a, b, now), programs(a, b), updates(a, b), services(a, b), security(a, b), equipment(a, b)}
}

// add põe a linha se os lados diferem.
func (s *Section) add(what, a, b string) {
	switch {
	case a == b:
		if a != "" {
			s.Same++
		}
	case len(s.Rows) == maxRows:
		s.More++
	default:
		s.Rows = append(s.Rows, Row{What: what, A: cmp.Or(a, notKnown), B: cmp.Or(b, notKnown)})
	}
}

func yes(b *bool, on, off string) string {
	if b == nil {
		return ""
	}
	if *b {
		return on
	}
	return off
}

func days(d time.Duration) string {
	switch n := int(d.Hours() / 24); {
	case d < 0:
		return ""
	case n == 0:
		return "hoje"
	case n == 1:
		return "há 1 dia"
	default:
		return fmt.Sprintf("há %d dias", n)
	}
}

func situation(a, b Side, now time.Time) Section {
	s := Section{Title: "Situação agora"}
	boot := func(x Side) (reboot, up string) {
		if x.Scan == nil || x.Scan.Reboot == nil {
			return "", ""
		}
		if at := x.Scan.Reboot.LastBoot; at != nil {
			up = days(now.Sub(*at))
		}
		return yes(x.Scan.Reboot.Pending, "sim", "não"), up
	}
	ra, ua := boot(a)
	rb, ub := boot(b)
	s.add("Reinício pendente", ra, rb)
	s.add("Reiniciou pela última vez", ua, ub)
	s.add("Discos quase cheios", lowDisks(a.State), lowDisks(b.State))
	users := func(x Side) string {
		if x.State == nil || x.State.Users == nil {
			return ""
		}
		n := map[string]bool{}
		for _, u := range x.State.Users {
			n[strings.ToLower(u.Account)] = true
		}
		return fmt.Sprint(len(n))
	}
	s.add("Pessoas com sessão aberta", users(a), users(b))
	s.add("Versão do agente patchd", a.Agent, b.Agent)
	return s
}

func lowDisks(st *protocol.MachineState) string {
	if st == nil || len(st.Disks) == 0 {
		return ""
	}
	var low []string
	for _, d := range st.Disks {
		if d.TotalBytes == 0 {
			continue
		}
		if free := 100 * float64(d.FreeBytes) / float64(d.TotalBytes); free < diskLow {
			low = append(low, fmt.Sprintf("%s com %.0f%% livre", d.Mount, free))
		}
	}
	return cmp.Or(strings.Join(low, ", "), "nenhum")
}

// --- programas --------------------------------------------------------------------------

var (
	versionWord = regexp.MustCompile(`\bv?\d+([._-]\d+)+\b`)
	archWord    = regexp.MustCompile(`(?i)\b(x64|x86|64[- ]bits?|32[- ]bits?|amd64|x86_64|arm64)\b`)
)

// Key: o nome do programa sem a versão, para casar "Java 8.0.411" com "Java 8.0.401".
func Key(name, version string) string {
	s := " " + strings.ToLower(name) + " "
	if version != "" {
		s = strings.ReplaceAll(s, strings.ToLower(version), " ")
	}
	s = strings.NewReplacer("(", " ", ")", " ").Replace(archWord.ReplaceAllString(versionWord.ReplaceAllString(s, " "), " "))
	return strings.Trim(strings.Join(strings.Fields(s), " "), " -–·")
}

type product struct {
	name     string
	versions []string
}

// products: os programas de um computador, por chave; o que é parte do sistema ou atualização fica fora.
func products(list []protocol.Software) map[string]*product {
	out := map[string]*product{}
	for _, x := range list {
		if x.Auxiliary() || x.Name == "" {
			continue
		}
		k := cmp.Or(Key(x.Name, x.Version), strings.ToLower(x.Name))
		p := out[k]
		if p == nil {
			p = &product{name: x.Name}
			out[k] = p
		}
		if v := cmp.Or(x.Version, "sem versão"); !slices.Contains(p.versions, v) {
			p.versions = append(p.versions, v)
		}
	}
	for _, p := range out {
		slices.SortFunc(p.versions, func(x, y string) int { return thirdparty.CompareVersions(y, x) })
	}
	return out
}

func programs(a, b Side) Section {
	s := Section{Title: "Programas"}
	if a.Inventory.Software == nil || b.Inventory.Software == nil {
		s.Note = "Falta a lista de programas de um dos dois."
		return s
	}
	pa, pb := products(a.Inventory.Software), products(b.Inventory.Software)
	type line struct {
		rank int
		key  string
		Row
	}
	var lines []line
	for k, x := range pa {
		y := pb[k]
		switch {
		case y == nil:
			lines = append(lines, line{2, k, Row{x.name, strings.Join(x.versions, ", "), absent}})
		case !slices.Equal(x.versions, y.versions):
			lines = append(lines, line{0, k, Row{x.name, strings.Join(x.versions, ", "), strings.Join(y.versions, ", ")}})
		default:
			s.Same++
		}
	}
	for k, y := range pb {
		if pa[k] == nil {
			lines = append(lines, line{1, k, Row{y.name, absent, strings.Join(y.versions, ", ")}})
		}
	}
	// A versão diferente explica mais; depois, o que falta no que tem o problema.
	slices.SortFunc(lines, func(x, y line) int { return cmp.Or(cmp.Compare(x.rank, y.rank), cmp.Compare(x.key, y.key)) })
	for i, l := range lines {
		if i == maxRows {
			s.More = len(lines) - maxRows
			break
		}
		s.Rows = append(s.Rows, l.Row)
	}
	return s
}

// --- atualizações, serviços, segurança e equipamento --------------------------------------

func missing(r *protocol.PatchScanReport) (names map[string]string, known bool) {
	names = map[string]string{}
	if r == nil {
		return names, false
	}
	for _, sc := range r.Scans {
		if sc.Missing == nil {
			continue
		}
		known = true
		for _, m := range sc.Missing {
			if m.Classification == "definition" {
				continue // a vacina do antivírus muda várias vezes por dia
			}
			k := m.ID
			if len(m.KBs) > 0 {
				k = "KB" + m.KBs[0]
			}
			names[k] = cmp.Or(m.Title, m.Package, k)
		}
	}
	return names, known
}

// diffSets: o que só um dos lados tem.
func (s *Section) diffSets(a, b map[string]string, has, not string) {
	keys := make([]string, 0, len(a)+len(b))
	name := map[string]string{}
	for _, m := range []map[string]string{a, b} {
		for k, n := range m {
			if _, ok := name[k]; !ok {
				keys, name[k] = append(keys, k), n
			}
		}
	}
	slices.SortFunc(keys, func(x, y string) int {
		return cmp.Or(cmp.Compare(strings.ToLower(name[x]), strings.ToLower(name[y])), cmp.Compare(x, y))
	})
	text := func(m map[string]string, k string) string {
		if _, ok := m[k]; ok {
			return has
		}
		return not
	}
	for _, k := range keys {
		s.add(name[k], text(a, k), text(b, k))
	}
}

func updates(a, b Side) Section {
	s := Section{Title: "Atualizações do sistema"}
	ma, oka := missing(a.Scan)
	mb, okb := missing(b.Scan)
	if !oka || !okb {
		s.Note = "Falta a busca de atualizações de um dos dois."
		return s
	}
	s.diffSets(ma, mb, "falta instalar", "não falta")
	return s
}

func services(a, b Side) Section {
	s := Section{Title: "Serviços em execução"}
	set := func(x Side) map[string]string {
		if x.State == nil || x.State.Services == nil {
			return nil
		}
		out := map[string]string{}
		for _, n := range x.State.Services.Names {
			if n = serviceName(n); n != "" {
				out[strings.ToLower(n)] = n
			}
		}
		return out
	}
	sa, sb := set(a), set(b)
	if sa == nil || sb == nil {
		s.Note = "Falta a lista de serviços de um dos dois."
		return s
	}
	s.diffSets(sa, sb, "rodando", "parado ou não tem")
	return s
}

var (
	perUser  = regexp.MustCompile(`(?i)^(.+)_[0-9a-f]{4,8}$`) // CDPUserSvc_3f2a1: um por sessão, com sorteio no nome
	instance = regexp.MustCompile(`^(user@|user-runtime-dir@|session-|run-)`)
)

// serviceName tira o pedaço que muda a cada sessão; vazio: não vale comparar.
func serviceName(n string) string {
	if instance.MatchString(n) {
		return ""
	}
	if m := perUser.FindStringSubmatch(n); m != nil {
		return m[1]
	}
	return n
}

func security(a, b Side) Section {
	s := Section{Title: "Segurança"}
	if a.Checks == nil || b.Checks == nil {
		s.Note = "Falta a leitura da segurança de um dos dois."
		return s
	}
	for _, x := range a.Checks {
		i := slices.IndexFunc(b.Checks, func(y Check) bool { return y.Label == x.Label })
		if i >= 0 { // a que não se aplica a um dos dois não é diferença
			s.add(x.Label, x.Result, b.Checks[i].Result)
		}
	}
	return s
}

func equipment(a, b Side) Section {
	s := Section{Title: "Sistema e equipamento"}
	oa, ob := a.Inventory.OS, b.Inventory.OS
	s.add("Sistema", oa.Name, ob.Name)
	s.add("Versão do sistema", strings.TrimSpace(oa.Version+" "+oa.Build), strings.TrimSpace(ob.Version+" "+ob.Build))
	s.add("Kernel", oa.Kernel, ob.Kernel)
	s.add("Arquitetura", oa.Arch, ob.Arch)
	ha, hb := a.Inventory.Hardware, b.Inventory.Hardware
	if ha == nil || hb == nil {
		s.Note = "Falta a leitura do equipamento de um dos dois."
		return s
	}
	s.add("Modelo", texto.Model(ha.Manufacturer, ha.Model), texto.Model(hb.Manufacturer, hb.Model))
	s.add("Processador", ha.CPUModel, hb.CPUModel)
	mem := func(h *protocol.Hardware) string {
		if h.MemoryBytes == 0 {
			return ""
		}
		return fmt.Sprintf("%.0f GB", float64(h.MemoryBytes)/(1<<30))
	}
	s.add("Memória", mem(ha), mem(hb))
	s.add("Versão da BIOS", strings.TrimSpace(ha.BIOSVersion+" "+ha.BIOSDate), strings.TrimSpace(hb.BIOSVersion+" "+hb.BIOSDate))
	var fa, fb protocol.Firmware
	if ha.Firmware != nil {
		fa = *ha.Firmware
	}
	if hb.Firmware != nil {
		fb = *hb.Firmware
	}
	s.add("Modo da BIOS", fa.Mode, fb.Mode)
	s.add("Secure Boot", yes(fa.SecureBoot, "ligado", "desligado"), yes(fb.SecureBoot, "ligado", "desligado"))
	s.add("TPM", fa.TPM, fb.TPM)
	return s
}
