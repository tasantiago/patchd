package alerts

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/store"
)

// Um aviso só, com os não instalados antes; não repete, não fala do reconhecido, e avisa quando volta.
func TestAvisoDoAntivirus(t *testing.T) {
	ctx := t.Context()
	st, cx, agora := store.NewMemory(), &caixa{}, time.Now().UTC()
	w := &Watcher{Store: st, Mail: cx, Kinds: []string{KindDevices}, Resolved: true, PublicURL: "https://patchd.exemplo:8443", Now: func() time.Time { return agora }}
	var ids []string
	passa := func(kind string, fixed, out []string, ids ...string) {
		t.Helper()
		for i := range 2 {
			var f []store.AntivirusFinding
			for _, id := range ids {
				f = append(f, store.AntivirusFinding{MachineID: id, Kind: kind, Detail: "Fora de execução: SvcExemplo", At: agora.Add(time.Duration(i-1) * time.Hour)})
			}
			if _, _, err := st.SaveAntivirusCheck(ctx, f, fixed, out, agora, 30*time.Minute); err != nil {
				t.Fatal(err)
			}
		}
	}
	for i := range 25 {
		id := fmt.Sprintf("m%02d", i)
		if _, err := st.SaveInventory(ctx, id, protocol.InventoryReport{SchemaVersion: 1, Hash: id, OS: protocol.OSInfo{Hostname: "PC-" + id}}); err != nil {
			t.Fatal(err)
		}
		if i < 24 {
			ids = append(ids, id)
		}
	}
	passa(store.AntivirusStopped, nil, nil, ids[1:]...)
	passa(store.AntivirusAbsent, nil, nil, "m00", "m24")
	l, _ := st.AntivirusAlerts(ctx, store.AntivirusFilter{Open: true})
	for _, a := range l {
		if a.MachineID == "m05" {
			_, _ = st.AckAntivirusAlerts(ctx, []int64{a.ID}, "ana", "", agora)
		}
	}
	if n, err := w.Step(ctx); n != 1 || err != nil {
		t.Fatal(n, err)
	}
	m := cx.msgs[0]
	for _, quer := range []string{"24 computadores sem antivírus", "2 sem ele instalado, 22 com ele parado", "PC-m24 · não instalado · Fora de execução: SvcExemplo", "e mais 4", "https://patchd.exemplo:8443/painel/alertas/antivirus"} {
		if !strings.Contains(m, quer) {
			t.Errorf("sem %q:\n%s", quer, m)
		}
	}
	if strings.Contains(m, "PC-m05") || strings.Index(m, "PC-m24") > strings.Index(m, "PC-m01") {
		t.Errorf("o reconhecido ou a ordem:\n%s", m)
	}
	if n, _ := w.Step(ctx); n != 0 {
		t.Error("repetiu")
	}
	passa(store.AntivirusStopped, []string{"m00"}, []string{"m01"}) // um voltou; o outro só saiu da conferência
	if n, _ := w.Step(ctx); n != 1 || !strings.Contains(cx.msgs[1], "PC-m00 · Antivírus rodando de novo") || strings.Contains(cx.msgs[1], "PC-m01") {
		t.Errorf("a volta: %q", cx.msgs[1:])
	}
}
