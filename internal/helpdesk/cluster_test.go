package helpdesk

import (
	"fmt"
	"testing"
	"time"
)

func TestPedidosParecidos(t *testing.T) {
	agora := time.Date(2026, 12, 22, 10, 0, 0, 0, time.UTC)
	var l []Ticket
	poe := func(cat, lugar, quem string, ha time.Duration) {
		l = append(l, Ticket{ID: int64(len(l) + 1), Category: cat, MachineID: lugar, Account: quem, CreatedAt: agora.Add(-ha)})
	}
	conta := func(quer string) {
		t.Helper()
		s := ""
		for _, c := range Clusters(l, func(t Ticket) string { return t.MachineID }, agora) {
			s += fmt.Sprintf("%s@%s%v ", c.Category, c.Place, c.IDs)
		}
		if s != quer {
			t.Errorf("%q, queria %q", s, quer)
		}
	}
	conta("")
	poe("internet", "A", "ana", time.Minute)
	poe("internet", "A", "ana", 2*time.Minute) // a mesma pessoa conta uma vez
	poe("internet", "A", "bia", 50*time.Minute)
	poe("internet", "A", "caio", 61*time.Minute) // passou da hora
	conta("")
	poe("internet", "A", "dora", 3*time.Minute)
	conta("internet@A[1 2 3 5] ")
	// Em outros lugares, só vale citar quando sobra bastante além do que o lugar explica.
	poe("internet", "B", "eva", time.Minute)
	conta("internet@A[1 2 3 5] ")
	poe("internet", "C", "fabio", time.Minute)
	poe("internet", "", "gil", time.Minute)
	conta("internet@[1 2 3 5 6 7 8] internet@A[1 2 3 5] ")
	for i := range 6 {
		poe("outro", "A", fmt.Sprint(i), time.Minute)
		poe("suspeito", fmt.Sprint(i), fmt.Sprint(i), time.Minute)
	}
	conta("internet@[1 2 3 5 6 7 8] suspeito@[10 12 14 16 18 20] internet@A[1 2 3 5] ")
	// Por telefone e sem a conta, vale o nome de quem ligou.
	l = nil
	for _, n := range []string{"Ana", "Bia", "Bia", "Caio"} {
		l = append(l, Ticket{ID: int64(len(l) + 1), Category: "internet", MachineID: "A", Person: n, OpenedBy: "dora", CreatedAt: agora})
	}
	conta("internet@A[1 2 3 4] ")
	// Em três lugares ao mesmo tempo, o problema é geral: um quadro no lugar de um por prédio.
	l = nil
	for i := range 6 {
		poe("internet", "AAABBB"[i:i+1], fmt.Sprint(i), time.Minute)
	}
	conta("internet@A[1 2 3] internet@B[4 5 6] ")
	for i := range 3 {
		poe("internet", "C", fmt.Sprint(i), time.Minute)
	}
	conta("internet@[1 2 3 4 5 6 7 8 9] ")
}
