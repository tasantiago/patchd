package alerts

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/helpdesk"
	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/store"
)

// O e-mail do pedido de ajuda: o assunto, a pessoa e o computador, sem o texto dela; o que
// alguém já assumiu e o velho não saem; não repete.
func TestAvisoDaAjuda(t *testing.T) {
	ctx := context.Background()
	st, cx, agora := store.NewMemory(), &caixa{}, time.Now().UTC()
	w := &Watcher{Store: st, Mail: cx, Kinds: []string{KindHelp}, PublicURL: "https://patchd.exemplo.local", Now: func() time.Time { return agora }}
	if _, err := st.SaveInventory(ctx, "m1", protocol.InventoryReport{SchemaVersion: 1, Hash: "x", OS: protocol.OSInfo{Hostname: "PC-1"}}); err != nil {
		t.Fatal(err)
	}
	abre := func(pessoa, texto string, at time.Time) int64 {
		id, err := st.CreateHelpTicket(ctx, helpdesk.Ticket{MachineID: "m1", Account: `EXEMPLO\x`, Person: pessoa, Category: "acesso", Text: texto, CreatedAt: at})
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	abre("Ana Souza", "minha senha é 123", agora)
	abre("Velha", "x", agora.Add(-48*time.Hour))
	tk, _, _, _ := st.HelpTicket(ctx, abre("Assumido", "x", agora))
	n, ev, _ := helpdesk.Apply(tk, helpdesk.Take, "bia", "", agora)
	if err := st.SaveHelpTicket(ctx, n, ev); err != nil {
		t.Fatal(err)
	}
	if n, err := w.Step(ctx); n != 1 || err != nil {
		t.Fatalf("%d %v", n, err)
	}
	m := cx.msgs[0]
	for _, quer := range []string{"1 pedido(s) de ajuda", "nº 1 · Senha ou acesso · Ana Souza · PC-1", "https://patchd.exemplo.local/painel/atendimento"} {
		if !strings.Contains(m, quer) {
			t.Errorf("sem %q:\n%s", quer, m)
		}
	}
	for _, nao := range []string{"123", "Velha", "Assumido"} {
		if strings.Contains(m, nao) {
			t.Errorf("com %q", nao)
		}
	}
	if n, _ := w.Step(ctx); n != 0 {
		t.Error("repetiu")
	}
	// Encaminhado ao N2: outra equipe precisa saber, uma vez.
	tk, _, _, _ = st.HelpTicket(ctx, 1)
	n, ev, _ = helpdesk.Apply(tk, helpdesk.Escalate, "bia", "já troquei a senha", agora)
	if err := st.SaveHelpTicket(ctx, n, ev); err != nil {
		t.Fatal(err)
	}
	if n, err := w.Step(ctx); n != 1 || err != nil || !strings.Contains(cx.msgs[1], "nº 1 · N2 · Senha") || strings.Contains(cx.msgs[1], "troquei") {
		t.Errorf("N2: %d %v", n, err)
	}
	if n, _ := w.Step(ctx); n != 0 {
		t.Error("N2 repetiu")
	}
}
