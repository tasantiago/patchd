// Package aftereffect procura o que começou a dar errado depois de uma atualização: o programa que passou a fechar sozinho, ou a tela azul que
// apareceu, em vários computadores, nos dias seguintes à instalação (docs/lentidao.md, "Começou depois de uma atualização").
//
// É uma coincidência medida, e não uma prova. Para não acusar à toa, o número tem de ser muito maior do que o esperado pelo que os mesmos
// computadores tinham na semana anterior, pelo que têm os que não receberam a atualização e pelo que o parque costuma ter.
package aftereffect

import (
	"cmp"
	"math"
	"slices"
	"strings"
	"time"
)

const (
	// Window: por quantos dias depois (e antes) de instalar uma queda nova conta.
	Window = 7 * 24 * time.Hour
	// Recent: a atualização instalada há mais tempo já não interessa.
	Recent = 21 * 24 * time.Hour
	// Look: até onde ler, para ter a semana anterior da mais antiga.
	Look = Recent + Window

	minComputers = 3    // com menos, é acaso
	unlikely     = 0.01 // a chance de o acaso dar algum destes achados, contadas todas as comparações
	maxSuspects  = 5
	maxFindings  = 20
)

// Installed: uma atualização que entrou num computador.
type Installed struct {
	Machine string
	Key     string // o que a identifica: "KB5031234", "google-chrome 154.0", o título do driver
	Label   string // como se lê
	Type    string // o tipo do job que a leva; vazio: o próprio sistema instalou
	At      time.Time
}

// Onset: uma queda que começou num computador.
type Onset struct {
	Machine string
	Kind    string
	Name    string
	Label   string
	Version string
	At      time.Time
}

// Input: o que se sabe do parque.
type Input struct {
	Now      time.Time
	Machines []string // os computadores que mandam a leitura das quedas
	Updates  []Installed
	Onsets   []Onset
}

// Suspect: uma atualização que pode ter causado.
type Suspect struct {
	Key, Label, Type string
	Installed        int // em quantos computadores entrou
	After            int // em quantos deles a queda começou depois
}

// Computer: onde começou.
type Computer struct {
	ID                 string
	InstalledAt, Began time.Time
}

// Finding: uma queda que começou depois de uma atualização.
type Finding struct {
	Kind, Name, Label string
	Versions          []string  // do programa, onde começou
	Suspects          []Suspect // a mais provável primeiro; as outras entraram nos mesmos computadores
	Before            int       // dos mesmos computadores, quantos começaram na semana anterior
	Others, OthersOf  int       // dos que não receberam: quantos começaram, de quantos
	Computers         []Computer
	First, Last       time.Time // o primeiro e o último começo
	chance            float64
}

type signature struct{ kind, name string }

// Find compara o que começou com o que foi instalado.
func Find(in Input) []Finding {
	reads := map[string]bool{}
	for _, id := range in.Machines {
		reads[id] = true
	}
	onsets := map[signature]map[string]Onset{}
	for _, o := range in.Onsets {
		if !reads[o.Machine] || o.At.IsZero() {
			continue
		}
		k := signature{o.Kind, o.Name}
		if onsets[k] == nil {
			onsets[k] = map[string]Onset{}
		}
		onsets[k][o.Machine] = o
	}
	updates := gather(in, reads)
	// Cada queda é comparada com cada atualização: com muitas de cada, o acaso acerta algum par, e a exigência sobe com o número de pares.
	pairs := 0
	for _, at := range onsets {
		if len(at) >= minComputers {
			pairs += len(updates)
		}
	}
	var out []Finding
	for sig, at := range onsets {
		if len(at) < minComputers {
			continue
		}
		var list []Finding
		for _, u := range updates {
			if f, ok := judge(in, sig, at, u, len(reads)); ok && f.chance*float64(pairs) < unlikely {
				list = append(list, f)
			}
		}
		if len(list) == 0 {
			continue
		}
		slices.SortStableFunc(list, func(a, b Finding) int {
			return cmp.Or(cmp.Compare(a.chance, b.chance), cmp.Compare(b.Suspects[0].After, a.Suspects[0].After), cmp.Compare(a.Suspects[0].Label, b.Suspects[0].Label))
		})
		out = append(out, join(list))
	}
	slices.SortFunc(out, func(a, b Finding) int {
		return cmp.Or(cmp.Compare(len(b.Computers), len(a.Computers)), cmp.Compare(a.chance, b.chance), cmp.Compare(a.Kind, b.Kind), cmp.Compare(a.Name, b.Name))
	})
	return out[:min(len(out), maxFindings)]
}

type update struct {
	Installed
	at map[string]time.Time // computador → quando entrou, a primeira vez
}

