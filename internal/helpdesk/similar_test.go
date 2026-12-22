package helpdesk

import (
	"testing"
	"time"
)

func TestJaResolvidoAssim(t *testing.T) {
	d := func(n int) *time.Time { x := time.Date(2026, 1, n, 9, 0, 0, 0, time.UTC); return &x }
	p := func(id int64, cat, maq, texto, fix string, dia int) Solved {
		return Solved{Ticket{ID: id, Category: cat, MachineID: maq, Text: texto, ClosedAt: d(dia), ClosedBy: "bia"}, fix}
	}
	s := []Solved{
		p(1, "impressora", "a", "A impressora do balcão não imprime", "Troquei o cabo de rede dela.", 1),
		p(2, "impressora", "b", "fila travada, impressões paradas", "Esvaziei a fila e reiniciei o spooler", 2),
		p(3, "impressora", "c", "FILAS presas de novo", "esvaziei a fila  e reiniciei o spooler.", 3),
		p(4, "impressora", "d", "sem toner", "ok", 9), // não ensina nada
		p(5, "internet", "a", "fila travada", "Outro assunto, não serve", 9),
		p(6, "impressora", "e", "imprime em branco", "Troquei o toner da bandeja", 8),
		p(7, "impressora", "x", "nada a ver", "Instalei o driver novo", 4),
	}
	l := Similar(Ticket{ID: 9, Category: "impressora", MachineID: "x", Text: "Minha fila está travada!"}, s, 3)
	if len(l) != 3 {
		t.Fatalf("%+v", l)
	}
	if l[0].Fix != "Instalei o driver novo" || !l[0].Same || l[0].Times != 1 { // o mesmo computador vale mais que duas palavras
		t.Errorf("0: %+v", l[0])
	}
	if l[1].Times != 2 || l[1].ID != 3 || l[1].By != "bia" || !l[1].At.Equal(*d(3)) || l[1].Same {
		t.Errorf("a mesma solução conta junto, com o pedido mais novo: %+v", l[1])
	}
	if l[2].ID != 6 {
		t.Errorf("sem palavra em comum, o mais novo: %+v", l[2])
	}
	if l := Similar(Ticket{ID: 1, Category: "impressora", Text: "x"}, s[:1], 3); len(l) != 0 {
		t.Errorf("o próprio pedido não conta: %+v", l)
	}
	o := []Solved{p(1, "outro", "", "cadeira quebrada", "Chamei a manutenção", 1), p(2, "outro", "", "relógio de ponto", "É com o RH, avisei", 1)}
	if l := Similar(Ticket{ID: 9, Category: "outro", Text: "o relógio parou"}, o, 3); len(l) != 1 || l[0].ID != 2 {
		t.Errorf("em Outro, só com algo em comum: %+v", l)
	}
	if l := Similar(Ticket{ID: 9, Category: "outro"}, o, 3); len(l) != 0 {
		t.Errorf("a máquina apagada não é a mesma máquina: %+v", l)
	}
}
