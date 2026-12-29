package biosauto

import (
	"testing"
	"time"
)

var agora = time.Date(2026, 12, 29, 15, 0, 0, 0, time.UTC)

func ha(d time.Duration) time.Time { return agora.Add(-d) }

func varias(n int, modelo, deu string, idade time.Duration) (l []Attempt) {
	for range n {
		l = append(l, Attempt{modelo, deu, ha(idade)})
	}
	return l
}

func TestUmDeCadaModeloAntesDosOutros(t *testing.T) {
	g, s := Judge(nil, nil, 50, agora)
	if len(s) != 0 || g.Take("HP A") != "" || g.Take("Dell B") != "" {
		t.Fatal("o primeiro de cada modelo vai")
	}
	if g.Take("HP A") != WhyFirst {
		t.Error("o segundo espera a resposta do primeiro")
	}
	g.Release("HP A")
	if g.Take("HP A") != "" {
		t.Error("o que não chegou a ir devolve a vez")
	}
	g, _ = Judge(varias(1, "HP A", Good, time.Hour), nil, 50, agora)
	for range 2 {
		if g.Take("HP A") != "" {
			t.Error("depois do primeiro certo, vão os outros")
		}
	}
	if g.Left() != 47 {
		t.Error("os que foram contam no limite do dia:", g.Left())
	}
}

func TestLimiteDoDia(t *testing.T) {
	// Os de ontem não contam; os que ainda não responderam, sim.
	l := append(varias(9, "HP A", Good, 25*time.Hour), varias(2, "HP A", Good, time.Hour)...)
	l = append(l, varias(1, "HP A", Waiting, 30*time.Hour)...)
	g, _ := Judge(l, nil, 5, agora)
	if g.Left() != 2 {
		t.Fatal(g.Left())
	}
	g.Take("HP A")
	g.Take("HP A")
	if g.Take("HP A") != WhyLimit {
		t.Error("passou do limite")
	}
}

func TestParaQuandoDaErrado(t *testing.T) {
	g, s := Judge(varias(1, "Dell B", Bad, 40*24*time.Hour), nil, 50, agora)
	if len(s) != 1 || s[0].Scope != "Dell B" || g.Take("Dell B") != WhyModel || g.Take("HP A") != "" {
		t.Errorf("a primeira errada para só o modelo: %+v", s)
	}
	// Um modelo em que já deu certo aguenta uma falha isolada.
	l := append(varias(30, "HP A", Good, 48*time.Hour), varias(2, "HP A", Bad, time.Hour)...)
	if g, s = Judge(l, nil, 50, agora); len(s) != 0 || g.Take("HP A") != "" {
		t.Errorf("%+v", s)
	}
	l = append(l, varias(1, "HP A", Bad, time.Hour)...)
	if g, s = Judge(l, nil, 50, agora); len(s) != 1 || s[0].Scope != All || g.Take("Dell C") != WhyStopped {
		t.Errorf("três falhas param tudo: %+v", s)
	}
	// Três em muitas é o esperado de um parque.
	if _, s = Judge(append(l, varias(60, "HP A", Good, 48*time.Hour)...), nil, 500, agora); len(s) != 0 {
		t.Errorf("%+v", s)
	}
	// Modelo desconhecido não confunde com a parada geral.
	if g, s = Judge(varias(1, All, Bad, time.Hour), nil, 50, agora); len(s) != 0 || g.Take("HP A") != "" {
		t.Errorf("%+v", s)
	}
}

func TestSoUmaPessoaSolta(t *testing.T) {
	falhas := varias(3, "HP A", Bad, 6*24*time.Hour)
	parada := Hold{Scope: All, HeldAt: ha(5 * 24 * time.Hour)}
	modelo := Hold{Scope: "HP A", HeldAt: ha(5 * 24 * time.Hour)}
	// Um mês depois, as falhas saíram da conta, e a parada continua.
	depois := agora.AddDate(0, 1, 0)
	if g, s := Judge(falhas, []Hold{parada, modelo}, 50, depois); len(s) != 0 || g.Take("Dell B") != WhyStopped {
		t.Error("a parada passou sozinha", s)
	}
	parada.ResumedAt, modelo.ResumedAt = ha(time.Hour), ha(time.Hour)
	g, s := Judge(falhas, []Hold{parada, modelo}, 50, agora)
	if len(s) != 0 || g.Take("HP A") != "" {
		t.Error("solta, o que falhou antes não conta", s)
	}
	if g.Take("HP A") != WhyFirst {
		t.Error("e recomeça por um computador")
	}
	// Falhou de novo depois de solta: para de novo.
	if _, s = Judge(append(falhas, varias(1, "HP A", Bad, time.Minute)...), []Hold{parada, modelo}, 50, agora); len(s) != 1 || s[0].Scope != "HP A" {
		t.Errorf("%+v", s)
	}
}
