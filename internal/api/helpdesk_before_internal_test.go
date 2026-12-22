package api

import (
	"strings"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/helpdesk"
	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/store"
)

// "Ontem funcionava": o que mudou nos três dias antes do pedido, com o que a pessoa citou na frente; o que
// veio depois dele, ou muito antes, não explica nada.
func TestOQueMudouAntesDoPedido(t *testing.T) {
	agora := time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC)
	inv := func(sw ...string) (r protocol.InventoryReport) {
		for _, n := range sw {
			nome, versao, _ := strings.Cut(n, "=")
			r.Software = append(r.Software, protocol.Software{Name: nome, Version: versao})
		}
		return r
	}
	h := historicoFalso{Store: store.NewMemory(), at: agora, rep: map[string][]any{"inventario": { // um por dia, do mais novo para o mais velho
		inv("Editor=2", "Barra=1", "Depois=9"), // hoje, depois do pedido
		inv("Editor=2", "Barra=1"),             // ontem: a barra entrou
		inv("Editor=2"),                        // anteontem: o editor mudou
		inv("Editor=1"),
		inv("Editor=1"),
		inv("Editor=1", "Antigo=1"), // saiu há mais de três dias
	}}}
	a := &api{now: func() time.Time { return agora }, store: h}
	pedido := helpdesk.Ticket{ID: 1, MachineID: "m", Text: "o EDITOR não abre", CreatedAt: agora.Add(-3 * time.Hour)}
	l, err := a.changedBefore(t.Context(), pedido)
	if err != nil {
		t.Fatal(err)
	}
	if len(l) != 2 || !l[0].Cited || l[0].Text != "Editor (1 → 2)" || l[1].Cited || l[1].Text != "Barra 1" || l[0].When != "20/12 12:00" {
		t.Fatalf("%+v", l)
	}
	if s := string(tgBefore(l)); !strings.Contains(s, "Mudou pouco antes") || strings.Count(s, "•") != 2 || !strings.Contains(s, "20/12 12:00, Programa atualizado: Editor (1 → 2)") {
		t.Error(s)
	}
	if tgBefore(nil) != "" {
		t.Error("sem mudança, nada a dizer")
	}
	pedido.Text, pedido.CreatedAt = "sem rede", agora.Add(-47*time.Hour) // a barra veio depois; a saída do antigo entra na janela
	if l, _ := a.changedBefore(t.Context(), pedido); len(l) != 2 || l[0].Cited || l[1].Text != "Antigo" {
		t.Errorf("%+v", l)
	}
	pedido.MachineID = ""
	if l, err := a.changedBefore(t.Context(), pedido); err != nil || l != nil {
		t.Errorf("sem computador: %+v %v", l, err)
	}
	// Só ligou e desligou: não é mudança.
	boot := agora.Add(-10 * time.Hour)
	h.rep = map[string][]any{"buscas": {protocol.PatchScanReport{Reboot: &protocol.RebootStatus{LastBoot: &boot}}}}
	a.store = h
	if l, err := a.changedBefore(t.Context(), helpdesk.Ticket{MachineID: "m", CreatedAt: agora}); err != nil || len(l) != 0 {
		t.Errorf("%+v %v", l, err)
	}
}
