package alerts

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/posture"
	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/store"
)

// O resolvido: só do que este canal avisou, uma vez; com a proteção piorada de novo, não.
func TestAvisoDoResolvido(t *testing.T) {
	ctx := context.Background()
	st, cx, agora := store.NewMemory(), &caixa{}, time.Now().UTC()
	w := &Watcher{Store: st, Mail: cx, Kinds: []string{KindDevices, KindPerf}, Resolved: true, Now: func() time.Time { return agora }}
	for _, id := range []string{"m1", "m2", "m3"} {
		if _, err := st.SaveInventory(ctx, id, protocol.InventoryReport{SchemaVersion: 1, Hash: id, OS: protocol.OSInfo{Hostname: "PC-" + id}}); err != nil {
			t.Fatal(err)
		}
	}
	muda := func(id, check string, to posture.Level, worse bool) {
		t.Helper()
		if err := st.SavePosture(ctx, store.MachinePosture{MachineID: id, SeenAt: agora}, []store.PostureEvent{{At: agora, Check: check, To: to, Worse: worse}}); err != nil {
			t.Fatal(err)
		}
	}
	passo := func() string {
		t.Helper()
		agora = agora.Add(5 * time.Minute)
		antes := len(cx.msgs)
		if _, err := w.Step(ctx); err != nil {
			t.Fatal(err)
		}
		return strings.Join(cx.msgs[antes:], "\n")
	}
	muda("m1", posture.Firewall, posture.Bad, true)
	muda("m3", posture.UAC, posture.OK, false) // melhorou sem ninguém ter avisado a piora
	if s := passo(); !strings.Contains(s, "menos protegido") || strings.Contains(s, "resolvido") {
		t.Fatalf("%s", s)
	}
	muda("m1", posture.Firewall, posture.OK, false)
	if s := passo(); !strings.Contains(s, "✅ 1 resolvido(s)") || !strings.Contains(s, "- PC-m1 · Firewall em ordem de novo") || strings.Contains(s, "m3") {
		t.Errorf("%s", s)
	}
	if s := passo(); s != "" {
		t.Errorf("repetiu: %s", s)
	}
	// Piorou, voltou e piorou entre duas passadas: não é resolvido.
	muda("m2", posture.SMB1, posture.Bad, true)
	passo()
	muda("m2", posture.SMB1, posture.OK, false)
	muda("m2", posture.SMB1, posture.Bad, true)
	if s := passo(); strings.Contains(s, "resolvido") {
		t.Errorf("%s", s)
	}
	w.Resolved = false
	muda("m2", posture.SMB1, posture.OK, false)
	if s := passo(); s != "" {
		t.Errorf("desligado: %s", s)
	}
	w.Resolved = true

	// O alerta de desempenho que abriu, avisou e fechou.
	pol := protocol.MonitorPolicy{CPUPct: 90, MemPct: 90, DiskFreePct: 10, Minutes: 3}
	lote := func(cpu float64) (l []protocol.PerfSample) {
		for i := range 12 {
			l = append(l, protocol.PerfSample{At: agora.Add(time.Duration(i-12) * time.Minute), CPU: cpu, Mem: 40})
		}
		return l
	}
	if ch, err := st.SavePerf(ctx, "m3", lote(98), pol, agora); err != nil || len(ch) != 1 {
		t.Fatalf("%+v %v", ch, err)
	}
	if s := passo(); !strings.Contains(s, "PC-m3 · CPU") {
		t.Fatalf("%s", s)
	}
	agora = agora.Add(30 * time.Minute)
	if _, err := st.SavePerf(ctx, "m3", lote(5), pol, agora); err != nil {
		t.Fatal(err)
	}
	if s := passo(); !strings.Contains(s, "- PC-m3 · CPU de volta ao normal") {
		t.Errorf("%s", s)
	}
}
