package outage

import (
	"fmt"
	"testing"
	"time"
)

type parque struct {
	t      *testing.T
	tr     Tracker
	agora  time.Time
	lugar  map[string]string
	ligada map[string]bool
	plano  map[string]bool
}

func novo(t *testing.T, porLugar map[string]int) *parque {
	p := &parque{t: t, agora: time.Date(2026, 12, 22, 10, 0, 0, 0, time.UTC), lugar: map[string]string{}, ligada: map[string]bool{}, plano: map[string]bool{}}
	for l, n := range porLugar {
		for i := range n {
			id := fmt.Sprintf("%s-%02d", l, i)
			p.lugar[id], p.ligada[id] = l, true
		}
	}
	return p
}

func (p *parque) anda(minutos int) (out []Event) {
	for range minutos {
		p.agora = p.agora.Add(time.Minute)
		out = append(out, p.tr.Step(p.agora, p.lugar, func(id string) bool { return p.ligada[id] }, func(id string) bool { return p.plano[id] })...)
	}
	return out
}

func (p *parque) muda(lugar string, de, ate int, v bool) {
	for i := de; i < ate; i++ {
		p.ligada[fmt.Sprintf("%s-%02d", lugar, i)] = v
	}
}

// Cai quase tudo de um prédio de uma vez: um aviso, com quem caiu e desde quando; não repete;
// volta, um aviso; os outros prédios não entram.
func TestQuedaEVolta(t *testing.T) {
	p := novo(t, map[string]int{"A": 10, "B": 10})
	if e := p.anda(5); len(e) != 0 {
		t.Fatalf("tudo ligado: %+v", e)
	}
	caiu := p.agora
	p.muda("A", 0, 8, false)
	if e := p.anda(2); len(e) != 0 {
		t.Fatalf("cedo demais: %+v", e)
	}
	e := p.anda(1)
	if len(e) != 1 || e[0].Place != "A" || e[0].Back || len(e[0].Down) != 8 || e[0].Total != 10 || !e[0].Since.Equal(caiu) {
		t.Fatalf("%+v", e)
	}
	if e := p.anda(60); len(e) != 0 {
		t.Fatalf("repetiu: %+v", e)
	}
	p.muda("A", 0, 4, true)
	if e := p.anda(3); len(e) != 0 {
		t.Fatalf("metade não basta: %+v", e)
	}
	p.muda("A", 4, 6, true)
	e = p.anda(1)
	if len(e) != 1 || !e[0].Back || e[0].Partial != 2 || !e[0].Since.Equal(caiu) {
		t.Fatalf("%+v", e)
	}
	if e := p.anda(20); len(e) != 0 {
		t.Fatalf("depois de voltar: %+v", e)
	}
	// Cai de novo: outro aviso.
	p.muda("A", 0, 8, false)
	if e := p.anda(4); len(e) != 1 || e[0].Back {
		t.Fatalf("de novo: %+v", e)
	}
}

// O fim do dia (um por minuto), poucos, menos da maior parte, o desligamento pedido pela TI e a
// máquina sem lugar não são queda.
func TestNaoEQueda(t *testing.T) {
	for _, n := range []int{12, 40} {
		p := novo(t, map[string]int{"A": n})
		p.anda(3)
		for i := range n {
			p.muda("A", i, i+1, false)
			if e := p.anda(1); len(e) != 0 {
				t.Fatalf("saindo aos poucos (%d de %d): %+v", i, n, e)
			}
		}
	}
	for nome, f := range map[string]func(*parque){
		"quatro":               func(p *parque) { p.muda("A", 0, 4, false) },
		"menos da maior parte": func(p *parque) { p.muda("A", 0, 6, false) },
		"pedido da TI": func(p *parque) {
			p.muda("A", 0, 12, false)
			for id := range p.lugar {
				p.plano[id] = true
			}
		},
		"sem lugar": func(p *parque) {
			p.muda("A", 0, 12, false)
			for id := range p.lugar {
				p.lugar[id] = ""
			}
		},
	} {
		p := novo(t, map[string]int{"A": 12})
		p.anda(3)
		f(p)
		if e := p.anda(30); len(e) != 0 {
			t.Errorf("%s: %+v", nome, e)
		}
	}
}

// O servidor que acabou de subir não viu ninguém: nada a dizer. A queda sem volta é esquecida.
func TestComecoEEsquecimento(t *testing.T) {
	p := novo(t, map[string]int{"A": 10})
	p.muda("A", 0, 10, false)
	if e := p.anda(30); len(e) != 0 {
		t.Fatalf("%+v", e)
	}
	p.muda("A", 0, 10, true)
	p.anda(2)
	p.muda("A", 0, 10, false)
	if e := p.anda(5); len(e) != 1 {
		t.Fatalf("%+v", e)
	}
	p.agora = p.agora.Add(25 * time.Hour)
	p.anda(1)
	p.muda("A", 0, 10, true)
	if e := p.anda(3); len(e) != 0 {
		t.Errorf("a volta de ontem: %+v", e)
	}
}

// Open diz o que está fora agora e quantos ainda faltam, sem mudar nada.
func TestAbertas(t *testing.T) {
	var tr Tracker
	fora := map[string]bool{}
	ligada := func(id string) bool { return !fora[id] }
	lugares := map[string]string{"a": "X", "b": "X", "c": "X", "d": "X", "e": "X", "f": "Y"}
	agora := time.Date(2026, 1, 5, 10, 0, 0, 0, time.UTC)
	passa := func() {
		agora = agora.Add(time.Minute)
		tr.Step(agora, lugares, ligada, func(string) bool { return false })
	}
	if l := tr.Open(ligada); len(l) != 0 {
		t.Fatal(l)
	}
	passa()
	for _, id := range []string{"a", "b", "c", "d", "e"} {
		fora[id] = true
	}
	for range 4 {
		passa()
	}
	delete(fora, "a")
	for range 2 {
		if l := tr.Open(ligada); len(l) != 1 || l[0].Place != "X" || l[0].Partial != 4 || l[0].Total != 5 || l[0].Back {
			t.Fatalf("%+v", l)
		}
	}
}
