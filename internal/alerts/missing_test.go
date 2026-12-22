package alerts

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/store"
)

// caixaUrgente: um canal que sabe tocar no horário de silêncio.
type caixaUrgente struct {
	caixa
	urgentes int
}

func (c *caixaUrgente) SendUrgent(ctx context.Context, subject, body string) error {
	c.urgentes++
	return c.Send(ctx, subject, body)
}

// O desaparecido que fala avisa uma vez por lugar, em qualquer escolha de avisos, com urgência; o
// caso encerrado não avisa.
func TestDesaparecidoDaSinal(t *testing.T) {
	ctx := context.Background()
	st := store.NewMemory()
	agora := time.Now().UTC()
	for _, id := range []string{"note-0001", "note-0002"} {
		_, _ = st.SaveInventory(ctx, id, protocol.InventoryReport{SchemaVersion: 1, Hash: id, OS: protocol.OSInfo{Hostname: strings.ToUpper(id)}})
	}
	caso, ok, err := st.OpenMissingCase(ctx, store.MissingCase{MachineID: "note-0001", Kind: store.MissingStolen, OpenedAt: agora, OpenedBy: "ana"})
	if !ok || err != nil {
		t.Fatal(ok, err)
	}
	cx := &caixaUrgente{}
	w := &Watcher{Store: st, Mail: cx, Kinds: []string{KindCampaigns}, PublicURL: "https://patchd.exemplo.local:8443", Now: func() time.Time { return agora }}
	passa := func(quer int) string {
		t.Helper()
		antes := len(cx.msgs)
		if _, err := w.Step(ctx); err != nil {
			t.Fatal(err)
		}
		if len(cx.msgs)-antes != quer {
			t.Fatalf("mandou %d, queria %d: %q", len(cx.msgs)-antes, quer, cx.msgs[antes:])
		}
		if quer == 0 {
			return ""
		}
		return cx.msgs[len(cx.msgs)-1]
	}
	passa(0)
	fora := store.MissingSighting{Last: agora, Relay: true, Net: "192.0.2.77", People: `Fulano de Tal (EXEMPLO\fulano)`}
	_ = st.AddMissingSighting(ctx, "note-0001", fora)
	m := passa(1)
	for _, quer := range []string{"🚨 NOTE-0001 deu sinal\n", "roubado ou furtado", "fora da rede, pelo relé (placas: 192.0.2.77) · usando: Fulano de Tal (EXEMPLO\\fulano)", "HAProxy", "/painel/desaparecidos/1"} {
		if !strings.Contains(m, quer) {
			t.Errorf("sem %q em %q", quer, m)
		}
	}
	fora.Last = agora.Add(time.Hour)
	_ = st.AddMissingSighting(ctx, "note-0001", fora) // o mesmo lugar
	passa(0)
	_ = st.AddMissingSighting(ctx, "note-0001", store.MissingSighting{Last: agora, Addr: "198.51.100.9", Net: "198.51.100.9"})
	if m = passa(1); !strings.Contains(m, "dentro da rede, 198.51.100.9\n") || strings.Contains(m, "HAProxy") {
		t.Errorf("de dentro: %q", m)
	}
	// Dois computadores na mesma passada: uma mensagem.
	_, _, _ = st.OpenMissingCase(ctx, store.MissingCase{MachineID: "note-0002", Kind: store.MissingLost, OpenedAt: agora, OpenedBy: "ana"})
	_ = st.AddMissingSighting(ctx, "note-0002", store.MissingSighting{Last: agora, Addr: "192.0.2.1"})
	_ = st.AddMissingSighting(ctx, "note-0001", store.MissingSighting{Last: agora, Addr: "192.0.2.2"})
	if m = passa(1); !strings.HasPrefix(m, "🚨 2 desaparecidos deram sinal\n") || !strings.Contains(m, "NOTE-0002 (perdido)") || !strings.HasSuffix(m, "/painel/desaparecidos") {
		t.Errorf("dois: %q", m)
	}
	if cx.urgentes != 3 {
		t.Errorf("urgentes: %d", cx.urgentes)
	}
	_ = st.AddMissingSighting(ctx, "note-0001", store.MissingSighting{Last: agora, Addr: "192.0.2.3"})
	_, _ = st.CloseMissingCase(ctx, caso, "ana", "devolvido", agora)
	passa(0)
}
