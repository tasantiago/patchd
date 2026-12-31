package store

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"github.com/tasantiago/patchd/internal/biospw"
	"github.com/tasantiago/patchd/internal/identity"
	"github.com/tasantiago/patchd/internal/machinebox"
	"github.com/tasantiago/patchd/internal/protocol"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

type mergeTestStore interface {
	contratoAposentadoria
	contratoGuardaBIOS
	MergeMachines(context.Context, string, string, string, AuditEvent) error
	MachineMergeMembers(context.Context, string) ([]MachineMerge, error)
	MachineReportHistory(context.Context, string, string, int64) ([]MachineReportRecord, error)
	MachineReportByID(context.Context, string, string, int64) (json.RawMessage, error)
	LatestInventory(context.Context, string) (protocol.InventoryReport, bool, error)
	NextJobID(context.Context) (int64, error)
	CreateJob(context.Context, NewJob) error
	Jobs(context.Context, string, int) ([]JobRow, error)
	DeliverJobs(context.Context, string, time.Time) ([]protocol.SignedJob, error)
	FinishJob(context.Context, int64, string, string, time.Time) (bool, error)
	AuditEvents(context.Context, AuditFilter) ([]AuditEvent, error)
}

func testMergeMachines(t *testing.T, st mergeTestStore) {
	ctx := context.Background()
	now := time.Now().UTC()
	_, tokenHash := identity.NewSecret(identity.EnrollmentPrefix)
	if _, err := st.CreateEnrollmentToken(ctx, tokenHash, "merge test", now.Add(time.Hour), 3); err != nil {
		t.Fatal(err)
	}
	hashes := map[string][]byte{}
	for _, id := range []string{"merge-old", "merge-current", "merge-next"} {
		nm, _ := novaMaquina()
		nm.ID = id
		hashes[id] = nm.CredentialHash
		if _, err := st.Enroll(ctx, tokenHash, nm); err != nil {
			t.Fatal(err)
		}
		if _, err := st.SaveInventory(ctx, id, protocol.InventoryReport{SchemaVersion: 1, Hash: "history-" + id, CollectedAt: now, OS: protocol.OSInfo{Hostname: id}}); err != nil {
			t.Fatal(err)
		}
	}
	key, err := machinebox.Generate()
	if err != nil {
		t.Fatal(err)
	}
	pub, _ := machinebox.Public(key)
	password, _ := biospw.Generate()
	envelope, err := biospw.Seal(pub, "merge-old", password)
	if err != nil {
		t.Fatal(err)
	}
	guard, created, err := st.CreateBIOSPassword(ctx, BIOSPassword{MachineID: "merge-old", Escrow: envelope, EscrowKeyID: machinebox.KeyID(pub), CreatedAt: now, CreatedBy: "admin"})
	if err != nil || !created {
		t.Fatal("guard creation", err)
	}
	if _, err := st.AttachBIOSJob(ctx, guard.ID, 9001, now); err != nil {
		t.Fatal(err)
	}
	if _, err := st.SettleBIOSPassword(ctx, guard.ID, 9001, BIOSActive, "gravação comprovada", now); err != nil {
		t.Fatal(err)
	}
	makeJob := func(id string) int64 {
		t.Helper()
		n, err := st.NextJobID(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if err := st.CreateJob(ctx, NewJob{ID: n, MachineID: id, Type: "rescan", Signed: protocol.SignedJob{Payload: "original-signed-payload", Signature: "sig"}, CreatedBy: "admin", NotAfter: now.Add(time.Hour)}); err != nil {
			t.Fatal(err)
		}
		return n
	}
	busy := makeJob("merge-old")
	if _, err := st.DeliverJobs(ctx, "merge-old", now); err != nil {
		t.Fatal(err)
	}
	event := AuditEvent{At: now, Username: "admin", Source: "local"}
	if err := st.MergeMachines(ctx, "merge-old", "merge-current", "Agente reinstalado no mesmo equipamento", event); !errors.Is(err, ErrMergeBusy) {
		t.Fatalf("in-flight work: %v", err)
	}
	if _, found, err := st.MachineByCredential(ctx, hashes["merge-old"]); !found || err != nil {
		t.Fatal("busy merge changed credential")
	}
	if _, err := st.FinishJob(ctx, busy, "concluido", "done", now); err != nil {
		t.Fatal(err)
	}
	makeJob("merge-old")
	if err := st.MergeMachines(ctx, "merge-old", "merge-current", "Agente reinstalado no mesmo equipamento", event); err != nil {
		t.Fatal(err)
	}
	if _, found, err := st.MachineByCredential(ctx, hashes["merge-old"]); found || err != nil {
		t.Fatal("old credential still works", err)
	}
	if id, found, err := st.MachineByCredential(ctx, hashes["merge-current"]); !found || err != nil || id != "merge-current" {
		t.Fatal("current credential changed", err)
	}
	if restored, err := st.RestoreMachine(ctx, "merge-old"); restored || err != nil {
		t.Fatal("revived incorporated identity", err)
	}
	preserved, found, err := st.BIOSPasswordByID(ctx, guard.ID)
	if err != nil || !found || preserved.MachineID != "merge-old" || !bytes.Equal(envelope, preserved.Escrow) {
		t.Fatal("encrypted history changed", err)
	}
	opened, err := biospw.Open(key, preserved.MachineID, preserved.Escrow)
	if err != nil || opened != password {
		t.Fatal("lost BIOS password", err)
	}
	if _, err := biospw.Open(key, "merge-current", preserved.Escrow); !errors.Is(err, biospw.ErrOtherMachine) {
		t.Fatal("original binding was lost")
	}
	reports, err := st.MachineReportHistory(ctx, "merge-old", "inventario", 0)
	if err != nil || len(reports) != 1 {
		t.Fatal("lost old inventory", err)
	}
	report, err := st.MachineReportByID(ctx, "merge-old", "inventario", reports[0].ID)
	if err != nil || !bytes.Contains(report, []byte("merge-old")) {
		t.Fatal("old report unreadable", err)
	}
	inv, found, err := st.LatestInventory(ctx, "merge-current")
	if err != nil || !found || inv.OS.Hostname != "merge-current" {
		t.Fatal("overwrote current inventory", err)
	}
	jobRows, err := st.Jobs(ctx, "merge-old", 10)
	if err != nil || len(jobRows) != 2 || jobRows[0].State != "cancelado" {
		t.Fatal("job history lost", err)
	}
	audit, err := st.AuditEvents(ctx, AuditFilter{Action: "maquina.mesclar"})
	if err != nil || len(audit) != 1 || audit[0].Target != "merge-current" {
		t.Fatal("merge audit missing", err)
	}
	if err := st.MergeMachines(ctx, "merge-current", "merge-old", "Tentativa de ciclo de identidades", event); !errors.Is(err, ErrMergeInvalid) {
		t.Fatal("accepted a cycle", err)
	}
	if err := st.MergeMachines(ctx, "merge-current", "merge-next", "Nova reinstalação no mesmo equipamento", event); err != nil {
		t.Fatal(err)
	}
	members, err := st.MachineMergeMembers(ctx, "merge-old")
	if err != nil || len(members) != 3 {
		t.Fatal("lost nested history", err)
	}
	for _, m := range members {
		if m.TargetID != "merge-next" {
			t.Fatal("group not flattened")
		}
	}
}

// As exceções na mescla (docs/excecoes.md): a da tela termina, a da BIOS segue com o equipamento.
func testarExcecoes(t *testing.T, st interface {
	mergeTestStore
	GrantException(ctx context.Context, x MachineException) (int64, error)
	EndException(ctx context.Context, id int64, by, reason string, at time.Time) (bool, error)
	UseException(ctx context.Context, id int64, by string, at time.Time) error
	Exceptions(ctx context.Context, f ExceptionFilter) ([]MachineException, error)
}, novo func(id string)) {
	ctx, t0 := context.Background(), time.Date(2026, 12, 31, 9, 0, 0, 0, time.UTC)
	novo("m-tv")
	novo("m-outro")
	ate := t0.AddDate(0, 0, 90)
	da := func(kind, id, reason string, until *time.Time) int64 {
		t.Helper()
		n, err := st.GrantException(ctx, MachineException{Kind: kind, MachineID: id, Account: `EXEMPLO\painel`, Reason: reason, By: "ana", At: t0, Until: until})
		if err != nil {
			t.Fatal(err)
		}
		return n
	}
	lista := func(f ExceptionFilter) []MachineException {
		t.Helper()
		l, err := st.Exceptions(ctx, f)
		if err != nil {
			t.Fatal(err)
		}
		return l
	}
	um := da(ExceptionScreen, "m-tv", "painel do saguão", &ate)
	dois := da(ExceptionScreen, "m-tv", "painel do saguão, renovada", &ate) // renovar encerra a anterior
	bios := da(ExceptionBIOS, "m-tv", "servidor de arquivos", nil)
	if err := st.UseException(ctx, dois, "bia", t0.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	abertas := lista(ExceptionFilter{MachineID: "m-tv", Open: true})
	if len(abertas) != 2 || abertas[0].ID != bios || abertas[1].ID != dois || abertas[1].Uses != 1 || abertas[1].UsedBy != "bia" || !abertas[1].UsedAt.Equal(t0.Add(time.Hour)) || !abertas[1].Until.Equal(ate) {
		t.Fatalf("abertas: %+v", abertas)
	}
	if !abertas[1].Live(ate.Add(-time.Second)) || abertas[1].Live(ate) || !abertas[0].Live(ate.AddDate(9, 0, 0)) {
		t.Error("prazo: vale até ele, e a sem prazo vale sempre")
	}
	todas := lista(ExceptionFilter{Kind: ExceptionScreen})
	if len(todas) != 2 || todas[1].ID != um || todas[1].EndReason != "trocada por outra" || todas[1].EndedBy != "ana" || todas[1].Live(t0) {
		t.Fatalf("histórico: %+v", todas)
	}
	if ok, err := st.EndException(ctx, um, "bia", "x", t0); ok || err != nil {
		t.Errorf("encerrou a que já tinha terminado: %v %v", ok, err)
	}
	if ok, err := st.EndException(ctx, 9999, "bia", "x", t0); ok || err != nil {
		t.Errorf("encerrou a que não existe: %v %v", ok, err)
	}

	if err := st.MergeMachines(ctx, "m-tv", "m-outro", "o mesmo computador", AuditEvent{At: t0.Add(2 * time.Hour), Username: "carla", Action: "maquina.mesclar", Target: "m-outro"}); err != nil {
		t.Fatal(err)
	}
	abertas = lista(ExceptionFilter{MachineID: "m-outro", Open: true})
	if len(abertas) != 1 || abertas[0].ID != bios {
		t.Errorf("depois da mescla: %+v", abertas)
	}
	if l := lista(ExceptionFilter{MachineID: "m-outro", Kind: ExceptionScreen}); len(l) != 2 || l[0].EndedBy != "carla" || l[0].Uses != 1 {
		t.Errorf("o histórico não seguiu: %+v", l)
	}
	if ok, err := st.EndException(ctx, bios, "bia", "encerrada no painel", t0.Add(3*time.Hour)); !ok || err != nil {
		t.Errorf("encerrar: %v %v", ok, err)
	}
	if l := lista(ExceptionFilter{Open: true}); len(l) != 0 {
		t.Errorf("sobrou: %+v", l)
	}
}

func registraPara(t *testing.T, st mergeTestStore) func(id string) {
	_, tokenHash := identity.NewSecret(identity.EnrollmentPrefix)
	if _, err := st.CreateEnrollmentToken(context.Background(), tokenHash, "teste", time.Now().Add(time.Hour), 9); err != nil {
		t.Fatal(err)
	}
	return func(id string) {
		nm, _ := novaMaquina()
		nm.ID = id
		if _, err := st.Enroll(context.Background(), tokenHash, nm); err != nil {
			t.Fatal(err)
		}
	}
}

func TestExcecoesMemoria(t *testing.T) {
	st := NewMemory()
	testarExcecoes(t, st, registraPara(t, st))
}

func TestExcecoesPostgres(t *testing.T) {
	pool := bancoDeTeste(t)
	if err := Migrate(context.Background(), pool, silencioso()); err != nil {
		t.Fatal(err)
	}
	st := NewPostgres(pool)
	testarExcecoes(t, st, registraPara(t, st))
}

func TestMergeMachinesMemory(t *testing.T) { testMergeMachines(t, NewMemory()) }
func TestMergeMachinesPostgres(t *testing.T) {
	pool := bancoDeTeste(t)
	if err := Migrate(context.Background(), pool, silencioso()); err != nil {
		t.Fatal(err)
	}
	testMergeMachines(t, NewPostgres(pool))
}

func testConcurrentMachineMerge(t *testing.T, st mergeTestStore) {
	ctx := context.Background()
	for _, id := range []string{"concurrent-source", "concurrent-a", "concurrent-b"} {
		if _, err := st.SaveInventory(ctx, id, protocol.InventoryReport{SchemaVersion: 1, Hash: id}); err != nil {
			t.Fatal(err)
		}
	}
	var wg sync.WaitGroup
	var wins atomic.Int32
	for _, target := range []string{"concurrent-a", "concurrent-b"} {
		wg.Go(func() {
			err := st.MergeMachines(ctx, "concurrent-source", target, "Registro duplicado confirmado pelo administrador", AuditEvent{At: time.Now().UTC(), Username: "admin"})
			if err == nil {
				wins.Add(1)
			} else if !errors.Is(err, ErrMergeInvalid) {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	if wins.Load() != 1 {
		t.Fatalf("concurrent merge winners: %d", wins.Load())
	}
	group, err := st.MachineMergeMembers(ctx, "concurrent-source")
	if err != nil || len(group) != 2 {
		t.Fatal("invalid merged group", err)
	}
}
func TestConcurrentMachineMergeMemory(t *testing.T) { testConcurrentMachineMerge(t, NewMemory()) }
func TestConcurrentMachineMergePostgres(t *testing.T) {
	pool := bancoDeTeste(t)
	if err := Migrate(context.Background(), pool, silencioso()); err != nil {
		t.Fatal(err)
	}
	testConcurrentMachineMerge(t, NewPostgres(pool))
}
func TestMachineMergeAuditFailureRollsBackPostgres(t *testing.T) {
	pool := bancoDeTeste(t)
	ctx := context.Background()
	if err := Migrate(ctx, pool, silencioso()); err != nil {
		t.Fatal(err)
	}
	st := NewPostgres(pool)
	for _, id := range []string{"audit-source", "audit-target"} {
		if _, err := st.SaveInventory(ctx, id, protocol.InventoryReport{SchemaVersion: 1, Hash: id}); err != nil {
			t.Fatal(err)
		}
	}
	_, err := pool.Exec(ctx, `CREATE FUNCTION reject_merge_audit() RETURNS trigger LANGUAGE plpgsql AS $$
 BEGIN IF NEW.action='maquina.mesclar' THEN RAISE EXCEPTION 'test audit failure'; END IF; RETURN NEW; END; $$;
 CREATE TRIGGER reject_merge_audit BEFORE INSERT ON audit_events FOR EACH ROW EXECUTE FUNCTION reject_merge_audit();`)
	if err != nil {
		t.Fatal(err)
	}
	if err := st.MergeMachines(ctx, "audit-source", "audit-target", "Registro duplicado confirmado pelo administrador", AuditEvent{At: time.Now().UTC(), Username: "admin"}); err == nil {
		t.Fatal("merge succeeded without audit")
	}
	members, err := st.MachineMergeMembers(ctx, "audit-target")
	if err != nil || len(members) != 1 {
		t.Fatal("partial membership survived audit failure", err)
	}
	retired, err := st.RetiredMachines(ctx)
	if err != nil || len(retired) != 0 {
		t.Fatal("source retired despite rollback", err)
	}
}
