package store

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/protocol"
)

type contratoRecuperacao interface {
	SaveInventory(ctx context.Context, machineID string, r protocol.InventoryReport) (bool, error)
	SaveRecoveries(ctx context.Context, machineID string, l []protocol.RecoveryIncident, now time.Time) error
	Recoveries(ctx context.Context, f RecoveryFilter) ([]Recovery, error)
	RetireMachine(ctx context.Context, id, reason, by string) (bool, error)
}

// A mesma ocorrência contada de novo é atualizada até acabar, e depois não muda; a lista tem teto; quem foi aposentado sai da lista geral.
func testarRecuperacoes(t *testing.T, st contratoRecuperacao) {
	ctx, a, b := context.Background(), "60ef97e4-0001", "60ef97e4-0002"
	agora := time.Now().UTC().Truncate(time.Second)
	for id, nome := range map[string]string{a: "LAB-01", b: ""} {
		if _, err := st.SaveInventory(ctx, id, protocol.InventoryReport{SchemaVersion: 1, Hash: "sha256:" + id, CollectedAt: agora, OS: protocol.OSInfo{Hostname: nome}}); err != nil {
			t.Fatal(err)
		}
	}
	guarda := func(id string, l ...protocol.RecoveryIncident) {
		t.Helper()
		if err := st.SaveRecoveries(ctx, id, l, agora); err != nil {
			t.Fatal(err)
		}
	}
	le := func(f RecoveryFilter) []Recovery {
		t.Helper()
		l, err := st.Recoveries(ctx, f)
		if err != nil {
			t.Fatal(err)
		}
		return l
	}
	if l := le(RecoveryFilter{}); len(l) != 0 {
		t.Fatalf("vazio: %+v", l)
	}
	desde, fim := agora.Add(-time.Hour), agora.Add(-50*time.Minute)
	guarda(a, protocol.RecoveryIncident{Since: desde, Problem: protocol.RecoveryStopped, Tries: 1, Failure: "acesso\x00 negado"})
	guarda(a, protocol.RecoveryIncident{Since: desde, Problem: protocol.RecoveryNoProgram, Tries: 2, FixedAt: &fim, Ours: true, Why: "apagado"})
	guarda(a, protocol.RecoveryIncident{Since: desde, Problem: protocol.RecoveryStopped, Tries: 9}) // atrasada: já tinha acabado
	guarda(b, protocol.RecoveryIncident{Since: agora.Add(-2 * time.Hour), Problem: protocol.RecoveryHung, Failure: "acesso\x00 negado"})
	l := le(RecoveryFilter{})
	if len(l) != 2 || l[0].MachineID != a || l[0].Hostname != "LAB-01" || l[0].Problem != protocol.RecoveryNoProgram || l[0].Tries != 2 || !l[0].Ours || l[0].FixedAt == nil || !l[0].FixedAt.Equal(fim) ||
		l[0].Why != "apagado" || !l[0].ReportedAt.Equal(agora) || l[0].LastSeenAt.IsZero() || l[1].FixedAt != nil || strings.Contains(l[1].Failure, "\x00") || !strings.HasPrefix(l[1].Failure, "acesso") {
		t.Fatalf("%+v", l)
	}
	if l := le(RecoveryFilter{Since: agora.Add(-90 * time.Minute)}); len(l) != 1 {
		t.Errorf("desde: %+v", l)
	}
	var muitas []protocol.RecoveryIncident
	for i := range maxRecoveries + 5 {
		muitas = append(muitas, protocol.RecoveryIncident{Since: agora.Add(-time.Duration(i) * time.Second), Problem: protocol.RecoveryStopped})
	}
	guarda(a, muitas...)
	if l := le(RecoveryFilter{MachineID: a}); len(l) != maxRecoveries || !l[0].Since.Equal(agora) {
		t.Errorf("o teto: %d", len(l))
	}
	if l := le(RecoveryFilter{MachineID: b, Limit: 1}); len(l) != 1 {
		t.Errorf("a do outro saiu junto: %+v", l)
	}
	if ok, err := st.RetireMachine(ctx, a, "trocada", "ana"); err != nil || !ok {
		t.Fatal(ok, err)
	}
	if l := le(RecoveryFilter{}); len(l) != 1 || l[0].MachineID != b {
		t.Errorf("a aposentada: %d", len(l))
	}
	if l := le(RecoveryFilter{MachineID: a, Limit: 3}); len(l) != 3 {
		t.Errorf("na página dela, ainda: %d", len(l))
	}
}

func TestRecuperacoesMemoria(t *testing.T) { testarRecuperacoes(t, NewMemory()) }

func TestRecuperacoesNaMesclaMemoria(t *testing.T) {
	m, agora := NewMemory(), time.Now().UTC()
	i := func(p string, d time.Duration) protocol.RecoveryIncident {
		return protocol.RecoveryIncident{Since: agora.Add(-d), Problem: p}
	}
	m.recoveries = []Recovery{{MachineID: "velha", RecoveryIncident: i("parado", time.Hour)}, {MachineID: "velha", RecoveryIncident: i("travado", 2*time.Hour)},
		{MachineID: "nova", RecoveryIncident: i("versao", time.Hour)}, {MachineID: "outra", RecoveryIncident: i("parado", time.Hour)}}
	m.mergeRecoveries("velha", "nova")
	n := map[string]string{}
	for _, r := range m.recoveries {
		n[r.MachineID] += r.Problem + " "
	}
	if n["nova"] != "versao travado " || n["outra"] != "parado " || len(n) != 2 {
		t.Errorf("%v", n)
	}
}

func TestRecuperacoesPostgres(t *testing.T) {
	ctx, pool := context.Background(), bancoDeTeste(t)
	if err := Migrate(ctx, pool, silencioso()); err != nil {
		t.Fatal(err)
	}
	st := NewPostgres(pool)
	testarRecuperacoes(t, st)

	// A mescla leva o histórico, e a retenção tira o que passou do prazo.
	agora := time.Now().UTC().Truncate(time.Second)
	const a, b = "60ef97e4-0001", "60ef97e4-0002"
	if err := st.SaveRecoveries(ctx, b, []protocol.RecoveryIncident{{Since: agora.Add(-RecoveryRetention - time.Hour), Problem: protocol.RecoveryStopped}, {Since: agora, Problem: protocol.RecoveryUpdate}}, agora); err != nil {
		t.Fatal(err)
	}
	if err := mergeRecoveries(ctx, pool, a, b); err != nil {
		t.Fatal(err)
	}
	l, err := st.Recoveries(ctx, RecoveryFilter{MachineID: b})
	if err != nil || len(l) < maxRecoveries || l[len(l)-1].Since.After(agora.Add(-RecoveryRetention)) {
		t.Fatal(len(l), err)
	}
	if o, err := st.Recoveries(ctx, RecoveryFilter{MachineID: a}); err != nil || len(o) != 0 {
		t.Error("ficou na antiga", len(o), err)
	}
	if _, err := st.Prune(ctx, Retention{}, agora, false); err != nil {
		t.Fatal(err)
	}
	if d, err := st.Recoveries(ctx, RecoveryFilter{MachineID: b}); err != nil || len(d) != len(l)-1 {
		t.Error("a retenção", len(d), len(l), err)
	}
}
