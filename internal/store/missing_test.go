package store

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/identity"
	"github.com/tasantiago/patchd/internal/protocol"
)

type contratoDesaparecidos interface {
	OpenMissingCase(ctx context.Context, c MissingCase) (int64, bool, error)
	CloseMissingCase(ctx context.Context, id int64, by, note string, at time.Time) (bool, error)
	MissingCases(ctx context.Context, f MissingFilter) ([]MissingCase, error)
	AddMissingSighting(ctx context.Context, machineID string, s MissingSighting) error
	MissingSightings(ctx context.Context, f SightingFilter) ([]MissingSighting, error)
	RetireMachine(ctx context.Context, id, reason, by string) (bool, error)
	RestoreMachine(ctx context.Context, id string) (bool, error)
	MergeMachines(ctx context.Context, source, target, reason string, e AuditEvent) error
}

// Um caso aberto por máquina; o mesmo lugar conta mais um contato; com o caso aberto a máquina não
// se aposenta; na mescla o caso segue com o equipamento.
func testarDesaparecidos(t *testing.T, st contratoDesaparecidos, registra func(id string)) {
	ctx := context.Background()
	agora := time.Now().UTC().Truncate(time.Microsecond)
	for _, id := range []string{"note-a", "note-b", "note-c"} {
		registra(id)
	}
	abre := func(id, tipo string) (int64, bool) {
		t.Helper()
		n, ok, err := st.OpenMissingCase(ctx, MissingCase{MachineID: id, Kind: tipo, Note: "BO\x00 12/2026", OpenedAt: agora, OpenedBy: "ana"})
		if err != nil {
			t.Fatal(err)
		}
		return n, ok
	}
	lugar := func(id string, s MissingSighting) {
		t.Helper()
		if err := st.AddMissingSighting(ctx, id, s); err != nil {
			t.Fatal(err)
		}
	}
	casos := func(f MissingFilter) []MissingCase {
		t.Helper()
		l, err := st.MissingCases(ctx, f)
		if err != nil {
			t.Fatal(err)
		}
		return l
	}
	lugares := func(f SightingFilter) []MissingSighting {
		t.Helper()
		l, err := st.MissingSightings(ctx, f)
		if err != nil {
			t.Fatal(err)
		}
		return l
	}
	lugar("note-a", MissingSighting{Last: agora, Addr: "192.0.2.10"}) // sem caso: nada
	a, ok := abre("note-a", MissingStolen)
	if !ok {
		t.Fatal("abrir")
	}
	if _, ok := abre("note-a", MissingLost); ok {
		t.Error("dois casos abertos")
	}
	if _, ok := abre("nao-existe", MissingLost); ok {
		t.Error("máquina inexistente")
	}
	if l := casos(MissingFilter{MachineID: "note-a"}); len(l) != 1 || l[0].Sightings != 0 || !l[0].LastSeen.IsZero() || l[0].Note != "BO\uFFFD 12/2026" || !l[0].OpenedAt.Equal(agora) || l[0].ClosedAt != nil {
		t.Fatalf("aberto: %+v", l)
	}
	for i := range 3 {
		lugar("note-a", MissingSighting{Last: agora.Add(time.Duration(i) * time.Hour), Relay: true, Net: "192.0.2.77/24", People: "fulano"})
	}
	lugar("note-a", MissingSighting{Last: agora.Add(4 * time.Hour), Addr: "198.51.100.9", People: "fulano"})
	l := lugares(SightingFilter{CaseID: a})
	if len(l) != 2 || l[0].Addr != "198.51.100.9" || l[1].Contacts != 3 || !l[1].Relay || !l[1].First.Equal(agora) || !l[1].Last.Equal(agora.Add(2*time.Hour)) || l[1].MachineID != "note-a" || l[1].Kind != MissingStolen {
		t.Fatalf("lugares: %+v", l)
	}
	if l := lugares(SightingFilter{Open: true, Since: agora.Add(3 * time.Hour)}); len(l) != 1 || l[0].Addr != "198.51.100.9" {
		t.Errorf("novos: %+v", l)
	}
	if l := casos(MissingFilter{Open: true}); len(l) != 1 || l[0].Sightings != 2 || !l[0].LastSeen.Equal(agora.Add(4*time.Hour)) {
		t.Errorf("contagem: %+v", l)
	}
	// Teto: uma máquina que troca de endereço sem parar não enche o banco, e o lugar que já existe segue contando.
	for i := range maxSightings + 20 {
		lugar("note-a", MissingSighting{Last: agora.Add(5 * time.Hour), Net: fmt.Sprintf("rede %d", i)})
	}
	lugar("note-a", MissingSighting{Last: agora.Add(6 * time.Hour), Addr: "198.51.100.9", People: "fulano"})
	if l := lugares(SightingFilter{CaseID: a, Limit: 1000}); len(l) != maxSightings || l[0].Addr != "198.51.100.9" || l[0].Contacts != 2 {
		t.Errorf("teto: %d %+v", len(l), l[0])
	}

	if ok, err := st.RetireMachine(ctx, "note-a", "sumiu", "ana"); ok || !errors.Is(err, ErrMissing) {
		t.Errorf("aposentar com o caso aberto: %t %v", ok, err)
	}
	if ok, err := st.CloseMissingCase(ctx, a, "bia", "devolvido", agora.Add(24*time.Hour)); !ok || err != nil {
		t.Fatal("encerrar", err)
	}
	if ok, _ := st.CloseMissingCase(ctx, a, "caio", "de novo", agora); ok {
		t.Error("encerrar duas vezes")
	}
	lugar("note-a", MissingSighting{Last: agora.Add(25 * time.Hour), Addr: "192.0.2.10"})
	if l := casos(MissingFilter{ID: a}); len(l) != 1 || l[0].ClosedBy != "bia" || l[0].CloseNote != "devolvido" || l[0].Sightings != maxSightings {
		t.Errorf("encerrado: %+v", l)
	}
	if len(casos(MissingFilter{Open: true})) != 0 || len(lugares(SightingFilter{Open: true})) != 0 {
		t.Error("encerrado não é aberto")
	}
	if ok, err := st.RetireMachine(ctx, "note-a", "baixa do patrimônio", "ana"); !ok || err != nil {
		t.Errorf("aposentar depois: %t %v", ok, err)
	}
	if ok, err := st.RetireMachine(ctx, "note-a", "de novo", "ana"); ok || err != nil {
		t.Errorf("já aposentada: %t %v", ok, err)
	}
	if _, ok := abre("note-a", MissingLost); ok {
		t.Error("aposentada não fala: não adianta abrir")
	}
	_, _ = st.RestoreMachine(ctx, "note-a")

	// A mescla: o caso segue; com os dois abertos, fica o do destino.
	ev := AuditEvent{Username: "ana", Source: "local", At: agora}
	b, _ := abre("note-b", MissingLost)
	c, _ := abre("note-c", MissingStolen)
	if err := st.MergeMachines(ctx, "note-b", "note-c", "mesmo equipamento, reinstalado", ev); err != nil {
		t.Fatal(err)
	}
	if l := casos(MissingFilter{MachineID: "note-c"}); len(l) != 2 || l[0].ID != c || l[0].ClosedAt != nil || l[1].ID != b || l[1].CloseNote != mergedMissing {
		t.Errorf("mescla com dois: %+v", l)
	}
	if err := st.MergeMachines(ctx, "note-c", "note-a", "mesmo equipamento, reinstalado", ev); err != nil {
		t.Fatal(err)
	}
	if l := casos(MissingFilter{MachineID: "note-a", Open: true}); len(l) != 1 || l[0].ID != c {
		t.Errorf("mescla: %+v", l)
	}
}

