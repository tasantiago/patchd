package coverage

import (
	"cmp"
	"errors"
	"maps"
	"path"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/tasantiago/patchd/internal/patrimonio"
)

// De onde vem o sinal de que um computador existe, ou está ligado.
const (
	SourceTrend    = "trend"     // o Vision One falou com ele
	SourceNeighbor = "vizinho"   // um agente o viu na própria rede
	SourceScan     = "varredura" // o servidor o achou na Descoberta
	SourceEnroll   = "registro"  // tentou se registrar e foi recusado
	SourceList     = "lista"     // está na lista
)

// Os prazos.
const (
	// TalkingWithin: quem falou há menos que isso está com o agente funcionando.
	TalkingWithin = 7 * 24 * time.Hour
	// StalledAfter: o agente fala de hora em hora; com um dia de silêncio, e outra fonte vendo o computador ligado, ele parou.
	StalledAfter = 24 * time.Hour
	// signNewer: quanto o sinal precisa ser mais novo que a última fala. O relógio da outra fonte e o desligar no fim do dia cabem aqui.
	signNewer = 12 * time.Hour
	// signRecent: o sinal mais velho que isso não diz que o computador está ligado.
	signRecent = 7 * 24 * time.Hour
	// missingRecent: quem ninguém vê há mais que isso não está faltando: não está mais lá.
	missingRecent = 30 * 24 * time.Hour
	// UnusedAfter: o computador da lista que ninguém usa há mais que isso parece fora de uso.
	UnusedAfter = 90 * 24 * time.Hour
)

// Machine é um computador que tem o agente.
type Machine struct {
	ID, Name, Serial, System, IP string
	IPs, MACs                    []string
	LastSeen                     time.Time
}

// Sighting é um computador visto por outra fonte.
type Sighting struct {
	Source    string
	Name      string // como a fonte o chama, com o domínio ou sem
	IP, MAC   string
	MachineID string // o computador do patchd, quando a própria fonte já o ligou
	Weak      bool   // a ligação da fonte é só pelo endereço, que amanhã pode ser de outro: prova que ele tem o agente, e não que está ligado
	Other     bool   // não parece um computador (impressora, roteador): só serve para dizer que um conhecido está ligado
	System    string
	By        string // quem viu; no registro, por que foi recusado
	At        time.Time
}

// OnNetwork: o sinal prova que o computador está na rede da instituição. O da Trend não: ela fala com ele de qualquer lugar.
func (s Sighting) OnNetwork() bool { return s.Source != SourceTrend }

// Input é o que se sabe.
type Input struct {
	Now       time.Time
	Machines  []Machine // sem os aposentados
	Sightings []Sighting
	Items     []Item   // a lista; vazia: não há
	Exempt    []string // os nomes que não precisam do agente, com * no lugar do que varia (Pattern)
}

// Stalled é um computador ligado, com o agente parado.
type Stalled struct {
	Machine
	Signs []Sighting // um por fonte, do mais novo para o mais velho
}

// Missing é um computador sem o agente.
type Missing struct {
	Name, System, IP string
	Signs            []Sighting // um por fonte, do mais novo para o mais velho; vazio: só está na lista
	Item             *Item      // o da lista, se está nela
	Unused           bool       // só está na lista, e ela diz que ninguém o usa há muito tempo
	Exempt           string     // o nome dispensado que o pegou; vazio: precisa do agente
}

// Counts: falta mesmo o agente neste computador: não é dispensado, nem parece fora de uso.
func (m Missing) Counts() bool { return !m.Unused && m.Exempt == "" }

// Report é o parque conferido.
type Report struct {
	Talking int       // com o agente funcionando
	Quiet   []Machine // com o agente, sem falar há mais de TalkingWithin, e ninguém os viu ligados
	Stalled []Stalled
	Missing []Missing
	Listed  int       // quantos da lista têm o agente
	Extra   []Machine // têm o agente e não estão na lista (sem lista, vazio)
}

// Absent: quantos sem o agente contam.
func (r Report) Absent() int {
	n := 0
	for _, m := range r.Missing {
		if m.Counts() {
			n++
		}
	}
	return n
}

// Percent: de cada cem computadores que se sabe em uso, quantos têm o agente funcionando. -1: não há nenhum.
func (r Report) Percent() int {
	all := r.Talking + len(r.Stalled) + r.Absent()
	if all == 0 {
		return -1
	}
	return r.Talking * 100 / all
}

// index acha um computador do patchd pelo que as outras fontes sabem dele.
type index struct {
	list                            []Machine
	byID, byMAC                     map[string]int
	byName, byIP, bySerial, byTombo map[string][]int
}

