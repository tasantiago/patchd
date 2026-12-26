package alerts

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/store"
)

// Os avisos urgentes mantêm as evidências e o horário original para o canal
// aplicar a formatação e o fuso do painel.
func TestCartoesDeSeguranca(t *testing.T) {
	ctx := context.Background()
	st := store.NewMemory()
	w := &Watcher{Store: st}
	now := time.Now().UTC()
	const id = "note-0001"
	const security = "/painel/maquinas/note-0001?aba=seguranca"
	if _, err := st.SaveInventory(ctx, id, protocol.InventoryReport{SchemaVersion: 1, Hash: id, OS: protocol.OSInfo{Hostname: "NOTE-0001"}}); err != nil {
		t.Fatal(err)
	}
	check := func(collect func(context.Context, time.Time) ([]message, error), at time.Time, path string, want ...string) {
		t.Helper()
		msgs, err := collect(ctx, now)
		if err != nil || len(msgs) != 1 || !msgs[0].urgent {
			t.Fatalf("esperava um aviso urgente, recebi %+v, erro %v", msgs, err)
		}
		c := msgs[0].card
		var fields []string
		foundTime := false
		for i, line := range c.Lines {
			if line.Continuation != (i > 0) {
				t.Errorf("ocorrência dividida em vários blocos: %+v", c.Lines)
			}
			foundTime = foundTime || line.At.Equal(at)
			fields = append(fields, line.Label, line.Code, line.Text)
		}
		if !foundTime || c.Path != path || c.Title == "" || c.Icon == "" {
			t.Errorf("cartão incompleto ou horário incorreto: %+v", c)
		}
		content := strings.Join(append(fields, c.Hint), "\n")
		for _, s := range append(want, "NOTE-0001") {
			if !strings.Contains(content, s) {
				t.Errorf("faltou %q em %q", s, content)
			}
		}
	}

	hit := protocol.BaitHit{At: now.Add(-time.Minute), Folder: "A&B", What: []string{"foto.jpg"}, Error: "sem firewall",
		Writers: []protocol.BaitWriter{{Name: "cifra.exe", PID: 7}}}
	if _, err := st.SaveBaitHits(ctx, id, []protocol.BaitHit{hit}, now); err != nil {
		t.Fatal(err)
	}
	check(w.baits, hit.At, security, hit.Folder, hit.What[0], hit.Error, "cifra.exe", "PID 7")

	until := now.Add(time.Hour)
	if _, ok, err := st.SaveIsolation(ctx, store.Isolation{MachineID: id, RequestedAt: now, RequestedBy: "ana", Reason: "abriu o anexo", JobID: 1, Until: until}); !ok || err != nil {
		t.Fatal(ok, err)
	}
	if err := st.ReportIsolation(ctx, id, &store.IsolationReport{JobID: 1, Since: now, Until: until}, now); err != nil {
		t.Fatal(err)
	}
	check(w.isolations, until, security, "ana", "abriu o anexo", "não confirmado")
	if err := st.ReportIsolation(ctx, id, nil, now); err != nil {
		t.Fatal(err)
	}
	check(w.isolations, now, security, "sem a TI pedir")

	if _, ok, err := st.OpenMissingCase(ctx, store.MissingCase{MachineID: id, Kind: store.MissingLost, OpenedAt: now, OpenedBy: "ana"}); !ok || err != nil {
		t.Fatal(ok, err)
	}
	if err := st.AddMissingSighting(ctx, id, store.MissingSighting{Last: now, Relay: true, Net: "192.0.2.9", People: "bia"}); err != nil {
		t.Fatal(err)
	}
	check(w.missing, now, "/painel/desaparecidos/1", "perdido", "192.0.2.9", "bia", "HAProxy")
}
