package aftereffect

import (
	"fmt"
	"math"
	"math/rand/v2"
	"slices"
	"testing"
	"time"
)

var agora = time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)

func atras(d, h int) time.Time { return agora.Add(-time.Duration(d*24+h) * time.Hour) }

func pc(i int) string { return fmt.Sprintf("pc-%04d", i) }

func parque(n int) (out []string) {
	for i := range n {
		out = append(out, pc(i))
	}
	return out
}

func TestAchaOQueComecouDepois(t *testing.T) {
	in := Input{Now: agora, Machines: parque(100)}
	for i := range 40 { // 40 receberam o KB e um driver; outros 40, só outro programa
		in.Updates = append(in.Updates, Installed{Machine: pc(i), Key: "KB5031234", Label: "KB5031234", Type: "windows_update", At: atras(5, i%20)},
			Installed{Machine: pc(i), Key: "KB5031234", Label: "2026-12 Atualização Cumulativa (KB5031234)", At: atras(5, i%20)},
			Installed{Machine: pc(i), Key: "driver x", Label: "Driver X", At: atras(5, i%20)},
			Installed{Machine: pc(40 + i), Key: "leitor 2.0", Label: "leitor 2.0", At: atras(6, 0)})
	}
	for i := range 6 {
		in.Onsets = append(in.Onsets, Onset{Machine: pc(i), Kind: "programa", Name: "editor.exe", Label: "Editor.exe", Version: "3.1", At: atras(3, i)})
	}
	in.Onsets = append(in.Onsets, Onset{Machine: pc(7), Kind: "programa", Name: "editor.exe", Label: "Editor.exe", At: atras(9, 0)}, // antes
		Onset{Machine: pc(90), Kind: "programa", Name: "editor.exe", Label: "Editor.exe"}) // já caía: não conta
	got := Find(in)
	if len(got) != 1 {
		t.Fatalf("%+v", got)
	}
	f := got[0]
	if f.Name != "editor.exe" || f.Label != "Editor.exe" || len(f.Computers) != 6 || f.Before != 1 || f.Others != 0 || f.OthersOf != 60 || !slices.Equal(f.Versions, []string{"3.1"}) {
		t.Fatalf("%+v", f)
	}
	if len(f.Suspects) != 2 || f.Suspects[0].Installed != 40 || f.Suspects[0].After != 6 {
		t.Fatalf("as duas entraram juntas: %+v", f.Suspects)
	}
	i := slices.IndexFunc(f.Suspects, func(s Suspect) bool { return s.Key == "KB5031234" })
	if i < 0 || f.Suspects[i].Type != "windows_update" || f.Suspects[i].Label != "2026-12 Atualização Cumulativa (KB5031234)" {
		t.Fatalf("%+v", f.Suspects)
	}
	if !f.First.Equal(atras(3, 5)) || !f.Last.Equal(atras(3, 0)) || !f.Computers[0].InstalledAt.Equal(atras(5, 5)) {
		t.Fatalf("%v %v %+v", f.First, f.Last, f.Computers[0])
	}
}

func TestNaoAcusa(t *testing.T) {
	kb := func(n int, d int) (out []Installed) {
		for i := range n {
			out = append(out, Installed{Machine: pc(i), Key: "KB1", Label: "KB1", At: atras(d, 0)})
		}
		return out
	}
	quedas := func(de, n int, d int) (out []Onset) {
		for i := range n {
			out = append(out, Onset{Machine: pc(de + i), Kind: "programa", Name: "x.exe", At: atras(d, i%5)})
		}
		return out
	}
	diarias := func() (out []Installed) { // as definições do antivírus, todo dia
		for d := 1; d < 8; d++ {
			out = append(out, kb(40, d)...)
		}
		return out
	}()
	for nome, in := range map[string]Input{
		"nos outros também":        {Updates: kb(50, 5), Onsets: append(quedas(0, 5, 3), quedas(50, 5, 3)...)},
		"já vinha da semana antes": {Updates: kb(100, 5), Onsets: append(quedas(0, 5, 3), quedas(20, 5, 8)...)},
		"só dois":                  {Updates: kb(10, 5), Onsets: quedas(0, 2, 3)},
		"três em cem":              {Updates: kb(100, 5), Onsets: quedas(0, 3, 3)},
		"entra todo dia":           {Updates: diarias, Onsets: quedas(0, 9, 3)},
		"antiga":                   {Updates: kb(40, 25), Onsets: quedas(0, 9, 20)},
		"tarde demais":             {Updates: kb(40, 15), Onsets: quedas(0, 9, 3)},
		"nada":                     {},
	} {
		in.Now, in.Machines = agora, parque(100)
		if got := Find(in); len(got) != 0 {
			t.Errorf("%s: %+v", nome, got)
		}
	}
	// Parque pequeno: três de dez já são muita coisa.
	if got := Find(Input{Now: agora, Machines: parque(12), Updates: kb(10, 5), Onsets: quedas(0, 3, 3)}); len(got) != 1 {
		t.Errorf("três de dez: %+v", got)
	}
}

