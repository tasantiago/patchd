package alerts

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/store"
)

// Isolar e voltar avisam uma vez cada, em qualquer escolha de avisos; o que ninguém pediu toca.
func TestAvisoDoIsolamento(t *testing.T) {
	ctx := context.Background()
	st := store.NewMemory()
	agora := time.Now().UTC()
	cx := &caixaUrgente{}
	w := &Watcher{Store: st, Mail: cx, Kinds: []string{KindCampaigns}, PublicURL: "https://patchd.exemplo.local:8443", Now: func() time.Time { return agora }}
	passa := func(quer, urgentes int) string {
		t.Helper()
		antes, u := len(cx.msgs), cx.urgentes
		if _, err := w.Step(ctx); err != nil {
			t.Fatal(err)
		}
		if len(cx.msgs)-antes != quer || cx.urgentes-u != urgentes {
			t.Fatalf("mandou %d (%d urgentes), queria %d (%d): %q", len(cx.msgs)-antes, cx.urgentes-u, quer, urgentes, cx.msgs[antes:])
		}
		return strings.Join(cx.msgs[antes:], "\n")
	}
	isola := func(id string, job int64) {
		t.Helper()
		_, _ = st.SaveInventory(ctx, id, protocol.InventoryReport{SchemaVersion: 1, Hash: id, OS: protocol.OSInfo{Hostname: strings.ToUpper(id)}})
		if _, ok, err := st.SaveIsolation(ctx, store.Isolation{MachineID: id, Reason: "abriu o anexo", RequestedAt: agora, RequestedBy: "ana", JobID: job, Until: agora.Add(24 * time.Hour)}); !ok || err != nil {
			t.Fatal(ok, err)
		}
	}
	diz := func(id string, job int64, on bool) {
		t.Helper()
		var r *store.IsolationReport
		if on {
			r = &store.IsolationReport{JobID: job, Since: agora, Until: agora.Add(24 * time.Hour), Proven: job != 2}
		}
		if err := st.ReportIsolation(ctx, id, r, agora); err != nil {
			t.Fatal(err)
		}
	}
	isola("note-0001", 1)
	passa(0, 0) // pedido, mas ainda não isolado
	diz("note-0001", 1, true)
	m := passa(1, 1)
	for _, quer := range []string{"NOTE-0001 isolado da rede", "pedido por ana", "abriu o anexo", "/painel/maquinas/note-0001?aba=seguranca"} {
		if !strings.Contains(m, quer) {
			t.Errorf("sem %q: %q", quer, m)
		}
	}
	if strings.Contains(m, "ATENÇÃO") {
		t.Errorf("confirmado, e duvidou: %q", m)
	}
	passa(0, 0)
	_, _ = st.ReleaseIsolation(ctx, "note-0001", "bia", agora)
	diz("note-0001", 1, false)
	if m = passa(1, 0); !strings.Contains(m, "NOTE-0001: fim do isolamento") || !strings.Contains(m, "devolvido à rede por bia") {
		t.Errorf("volta: %q", m)
	}
	isola("note-0001", 2)
	isola("note-0002", 3)
	diz("note-0001", 2, true)
	diz("note-0002", 3, true)
	if m = passa(1, 1); !strings.Contains(m, "2 computadores: isolado") || !strings.Contains(m, "ATENÇÃO") {
		t.Errorf("dois: %q", m)
	}
	diz("note-0002", 3, false)
	if m = passa(1, 1); !strings.Contains(m, "sem a TI pedir") {
		t.Errorf("desfeito na máquina: %q", m)
	}
}
