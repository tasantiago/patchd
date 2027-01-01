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
	FromDNS   bool   // o nome é só o do DNS reverso, que pode ter ficado do dono anterior do endereço
	Other     bool   // não parece um computador (impressora, roteador): só serve para dizer que um conhecido está ligado
	System    string
	By        string // quem viu; no registro, por que foi recusado
	At        time.Time
}

// NeighborName escolhe o nome de um vizinho. O que o próprio computador disse (NetBIOS) vale mais que o do DNS reverso; quando os dois concordam, fica o
// do DNS, que não vem cortado.
func NeighborName(dns, said string) (name string, fromDNS bool) {
	d, s := nameKey(dns), nameKey(said)
	switch {
	case s == "":
		return dns, d != ""
	case d == s, len(s) == netbiosLen && strings.HasPrefix(d, s):
		return dns, false
	}
	return said, false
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

// NetworkIP é o endereço em que ele foi visto na rede da instituição, para instalar por ela; vazio: ninguém o viu lá.
func (m Missing) NetworkIP() string {
	for _, s := range m.Signs {
		if s.OnNetwork() && s.IP != "" {
			return s.IP
		}
	}
	return ""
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
	list []Machine
	byID map[string]int
	// byCut: os de nome longo, pelas 15 primeiras letras dele (o NetBIOS e a conta do AD cortam aí). byLoose: só as letras e os números do nome (no
	// Mac, "MacBook de Ana" também é "MacBook-de-Ana").
	byName, byCut, byLoose, byMAC, byIP, bySerial, byTombo map[string][]int
	inTrend                                                map[int]bool // os que a Trend já conhece pelo nome
}

func newIndex(list []Machine, seen []Sighting) *index {
	x := &index{list: list, byID: map[string]int{}, byName: map[string][]int{}, byCut: map[string][]int{}, byLoose: map[string][]int{}, byMAC: map[string][]int{},
		byIP: map[string][]int{}, bySerial: map[string][]int{}, byTombo: map[string][]int{}, inTrend: map[int]bool{}}
	add := func(m map[string][]int, k string, i int) {
		if k != "" {
			m[k] = append(m[k], i)
		}
	}
	for i, m := range list {
		x.byID[m.ID] = i
		for _, mac := range m.MACs {
			add(x.byMAC, strings.ToLower(mac), i)
		}
		for _, ip := range m.IPs {
			add(x.byIP, ip, i)
		}
		name := nameKey(m.Name)
		add(x.byName, name, i)
		add(x.byLoose, Fold(name), i)
		if len(name) > netbiosLen {
			add(x.byCut, name[:netbiosLen], i)
		}
		add(x.bySerial, serialKey(m.Serial), i)
		for _, t := range patrimonio.Tombos(m.Name) {
			add(x.byTombo, t, i)
		}
	}
	for _, s := range seen {
		if s.Source != SourceTrend {
			continue
		}
		if i, ok := x.byID[s.MachineID]; ok && !s.Weak {
			x.inTrend[i] = true
		} else if l := x.named(s.Name); len(l) == 1 {
			x.inTrend[l[0]] = true
		}
	}
	return x
}

func nameKey(s string) string { return strings.ToLower(ShortName(s)) }

// netbiosLen: o NetBIOS e a conta do AD cortam o nome em 15 letras.
const netbiosLen = 15

// named: os computadores com este nome, inteiro, cortado ou escrito de outro jeito.
func (x *index) named(name string) []int {
	k := nameKey(name)
	for _, l := range [][]int{x.byName[k], x.byCut[k], x.byLoose[Fold(k)]} {
		if len(l) > 0 {
			return l
		}
	}
	return nil
}

// find liga um sinal ao computador do patchd. -1: ele não tem o agente. sure: é este, e estava ligado; sem isso, ele tem o agente, mas o sinal não
// prova qual é, nem que está ligado (dois com o mesmo nome, só o endereço, o nome que ficou no DNS).
func (x *index) find(s Sighting) (i int, sure bool) {
	named := x.named(s.Name)
	// near: ele falou por perto da hora do sinal, ou depois dela: na hora do sinal, o endereço e a placa eram os dele.
	near := func(i int) bool { return s.At.Sub(x.list[i].LastSeen) < StalledAfter }
	if i, ok := x.byID[s.MachineID]; ok && !s.Weak {
		return i, true
	} else if ok && len(named) == 0 && near(i) && !x.another(s, i, named) {
		return i, false
	}
	// A placa é do computador, a não ser a de um adaptador ou de uma base que passou de mão em mão: aí quem a tinha se calou, e o computador diz outro nome.
	owners := slices.DeleteFunc(slices.Clone(x.byMAC[strings.ToLower(s.MAC)]), func(i int) bool { return !near(i) && x.another(s, i, named) })
	if len(owners) > 1 {
		if both := slices.DeleteFunc(slices.Clone(owners), func(i int) bool { return !slices.Contains(named, i) }); len(both) > 0 {
			owners = both
		}
	}
	switch {
	case len(owners) > 0:
		return owners[0], len(owners) == 1
	case len(named) > 0:
		return named[0], len(named) == 1 && (!s.FromDNS || x.still(s, x.list[named[0]]))
	}
	// Só o endereço: é o dele, ou ninguém sabe.
	if k := slices.IndexFunc(x.byIP[s.IP], func(i int) bool { return near(i) && !x.another(s, i, named) }); k >= 0 {
		return x.byIP[s.IP][k], false
	}
	return -1, false
}

// another: o computador disse o próprio nome, e não é este. Com o Windows isso basta: o nome dele é um só, e o endereço se repete de casa em casa.
// O Mac e o Linux têm mais de um nome; aí é outro quando este já está na mesma fonte com o nome dele.
func (x *index) another(s Sighting, i int, named []int) bool {
	if nameKey(s.Name) == "" || s.FromDNS || slices.Contains(named, i) {
		return false
	}
	return windows(s.System) || windows(x.list[i].System) || s.Source == SourceTrend && x.inTrend[i]
}

func windows(system string) bool { return strings.Contains(strings.ToLower(system), "windows") }

// still: o nome do DNS reverso ainda é do computador: o endereço é o que ele tinha quando falou por último, há pouco, e nenhuma outra placa está nele.
func (x *index) still(s Sighting, m Machine) bool {
	return s.IP != "" && slices.Contains(m.IPs, s.IP) && (s.MAC == "" || len(m.MACs) == 0) && s.At.Sub(m.LastSeen) < signRecent
}

// item acha o computador da lista: pelo nome, pelo serial ou pelo tombo. De dois com o mesmo nome, o que falou por último.
func (x *index) item(it Item) int {
	name := strings.ToLower(it.Name)
	if name != "" {
		if l := x.byName[name]; len(l) > 0 {
			return x.newest(l)
		}
		if l := x.byCut[name]; len(l) == 1 {
			return l[0]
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

// newest fica só com o mais novo dos sinais iguais (num parque grande, centenas de agentes veem o mesmo vizinho), sem os velhos demais nem os de um
// relógio adiantado.
func newest(seen []Sighting, now time.Time) []Sighting {
	at := make(map[Sighting]int)
	var out []Sighting
	for _, s := range seen {
		if age := now.Sub(s.At); age > missingRecent || age < -signNewer {
			continue
		}
		k := s
		k.By, k.System, k.At = "", "", time.Time{}
		if i, ok := at[k]; !ok {
			at[k] = len(out)
			out = append(out, s)
		} else if s.At.After(out[i].At) {
			out[i] = s
		}
	}
	return out
}

// words são os nomes que os computadores disseram de si, pelo endereço em que estavam.
type words map[string][]Sighting

func wordsOf(seen []Sighting) words {
	w := words{}
	for _, s := range seen {
		if !s.FromDNS && nameKey(s.Name) != "" && s.IP != "" {
			w[s.IP] = append(w[s.IP], s)
		}
	}
	return w
}

// confirm dá ao sinal sem nome, ou só com o do DNS, o nome que um computador disse ser o dele naquele endereço, por volta daquela hora (a Trend sabe
// os dois). Se dois disseram, só vale o que o DNS confirma.
func (w words) confirm(s Sighting) Sighting {
	if len(w[s.IP]) == 0 || !s.FromDNS && nameKey(s.Name) != "" {
		return s
	}
	there := map[string]Sighting{}
	for _, o := range w[s.IP] {
		if o.At.Sub(s.At).Abs() < StalledAfter {
			there[nameKey(o.Name)] = o
		}
	}
	o, ok := there[nameKey(s.Name)]
	if !ok && len(there) == 1 {
		for _, o = range there {
			ok = true
		}
	}
	if ok {
		s.Name, s.FromDNS, s.System = o.Name, false, cmp.Or(o.System, s.System)
	}
	return s
}

// Fleet responde de quem é um endereço da rede, com as mesmas regras de Build (a Descoberta).
type Fleet struct {
	x    *index
	said words
}

// NewFleet: seen são os sinais em que o computador diz o próprio nome (os da Trend).
func NewFleet(machines []Machine, seen []Sighting) *Fleet {
	return &Fleet{newIndex(machines, seen), wordsOf(seen)}
}

// Owner é o computador do patchd a que o sinal se liga, ou o mais provável deles. false: ele não tem o agente.
func (f *Fleet) Owner(s Sighting) (Machine, bool) {
	i, _ := f.x.find(f.said.confirm(s))
	if i < 0 {
		return Machine{}, false
	}
	return f.x.list[i], true
}

// Build confere o parque.
func Build(in Input) Report {
	list := newest(in.Sightings, in.Now)
	said := wordsOf(list)
	for i, s := range list {
		list[i] = said.confirm(s)
	}
	x := newIndex(in.Machines, list)
	signs := map[int][]Sighting{} // dos que têm o agente
	gone := &missing{byKey: map[string]*Missing{}, byCut: map[string]*Missing{}, byIP: map[string]*Missing{}, byMAC: map[string]*Missing{}, byTombo: map[string]*Missing{}}
	named := func(s Sighting) int { // quem disse o próprio nome primeiro: os outros se juntam a eles pelo endereço
		switch {
		case nameKey(s.Name) == "":
			return 2
		case s.FromDNS:
			return 1
		}
		return 0
	}
	slices.SortStableFunc(list, func(a, b Sighting) int { return cmp.Or(named(a)-named(b), b.At.Compare(a.At)) })
	for _, s := range list {
		switch i, sure := x.find(s); {
		case sure:
			signs[i] = append(signs[i], s)
		case i < 0 && !s.Other:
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
		r.Missing[i].Exempt = ExemptBy(in.Exempt, r.Missing[i].Name)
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

// ExemptBy: o nome dispensado (Pattern) que pega este; vazio: nenhum.
func ExemptBy(list []string, name string) string {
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
	all                                []*Missing
	byKey, byCut, byIP, byMAC, byTombo map[string]*Missing
}

func (g *missing) add(m *Missing) *Missing {
	g.all = append(g.all, m)
	g.name(m)
	return m
}

func (g *missing) name(m *Missing) {
	k := nameKey(m.Name)
	if k == "" {
		return
	}
	g.byKey[k] = m
	if len(k) > netbiosLen {
		g.byCut[k[:netbiosLen]] = m
	}
	for _, t := range patrimonio.Tombos(m.Name) {
		g.byTombo[t] = m
	}
}

// named: o computador com este nome. Um lado pode tê-lo cortado; o nome inteiro toma o lugar do cortado.
func (g *missing) named(name string) *Missing {
	k := nameKey(name)
	if m := cmp.Or(g.byKey[k], g.byCut[k]); m != nil || len(k) <= netbiosLen {
		return m
	}
	m := g.byKey[k[:netbiosLen]]
	if m != nil {
		delete(g.byKey, k[:netbiosLen])
		m.Name = ShortName(name)
		g.name(m)
	}
	return m
}

func (g *missing) see(s Sighting) {
	key := nameKey(s.Name)
	m := g.named(s.Name)
	if m == nil && (key == "" || s.FromDNS) { // sem nome, ou com um que pode ser de quem teve o endereço antes
		m = cmp.Or(g.byMAC[strings.ToLower(s.MAC)], g.byIP[s.IP])
		if m != nil && key != "" && !slices.ContainsFunc(m.Signs, func(o Sighting) bool { return o.At.Sub(s.At).Abs() < signRecent }) {
			m = nil
		}
	}
	if m == nil {
		if key == "" && s.IP == "" {
			return // nada que diga qual é
		}
		m = g.add(&Missing{Name: ShortName(s.Name)})
	}
	m.Signs = append(m.Signs, s)
	if m.System == "" || s.Source == SourceTrend && s.System != "" { // a Trend sabe qual é; os outros, só o tipo
		m.System = s.System
	}
	if s.IP != "" && g.byIP[s.IP] == nil {
		g.byIP[s.IP] = m
	}
	if s.MAC != "" {
		g.byMAC[strings.ToLower(s.MAC)] = m
	}
}

func (g *missing) listed(it Item, now time.Time) {
	m := g.named(it.Name)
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
		for _, s := range m.Signs {
			m.IP = cmp.Or(m.IP, s.IP)
		}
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