// Um parque sorteado: programas que caem de vez em quando, uma atualização mensal que vai a quase todos em três dias, e trinta outras em
// partes. mal: a chance de a mensal estragar o programa 0 em cada computador.
func sorteia(r *rand.Rand, n int, mal float64) Input {
	in := Input{Now: agora, Machines: parque(n)}
	dias := Look.Hours() / 24
	for p := range 60 {
		porDia := math.Pow(10, -2-2*r.Float64()) // de 1 em 100 a 1 em 10.000 computadores por dia
		for i := range n {
			if r.Float64() < porDia*dias {
				in.Onsets = append(in.Onsets, Onset{Machine: pc(i), Kind: "programa", Name: fmt.Sprintf("p%d.exe", p), At: agora.Add(-time.Duration(r.Float64() * float64(Look)))})
			}
		}
	}
	mensal := agora.Add(-time.Duration(4+r.IntN(8)) * 24 * time.Hour)
	for i := range n {
		if r.Float64() < .9 {
			at := mensal.Add(time.Duration(r.Float64() * 72 * float64(time.Hour)))
			in.Updates = append(in.Updates, Installed{Machine: pc(i), Key: "KBMENSAL", Label: "KBMENSAL", At: at})
			if r.Float64() < mal {
				in.Onsets = append(in.Onsets, Onset{Machine: pc(i), Kind: "sistema", At: at.Add(time.Duration(r.Float64() * 48 * float64(time.Hour)))})
			}
		}
	}
	for u := range 30 {
		parte, quando := r.Float64(), agora.Add(-time.Duration(r.Float64()*float64(Recent)))
		for i := range n {
			if r.Float64() < parte {
				in.Updates = append(in.Updates, Installed{Machine: pc(i), Key: fmt.Sprintf("app%d 1", u), Label: fmt.Sprintf("app%d 1", u), At: quando.Add(time.Duration(r.Float64() * 48 * float64(time.Hour)))})
			}
		}
	}
	return in
}

func TestParquesSorteados(t *testing.T) {
	for _, n := range []int{30, 300, 2000} {
		rodadas := map[int]int{30: 40, 300: 20, 2000: 4}[n]
		falsos, achou, primeira := 0, 0, 0
		for s := range rodadas {
			r := rand.New(rand.NewPCG(uint64(n), uint64(s)))
			falsos += len(Find(sorteia(r, n, 0)))
			for _, f := range Find(sorteia(r, n, .15)) {
				if f.Kind != "sistema" {
					falsos++
					continue
				}
				achou++
				if f.Suspects[0].Key == "KBMENSAL" || slices.ContainsFunc(f.Suspects, func(s Suspect) bool { return s.Key == "KBMENSAL" }) {
					primeira++
				}
			}
		}
		t.Logf("%d computadores: %d alarmes falsos em %d parques; a que fez mal apareceu em %d de %d, com a culpada na lista em %d", n, falsos, 2*rodadas, achou, rodadas, primeira)
		if falsos > max(2, rodadas/5) {
			t.Errorf("%d computadores: alarmes falsos demais: %d em %d", n, falsos, 2*rodadas)
		}
		if n > 30 && (achou < rodadas*9/10 || primeira < rodadas*9/10) {
			t.Errorf("%d computadores: achou %d, com a culpada em %d, de %d", n, achou, primeira, rodadas)
		}
	}
}

func TestChance(t *testing.T) {
	for _, c := range []struct {
		n    int
		mean float64
		want float64
	}{{1, 1, 1 - math.Exp(-1)}, {3, .5, .014388}, {5, .5, .000172}, {0, 3, 1}, {200, .1, 0}} {
		if got := atLeast(c.n, c.mean); math.Abs(got-c.want) > 1e-5 {
			t.Errorf("%d ou mais, esperando %v: %v, quero %v", c.n, c.mean, got, c.want)
		}
	}
}
