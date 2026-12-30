package alerts

import (
	"strings"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/store"
)

// O aviso espera pelo conserto e já diz o desfecho; o que não deu, e o que o patchd desistiu de consertar, avisam à parte.
func TestAvisoDaContaDeSuporte(t *testing.T) {
	ctx, st, agora := t.Context(), store.NewMemory(), time.Now().UTC()
	for _, id := range []string{"a", "b", "c"} {
		if _, err := st.SaveInventory(ctx, id, protocol.InventoryReport{SchemaVersion: 1, Hash: id, OS: protocol.OSInfo{Family: "linux", Hostname: "note-" + id}}); err != nil {
			t.Fatal(err)
		}
	}
	mexe := func(id string, muda func(*store.SupportIncident)) {
		t.Helper()
		l, _ := st.SupportIncidents(ctx, store.SupportIncidentFilter{MachineID: id, Open: true})
		if len(l) == 0 {
			if _, err := st.OpenSupportIncident(ctx, store.SupportIncident{MachineID: id, Account: "suporte", Problems: []string{protocol.SupportPassword}, At: agora}); err != nil {
				t.Fatal(err)
			}
			l, _ = st.SupportIncidents(ctx, store.SupportIncidentFilter{MachineID: id, Open: true})
		}
		if muda != nil {
			muda(&l[0])
			if err := st.UpdateSupportIncident(ctx, l[0]); err != nil {
				t.Fatal(err)
			}
		}
	}
	mail := &caixa{}
	w := &Watcher{Store: st, Kinds: []string{KindDevices}, Mail: mail, Now: func() time.Time { return agora }}
	passo := func(quer int) string {
		t.Helper()
		antes := len(mail.msgs)
		if n, err := w.Step(ctx); err != nil || n != quer {
			t.Fatalf("mandou %d, e era %d: %v", n, quer, err)
		}
		return strings.Join(mail.msgs[antes:], "\n")
	}
	mexe("a", nil)
	mexe("b", nil)
	passo(0) // ainda dá tempo de consertar
	mexe("a", func(i *store.SupportIncident) { i.ClosedAt, i.Fixed = &agora, true })
	mexe("c", func(i *store.SupportIncident) { i.Failure = "o sudo não voltou" })
	texto := passo(1)
	for _, quer := range []string{"2 computador(es)", "note-a · a senha foi mudada · já consertado", "note-c · a senha foi mudada · o conserto não deu: o sudo não voltou"} {
		if !strings.Contains(texto, quer) {
			t.Errorf("faltou %q em %s", quer, texto)
		}
	}
	if strings.Contains(texto, "note-b") {
		t.Error("o que ainda está sendo consertado entrou cedo")
	}
	agora = agora.Add(supportSettle)
	if texto = passo(1); !strings.Contains(texto, "note-b") || !strings.Contains(texto, "ainda sem conserto") || strings.Contains(texto, "note-a") {
		t.Errorf("%s", texto)
	}
	mexe("b", func(i *store.SupportIncident) { i.ClosedAt, i.Fixed = &agora, true })
	mexe("c", func(i *store.SupportIncident) { i.ClosedAt, i.Fixed = &agora, true })
	passo(0) // avisado aberto, não volta só para dizer que fechou
	mexe("a", func(i *store.SupportIncident) { i.Held = true })
	if texto = passo(1); !strings.Contains(texto, "note-a") || !strings.Contains(texto, "repetiu demais") {
		t.Errorf("%s", texto)
	}
	passo(0)
}