func newIndex(list []Machine) *index {
	x := &index{list: list, byID: map[string]int{}, byMAC: map[string]int{}, byName: map[string][]int{}, byIP: map[string][]int{}, bySerial: map[string][]int{}, byTombo: map[string][]int{}}
	add := func(m map[string][]int, k string, i int) {
		if k != "" {
			m[k] = append(m[k], i)
		}
	}
	for i, m := range list {
		x.byID[m.ID] = i
		for _, mac := range m.MACs {
			x.byMAC[strings.ToLower(mac)] = i
		}
		for _, ip := range m.IPs {
			add(x.byIP, ip, i)
		}
		add(x.byName, nameKey(m.Name), i)
		add(x.bySerial, serialKey(m.Serial), i)
		for _, t := range patrimonio.Tombos(m.Name) {
			add(x.byTombo, t, i)
		}
	}
	return x
}

func nameKey(s string) string { return strings.ToLower(ShortName(s)) }

// find liga um sinal ao computador do patchd. known: ele tem o agente, mesmo quando o sinal não prova qual é (dois com o mesmo nome, só o endereço).
func (x *index) find(s Sighting) (i int, known bool) {
	if i, ok := x.byID[s.MachineID]; ok && s.MachineID != "" {
		if s.Weak {
			return -1, true
		}
		return i, true
	}
	if i, ok := x.byMAC[strings.ToLower(s.MAC)]; ok && s.MAC != "" {
		return i, true
	}
	if l := x.byName[nameKey(s.Name)]; len(l) == 1 {
		return l[0], true
	} else if len(l) > 1 {
		return -1, true
	}
	// Só o endereço, e o agente falou por perto da mesma hora: é ele, ou ninguém sabe.
	near := func(i int) bool { return s.At.Sub(x.list[i].LastSeen).Abs() < StalledAfter }
	return -1, slices.ContainsFunc(x.byIP[s.IP], near)
}

// netbiosLen: o AD corta o nome da conta em 15 letras.
const netbiosLen = 15

// item acha o computador da lista: pelo nome, pelo serial ou pelo tombo. De dois com o mesmo nome, o que falou por último.
func (x *index) item(it Item) int {
	name := strings.ToLower(it.Name)
	if name != "" {
		if l := x.byName[name]; len(l) > 0 {
			return x.newest(l)
		}
		if len(name) == netbiosLen {
			var cut []int
			for k, l := range x.byName {
				if strings.HasPrefix(k, name) {
					cut = append(cut, l...)
				}
			}
			if len(cut) == 1 {
				return cut[0]
			}
		}
	}
	if l := x.bySerial[it.Serial]; it.Serial != "" && len(l) > 0 {
		return x.newest(l)
	}
	if l := x.byTombo[it.Tombo]; it.Tombo != "" && len(l) > 0 {
		return x.newest(l)
	}
	return -1
}

func (x *index) newest(l []int) int {
	return slices.MaxFunc(l, func(a, b int) int { return x.list[a].LastSeen.Compare(x.list[b].LastSeen) })
}

// Build confere o parque.
func Build(in Input) Report {
	x := newIndex(in.Machines)
	signs := map[int][]Sighting{} // dos que têm o agente
	gone := &missing{byKey: map[string]*Missing{}, byIP: map[string]*Missing{}, byMAC: map[string]*Missing{}, byTombo: map[string]*Missing{}}
	named := func(s Sighting) int { // os sinais com nome primeiro: os outros se juntam a eles pelo endereço
		if nameKey(s.Name) != "" {
			return 0
		}
		return 1
	}
	list := slices.Clone(in.Sightings)
	slices.SortStableFunc(list, func(a, b Sighting) int { return cmp.Or(named(a)-named(b), b.At.Compare(a.At)) })
	for _, s := range list {
		if age := in.Now.Sub(s.At); age > missingRecent || age < -signNewer {
			continue
		}
		i, known := x.find(s)
		switch {
		case i >= 0:
			signs[i] = append(signs[i], s)
		case !known && !s.Other:
			gone.see(s)
		}
	}
	var r Report
	for i, m := range in.Machines {
		silent := in.Now.Sub(m.LastSeen)
		on := newestBySource(slices.DeleteFunc(slices.Clone(signs[i]), func(s Sighting) bool { return s.At.Sub(m.LastSeen) < signNewer || in.Now.Sub(s.At) > signRecent }))
		switch {
		case silent >= StalledAfter && len(on) > 0:
			r.Stalled = append(r.Stalled, Stalled{m, on})
		case silent < TalkingWithin:
			r.Talking++
		default:
			r.Quiet = append(r.Quiet, m)
		}
	}
	listed := map[int]bool{}
	for _, it := range in.Items {
		if i := x.item(it); i >= 0 {
			if !listed[i] {
				r.Listed++
			}
			listed[i] = true
			continue
		}
		gone.listed(it, in.Now)
	}
	if len(in.Items) > 0 {
		for i, m := range in.Machines {
			if !listed[i] {
				r.Extra = append(r.Extra, m)
			}
		}
	}
	r.Missing = gone.rows()
	for i := range r.Missing {
		r.Missing[i].Exempt = exemptBy(in.Exempt, r.Missing[i].Name)
	}
	slices.SortFunc(r.Stalled, func(a, b Stalled) int {
		return cmp.Or(b.Signs[0].At.Compare(a.Signs[0].At), strings.Compare(a.Name, b.Name))
	})
	byName := func(a, b Machine) int {
		return cmp.Or(strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)), strings.Compare(a.ID, b.ID))
	}
	slices.SortFunc(r.Quiet, byName)
	slices.SortFunc(r.Extra, byName)
	return r
}

