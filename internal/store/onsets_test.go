package store

import (
	"context"
	"encoding/json"
	"io/fs"
	"path"
	"testing"
	"testing/fstest"
	"time"

	"github.com/tasantiago/patchd/internal/jobs"
	"github.com/tasantiago/patchd/internal/protocol"
)

type onsetStore interface {
	SaveExperience(ctx context.Context, m MachineExperience) error
	CrashOnsets(ctx context.Context, since time.Time) ([]CrashOnset, error)
	InstalledUpdates(ctx context.Context, since time.Time) ([]InstalledUpdate, error)
	CreateJob(ctx context.Context, j NewJob) error
	FinishJob(ctx context.Context, id int64, state, detail string, at time.Time) (bool, error)
	SaveScan(ctx context.Context, id string, rep protocol.PatchScanReport) error
	RetireMachine(ctx context.Context, id, reason, by string) (bool, error)
}

func testarInicioDasQuedas(t *testing.T, st onsetStore, registra func(string)) {
	ctx, agora := t.Context(), time.Now().UTC().Truncate(time.Second)
	dias := func(n int) time.Time { return agora.AddDate(0, 0, n) }
	registra("q-1")
	registra("q-2")
	salva := func(id string, at time.Time, crashes ...protocol.DiagCrash) {
		t.Helper()
		if err := st.SaveExperience(ctx, MachineExperience{MachineID: id, SeenAt: at, Data: protocol.Experience{CollectedAt: at, Crashes: crashes}}); err != nil {
			t.Fatal(err)
		}
	}
	queda := func(kind, name string, at time.Time) protocol.DiagCrash {
		return protocol.DiagCrash{Kind: kind, Name: name, Version: "1", Count: 1, Last: at}
	}
	comecou := func(id, kind, name string) (time.Time, bool) {
		t.Helper()
		l, err := st.CrashOnsets(ctx, dias(-90))
		if err != nil {
			t.Fatal(err)
		}
		for _, o := range l {
			if o.MachineID == id && o.Kind == kind && o.Name == name {
				return o.First, true
			}
		}
		return time.Time{}, false
	}

	// A primeira leitura traz os últimos dias: o que já está nela não começou agora.
	salva("q-1", dias(-50), queda(protocol.DiagCrashApp, "Velho.exe", dias(-51)), queda(protocol.DiagCrashPower, "", dias(-51)))
	if at, ok := comecou("q-1", protocol.DiagCrashApp, "velho.exe"); !ok || !at.IsZero() {
		t.Errorf("já caía antes: %v %v", at, ok)
	}
	if _, ok := comecou("q-1", protocol.DiagCrashPower, ""); ok {
		t.Error("falta de energia não vem de atualização")
	}
	// Fechar e travar são o mesmo começo, e vale a primeira vez.
	salva("q-1", dias(-10), queda(protocol.DiagCrashHang, "Novo.exe", dias(-11)))
	salva("q-1", dias(-9), queda(protocol.DiagCrashApp, "NOVO.exe", dias(-9)), queda(protocol.DiagCrashSystem, "0x0000003b", dias(-9)))
	if at, _ := comecou("q-1", protocol.DiagCrashApp, "novo.exe"); !at.Equal(dias(-11)) {
		t.Errorf("a primeira vez: %v", at)
	}
	if at, _ := comecou("q-1", protocol.DiagCrashSystem, ""); !at.Equal(dias(-9)) {
		t.Errorf("tela azul: %v", at)
	}
	// Mais de um mês sem cair: é outro começo. O relógio adiantado não leva o começo para o futuro.
	salva("q-1", dias(0), queda(protocol.DiagCrashApp, "Velho.exe", agora.Add(5*time.Hour)))
	if at, _ := comecou("q-1", protocol.DiagCrashApp, "velho.exe"); !at.Equal(agora) {
		t.Errorf("voltou a cair: %v", at)
	}
	salva("q-2", dias(0))
	if l, err := st.CrashOnsets(ctx, dias(-1)); err != nil || len(l) != 1 || l[0].Label != "Velho.exe" || l[0].Version != "1" || !l[0].Last.Equal(agora) {
		t.Errorf("só as de ontem para cá: %+v %v", l, err)
	}

	// O que foi instalado: o job que deu certo e o histórico do sistema.
	params := json.RawMessage(`{"packages":[{"name":"curl","min_version":"8.5"}]}`)
	for id, state := range map[int64]string{9001: jobs.StateDone, 9002: jobs.StateFailed} {
		payload, _ := json.Marshal(jobs.Job{ID: id, MachineID: "q-1", Type: jobs.TypeUpdate, Params: params})
		if err := st.CreateJob(ctx, NewJob{ID: id, MachineID: "q-1", Type: jobs.TypeUpdate, Signed: protocol.SignedJob{Payload: string(payload)}, CreatedBy: "ana", NotAfter: dias(1)}); err != nil {
			t.Fatal(err)
		}
		if ok, err := st.FinishJob(ctx, id, state, "", agora); err != nil || !ok {
			t.Fatal(ok, err)
		}
	}
	entrada := func(op, res, title string, at time.Time) protocol.UpdateHistoryEntry {
		return protocol.UpdateHistoryEntry{Date: at, Operation: op, Result: res, Title: title, KBs: []string{"5031234"}}
	}
	if err := st.SaveScan(ctx, "q-2", protocol.PatchScanReport{SchemaVersion: 2, ScannedAt: agora, History: []protocol.UpdateHistoryEntry{
		entrada("install", "succeeded", "boa", dias(-2)), entrada("install", "failed", "falhou", dias(-2)), entrada("uninstall", "succeeded", "tirou", dias(-2)), entrada("install", "succeeded", "antiga", dias(-40))}}); err != nil {
		t.Fatal(err)
	}
	l, err := st.InstalledUpdates(ctx, dias(-28))
	if err != nil || len(l) != 2 {
		t.Fatalf("%+v %v", l, err)
	}
	for _, u := range l {
		if job := u.MachineID == "q-1" && u.Type == jobs.TypeUpdate && u.Payload != "" && u.Entry == nil; !job && (u.MachineID != "q-2" || u.Entry == nil || u.Entry.Title != "boa" || !u.At.Equal(dias(-2))) {
			t.Errorf("%+v", u)
		}
	}
	for _, id := range []string{"q-1", "q-2"} {
		if _, err := st.RetireMachine(ctx, id, "saiu", "ana"); err != nil {
			t.Fatal(err)
		}
	}
	if l, _ := st.InstalledUpdates(ctx, dias(-28)); len(l) != 0 {
		t.Errorf("os aposentados: %+v", l)
	}
	if l, _ := st.CrashOnsets(ctx, dias(-90)); len(l) != 0 {
		t.Errorf("os aposentados: %+v", l)
	}
}