// gather junta as instalações por atualização. A que entra de novo e de novo no mesmo computador (as definições do antivírus, todo dia) não
// tem antes nem depois, e sai.
func gather(in Input, reads map[string]bool) []update {
	all, again := map[string]*update{}, map[string]bool{}
	for _, x := range in.Updates {
		if x.Key == "" || !reads[x.Machine] || x.At.After(in.Now) || in.Now.Sub(x.At) > Look {
			continue
		}
		u := all[x.Key]
		if u == nil {
			u = &update{Installed: x, at: map[string]time.Time{}}
			all[x.Key] = u
		}
		if len(x.Label) > len(u.Label) {
			u.Label = x.Label
		}
		u.Type = cmp.Or(u.Type, x.Type)
		old, ok := u.at[x.Machine]
		if ok && x.At.Sub(old).Abs() > 12*time.Hour {
			again[x.Key] = true
		}
		if !ok || x.At.Before(old) {
			u.at[x.Machine] = x.At
		}
	}
	out := make([]update, 0, len(all))
	for k, u := range all {
		if again[k] || len(u.at) < minComputers {
			continue
		}
		out = append(out, *u)
	}
	slices.SortFunc(out, func(a, b update) int { return strings.Compare(a.Key, b.Key) })
	return out
}

func days(d time.Duration) float64 { return max(d.Hours()/24, 0) }

// judge: a queda sig começou, nos computadores que receberam u, muito mais do que o acaso explica?
func judge(in Input, sig signature, began map[string]Onset, u update, reading int) (f Finding, ok bool) {
	f = Finding{Kind: sig.kind, Name: sig.name}
	var exposed, quiet float64 // dias somados depois de instalar, e antes
	calm := 0                  // quantos começaram antes, em qualquer dia
	first := in.Now
	for id, at := range u.at {
		if in.Now.Sub(at) > Recent {
			continue
		}
		f.OthersOf++ // por enquanto, quantos receberam
		exposed += days(min(in.Now.Sub(at), Window))
		quiet += days(Look - in.Now.Sub(at))
		if at.Before(first) {
			first = at
		}
		o, has := began[id]
		if has && !o.At.After(at) {
			calm++
		}
		switch {
		case !has:
		case o.At.After(at) && o.At.Sub(at) <= Window:
			f.Computers = append(f.Computers, Computer{ID: id, InstalledAt: at, Began: o.At})
			if f.Label == "" || o.At.After(f.Last) {
				f.Label = o.Label
			}
			if o.Version != "" && !slices.Contains(f.Versions, o.Version) {
				f.Versions = append(f.Versions, o.Version)
			}
			if f.First.IsZero() || o.At.Before(f.First) {
				f.First = o.At
			}
			if o.At.After(f.Last) {
				f.Last = o.At
			}
		case !o.At.After(at) && at.Sub(o.At) <= Window:
			f.Before++
		}
	}
	got, after := f.OthersOf, len(f.Computers)
	f.OthersOf = reading - len(u.at)
	if after < minComputers {
		return f, false
	}
	// Quantos começariam sem atualização nenhuma: pelos mesmos computadores, na semana anterior; pelos que não receberam, desde a primeira
	// instalação; e por tudo o que se viu fora dos dias depois dela. Vale a maior das contas.
	elsewhere := 0
	for id, o := range began {
		if _, has := u.at[id]; !has {
			elsewhere++
			if o.At.After(first) {
				f.Others++
			}
		}
	}
	expected := min(max(0.01*float64(got), 0.1), 0.5)
	expected = max(expected, float64(f.Before)*exposed/(days(Window)*float64(got)))
	if span := days(in.Now.Sub(first)); f.OthersOf > 0 && span > 0 {
		expected = max(expected, float64(f.Others)/(float64(f.OthersOf)*span)*exposed)
	}
	expected = max(expected, float64(calm+elsewhere+1)/(quiet+float64(f.OthersOf)*days(Look))*exposed) // o +1: não ter visto nenhum não prova que não há
	f.chance = atLeast(after, expected)
	if float64(after) < 3*expected {
		return f, false
	}
	f.Suspects = []Suspect{{Key: u.Key, Label: u.Label, Type: u.Type, Installed: got, After: after}}
	slices.SortFunc(f.Computers, func(a, b Computer) int { return cmp.Or(a.Began.Compare(b.Began), strings.Compare(a.ID, b.ID)) })
	slices.Sort(f.Versions)
	return f, true
}

// join: da mesma queda, fica a atualização mais provável, com as que entraram nos mesmos computadores ao lado: pode ter sido qualquer uma.
func join(list []Finding) Finding {
	f := list[0]
	in := map[string]bool{}
	for _, c := range f.Computers {
		in[c.ID] = true
	}
	for _, g := range list[1:] {
		both := 0
		for _, c := range g.Computers {
			if in[c.ID] {
				both++
			}
		}
		if len(f.Suspects) < maxSuspects && both*10 >= len(f.Computers)*8 {
			f.Suspects = append(f.Suspects, g.Suspects[0])
		}
	}
	return f
}

// atLeast: a chance de n ou mais, quando se esperam mean (Poisson).
func atLeast(n int, mean float64) float64 {
	if n <= 0 {
		return 1
	}
	term := math.Exp(-mean)
	sum := term
	for i := 1; i < n; i++ {
		term *= mean / float64(i)
		sum += term
	}
	return max(1-sum, 0)
}