// ErrPattern: o que se escreveu não serve para dispensar.
var ErrPattern = errors.New("escreva o nome do computador, ou o começo dele seguido de *, como SRV-*")

var patternForm = regexp.MustCompile(`^[a-z0-9_*-]{1,64}$`)

// Pattern prepara o nome de quem não precisa do agente: curto, em minúsculas, com * no lugar do que varia. Com menos de três letras ou números, ele
// pegaria quase todo mundo.
func Pattern(s string) (string, error) {
	s = nameKey(s)
	if !patternForm.MatchString(s) || len(strings.Map(func(r rune) rune {
		if r >= 'a' && r <= 'z' || r >= '0' && r <= '9' {
			return r
		}
		return -1
	}, s)) < 3 {
		return "", ErrPattern
	}
	return s, nil
}

func exemptBy(list []string, name string) string {
	key := nameKey(name)
	for _, p := range list {
		if ok, err := path.Match(p, key); err == nil && ok && key != "" {
			return p
		}
	}
	return ""
}

// missing junta os sinais e as linhas da lista de cada computador sem o agente.
type missing struct {
	all                         []*Missing
	byKey, byIP, byMAC, byTombo map[string]*Missing
}

func (g *missing) add(m *Missing) *Missing {
	g.all = append(g.all, m)
	if k := nameKey(m.Name); k != "" {
		g.byKey[k] = m
		for _, t := range patrimonio.Tombos(m.Name) {
			g.byTombo[t] = m
		}
	}
	return m
}

func (g *missing) see(s Sighting) {
	key := nameKey(s.Name)
	m := g.byKey[key]
	if key == "" {
		if m = g.byMAC[strings.ToLower(s.MAC)]; m == nil || s.MAC == "" {
			m = g.byIP[s.IP]
		}
	}
	if m == nil {
		if key == "" && s.IP == "" {
			return // nada que diga qual é
		}
		m = g.add(&Missing{Name: ShortName(s.Name)})
	}
	m.Signs = append(m.Signs, s)
	m.System, m.IP = cmp.Or(m.System, s.System), cmp.Or(m.IP, s.IP)
	if s.IP != "" && g.byIP[s.IP] == nil {
		g.byIP[s.IP] = m
	}
	if s.MAC != "" {
		g.byMAC[strings.ToLower(s.MAC)] = m
	}
}

func (g *missing) listed(it Item, now time.Time) {
	m := g.byKey[strings.ToLower(it.Name)]
	if it.Name == "" {
		m = g.byTombo[it.Tombo]
	}
	if m == nil {
		m = g.add(&Missing{Name: it.Label()})
		m.Unused = it.LastUsed != nil && now.Sub(*it.LastUsed) > UnusedAfter
	}
	m.Item, m.System = &it, cmp.Or(m.System, it.System)
}

// rows: primeiro quem foi visto por último; depois os que só estão na lista, e os que parecem fora de uso.
func (g *missing) rows() []Missing {
	out := make([]Missing, 0, len(g.all))
	for _, m := range g.all {
		m.Signs = newestBySource(m.Signs)
		out = append(out, *m)
	}
	at := func(m Missing) time.Time {
		if len(m.Signs) > 0 {
			return m.Signs[0].At
		}
		return time.Time{}
	}
	unused := func(m Missing) int {
		if m.Unused {
			return 1
		}
		return 0
	}
	slices.SortStableFunc(out, func(a, b Missing) int {
		return cmp.Or(unused(a)-unused(b), at(b).Compare(at(a)), strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)), strings.Compare(a.IP, b.IP))
	})
	return out
}

// newestBySource: o sinal mais novo de cada fonte, do mais novo para o mais velho.
func newestBySource(list []Sighting) []Sighting {
	best := map[string]Sighting{}
	for _, s := range list {
		if o, ok := best[s.Source]; !ok || s.At.After(o.At) {
			best[s.Source] = s
		}
	}
	return slices.SortedFunc(maps.Values(best), func(a, b Sighting) int { return cmp.Or(b.At.Compare(a.At), strings.Compare(a.Source, b.Source)) })
}