func TestInicioDasQuedasMemoria(t *testing.T) {
	st := NewMemory()
	testarInicioDasQuedas(t, st, registraMaquinas(t, st))
}

func TestInicioDasQuedasPostgres(t *testing.T) {
	pool := bancoDeTeste(t)
	if err := Migrate(t.Context(), pool, silencioso()); err != nil {
		t.Fatal(err)
	}
	st := NewPostgres(pool)
	testarInicioDasQuedas(t, st, registraMaquinas(t, st))
}

// O que já caía antes desta versão entra sem data: no dia da atualização do servidor, nada "começou".
func TestMigracao0146GuardaOQueJaCaia(t *testing.T) {
	pool := bancoDeTeste(t)
	ctx := t.Context()
	antes := fstest.MapFS{}
	entries, err := fs.ReadDir(migrationFiles, "migrations")
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if e.Name() < "0146" {
			b, _ := fs.ReadFile(migrationFiles, path.Join("migrations", e.Name()))
			antes["m/"+e.Name()] = &fstest.MapFile{Data: b}
		}
	}
	if err := migrate(ctx, pool, silencioso(), antes, "m"); err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{
		`INSERT INTO machines (id) VALUES ('m-1'), ('m-2'), ('m-3')`,
		`INSERT INTO machine_experience (machine_id, data, seen_at) VALUES
			('m-1', '{"crashes": [{"kind":"programa","name":"X.exe","version":"1","count":2,"last":"2026-12-20T10:00:00Z"},
				{"kind":"travou","name":"x.EXE","version":"2","count":1,"last":"2026-12-21T10:00:00Z"},
				{"kind":"sistema","name":"0x3b","count":1,"last":"2026-12-19T10:00:00Z"}, {"kind":"energia","count":4,"last":"2026-12-19T10:00:00Z"},
				{"kind":"programa","count":1,"last":"2026-12-19T10:00:00Z"}]}', now()),
			('m-2', '{"crashes": null}', now()), ('m-3', '{}', now())`,
	} {
		if _, err := pool.Exec(ctx, q); err != nil {
			t.Fatal(err)
		}
	}
	if err := Migrate(ctx, pool, silencioso()); err != nil {
		t.Fatal(err)
	}
	l, err := NewPostgres(pool).CrashOnsets(ctx, time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC))
	if err != nil || len(l) != 2 || l[0].Kind != protocol.DiagCrashApp || l[0].Name != "x.exe" || l[0].Version != "2" || !l[0].First.IsZero() || l[1].Kind != protocol.DiagCrashSystem || l[1].Label != "0x3b" {
		t.Fatalf("%+v %v", l, err)
	}
}
