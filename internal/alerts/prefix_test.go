package alerts

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/store"
)

// Dois canais no mesmo banco (e-mail e Telegram): cada um manda o aviso uma vez; o canal que
// falhou manda na próxima passada, sem o outro repetir.
func TestDoisCanaisComChavesProprias(t *testing.T) {
	ctx := context.Background()
	st := store.NewMemory()
	agora := time.Now().UTC()
	_, _ = st.SaveInventory(ctx, "60ef97e4-0001", protocol.InventoryReport{SchemaVersion: 1, Hash: "h", OS: protocol.OSInfo{Hostname: "estacao-01"}})
	if _, err := st.CreateSelfServiceRequest(ctx, store.SelfServiceRequest{MachineID: "60ef97e4-0001", Account: `EXEMPLO\ana.souza`, AppID: "7zip", Action: "instalar", Version: "24.08"}); err != nil {
		t.Fatal(err)
	}
	email, tg := &caixa{}, &caixa{falha: errors.New("telegram fora do ar")}
	we := &Watcher{Store: st, Mail: email, Kinds: []string{KindRequests}, Now: func() time.Time { return agora }}
	wt := &Watcher{Store: Prefixed{Store: st, Prefix: "telegram:"}, Mail: tg, Kinds: []string{KindRequests}, Now: func() time.Time { return agora }}
	if n, err := we.Step(ctx); n != 1 || err != nil {
		t.Fatalf("e-mail: %d %v", n, err)
	}
	if n, err := wt.Step(ctx); n != 0 || err == nil {
		t.Fatalf("telegram com falha: %d %v", n, err)
	}
	tg.falha = nil
	if n, err := wt.Step(ctx); n != 1 || err != nil || len(tg.msgs) != 1 {
		t.Fatalf("telegram de volta: %d %v %v", n, err, tg.msgs)
	}
	if n, _ := we.Step(ctx); n != 0 || len(email.msgs) != 1 {
		t.Errorf("e-mail repetiu: %d, %d mensagens", n, len(email.msgs))
	}
	if n, _ := wt.Step(ctx); n != 0 || len(tg.msgs) != 1 {
		t.Errorf("telegram repetiu: %d, %d mensagens", n, len(tg.msgs))
	}
}
