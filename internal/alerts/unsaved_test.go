package alerts

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/store"
)

// soLeitura: o banco com o disco cheio: lê e não grava os avisos mandados.
type soLeitura struct {
	*store.Memory
	cheio bool
}

func (s *soLeitura) MarkNotificationsSent(ctx context.Context, keys []string, at time.Time) error {
	if s.cheio {
		return errors.New("could not extend file: No space left on device")
	}
	return s.Memory.MarkNotificationsSent(ctx, keys, at)
}

// Com o banco só de leitura, o aviso sai uma vez, e não a cada passada; quando o banco volta, a
// chave é guardada, e nem um servidor reiniciado o repete.
func TestAvisoNaoSeRepeteComOBancoSoLeitura(t *testing.T) {
	ctx := context.Background()
	st := &soLeitura{Memory: store.NewMemory(), cheio: true}
	agora := time.Now()
	if _, err := st.SaveInventory(ctx, "m-1", protocol.InventoryReport{SchemaVersion: 1, Hash: "h", OS: protocol.OSInfo{Hostname: "PC900001"}}); err != nil {
		t.Fatal(err)
	}
	pede := func(conta string) {
		if _, err := st.CreateSelfServiceRequest(ctx, store.SelfServiceRequest{MachineID: "m-1", Account: conta, AppID: "7zip", Action: "instalar", Version: "24.08"}); err != nil {
			t.Fatal(err)
		}
	}
	pede(`EXEMPLO\ana.souza`)
	c := &caixa{}
	w := &Watcher{Store: st, Mail: c, Kinds: []string{KindRequests}, Now: func() time.Time { return agora }}
	passa := func(w *Watcher) { _, _ = w.Step(ctx) }
	passa(w)
	passa(w)
	passa(w)
	if n := len(c.msgs); n != 1 {
		t.Fatalf("%d e-mails do mesmo pedido em três passadas", n)
	}
	pede(`EXEMPLO\bia.lima`) // um aviso novo sai, só com o que é novo
	passa(w)
	if n := len(c.msgs); n != 2 {
		t.Fatalf("o pedido novo: %d e-mails", n)
	}
	st.cheio = false
	passa(w)
	if n := len(c.msgs); n != 2 {
		t.Errorf("o banco voltou: %d e-mails", n)
	}
	outro := &caixa{}
	passa(&Watcher{Store: st, Mail: outro, Kinds: []string{KindRequests}, Now: func() time.Time { return agora }})
	if n := len(outro.msgs); n != 0 {
		t.Errorf("o servidor reiniciado repetiu %d avisos", n)
	}
}
