package alerts

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/posture"
	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/store"
)

// O aviso dos computadores menos protegidos: um só, junto por conferência; não repete; a
// mudança velha e a que melhorou não saem; desligado, nada.
func TestAvisoDosDispositivos(t *testing.T) {
	ctx := context.Background()
	st, cx, agora := store.NewMemory(), &caixa{}, time.Now().UTC()
	w := &Watcher{Store: st, Mail: cx, Kinds: []string{KindDevices}, PublicURL: "https://patchd.exemplo:8443", Now: func() time.Time { return agora }}
	muda := func(id string, at time.Time, check string, worse bool, detail string) {
		t.Helper()
		if _, err := st.SaveInventory(ctx, id, protocol.InventoryReport{SchemaVersion: 1, Hash: id, OS: protocol.OSInfo{Hostname: "PC-" + id}}); err != nil {
			t.Fatal(err)
		}
		if err := st.SavePosture(ctx, store.MachinePosture{MachineID: id, SeenAt: agora}, []store.PostureEvent{{At: at, Check: check, From: posture.OK, To: posture.Bad, Worse: worse, Detail: detail}}); err != nil {
			t.Fatal(err)
		}
	}
	for i := range 10 {
		muda(fmt.Sprintf("m%02d", i), agora, posture.Firewall, true, "desligado: pública")
	}
	muda("m00", agora, posture.Admins, true, "novo administrador:\nEXEMPLO\\ana")
	muda("m11", agora.Add(-48*time.Hour), posture.UAC, true, "velho")
	muda("m12", agora, posture.SMB1, false, "melhorou")
	if n, err := w.Step(ctx); n != 1 || err != nil {
		t.Fatalf("%d %v", n, err)
	}
	m := cx.msgs[0]
	for _, quer := range []string{"10 computador(es) menos protegido(s)", "Firewall (10)", "… e mais 2", "PC-m00 · novo administrador: EXEMPLO\\ana", "https://patchd.exemplo:8443/painel/seguranca"} {
		if !strings.Contains(m, quer) {
			t.Errorf("sem %q:\n%s", quer, m)
		}
	}
	for _, nao := range []string{"velho", "melhorou"} {
		if strings.Contains(m, nao) {
			t.Errorf("com %q", nao)
		}
	}
	if n, _ := w.Step(ctx); n != 0 {
		t.Error("repetiu")
	}
	muda("m01", agora, posture.AutoLogon, true, "")
	if n, _ := w.Step(ctx); n != 1 || !strings.Contains(cx.msgs[1], "PC-m01 · grave") || strings.Contains(cx.msgs[1], "Firewall") {
		t.Errorf("só o novo: %q", cx.msgs)
	}
	w.Kinds = nil // o padrão do e-mail: fora
	muda("m02", agora, posture.UAC, true, "")
	if n, _ := w.Step(ctx); n != 0 {
		t.Error("fora do padrão do e-mail")
	}
}
