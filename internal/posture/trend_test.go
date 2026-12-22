package posture

import (
	"testing"
	"time"
)

func TestEvolucao(t *testing.T) {
	hoje := time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC)
	dia := func(n int) time.Time { return hoje.AddDate(0, 0, -n) }
	r := func(id string, l Level) Result { return Result{Check: Check{ID: id}, Level: l} }
	agora := map[string][]Result{
		"a": {r("firewall", OK), r("cifra", OK)},
		"b": {r("firewall", Bad), r("cifra", Warn)},
		"c": {r("firewall", OK), r("cifra", Unknown)},
	}
	past := []Past{ // fora de ordem de propósito
		{"a", "firewall", dia(1), Bad},      // corrigido ontem
		{"b", "firewall", dia(3), OK},       // caiu há 3 dias
		{"a", "firewall", dia(5), OK},       // tinha caído há 5
		{"b", "desligada", dia(2), Bad},     // conferência que não vale mais
		{"foi-embora", "cifra", dia(2), OK}, // máquina aposentada
		{"b", "cifra", dia(4), OK},
	}
	dias := []time.Time{dia(6), dia(4).Add(time.Hour), dia(2), hoje}
	got, first := Trend(agora, past, dias)
	quer := [][2]int{{0, 0}, {1, 1}, {2, 0}, {1, 0}}
	for i, q := range quer {
		if got[i].Bad != q[0] || got[i].Warn != q[1] || !got[i].At.Equal(dias[i]) {
			t.Errorf("dia %d: %+v, quero %v", i, got[i], q)
		}
	}
	if len(first) != 0 {
		t.Errorf("no primeiro dia ninguém tinha problema: %v", first)
	}
	if _, first := Trend(agora, past, dias[1:]); first["firewall"] != 1 || first["cifra"] != 1 {
		t.Errorf("no segundo: %v", first)
	}
	if len(agora["a"]) != 2 || agora["a"][0].Level != OK || past[0].Machine != "a" {
		t.Error("mexeu no que recebeu")
	}
	if got, _ := Trend(nil, past, dias); got[0].Bad != 0 {
		t.Error("sem máquinas")
	}
}