func registraMaquinas(t *testing.T, st contratoAposentadoria) func(string) {
	return func(id string) {
		t.Helper()
		ctx := context.Background()
		tok, hash := identity.NewSecret(identity.EnrollmentPrefix)
		if _, err := st.CreateEnrollmentToken(ctx, hash, "teste", time.Now().Add(time.Hour), 1); err != nil {
			t.Fatal(err)
		}
		_, cred := identity.NewSecret(identity.CredentialPrefix)
		if _, err := st.Enroll(ctx, identity.Hash(tok), identity.NewMachine{ID: id, CredentialHash: cred, Keys: identity.Keys{InstallID: "guid-" + id},
			Evidence: protocol.IdentityEvidence{OSFamily: "windows"}}); err != nil {
			t.Fatal(err)
		}
	}
}

func TestDesaparecidosMemoria(t *testing.T) {
	st := NewMemory()
	testarDesaparecidos(t, st, registraMaquinas(t, st))
}

func TestDesaparecidosPostgres(t *testing.T) {
	ctx := context.Background()
	pool := bancoDeTeste(t)
	if err := Migrate(ctx, pool, silencioso()); err != nil {
		t.Fatal(err)
	}
	st := NewPostgres(pool)
	testarDesaparecidos(t, st, registraMaquinas(t, st))
	// A retenção leva os encerrados no prazo dos jobs; o aberto fica.
	if _, err := st.Prune(ctx, Retention{History: 90 * 24 * time.Hour, Jobs: 100 * 24 * time.Hour}, time.Now().Add(200*24*time.Hour), false); err != nil {
		t.Fatal(err)
	}
	if l, err := st.MissingCases(ctx, MissingFilter{}); err != nil || len(l) != 1 || l[0].ClosedAt != nil {
		t.Errorf("retenção: %+v %v", l, err)
	}
}
