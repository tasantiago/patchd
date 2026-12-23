package store

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"
)

type contratoDisco interface {
	AddDiskKey(ctx context.Context, k DiskKey) (bool, error)
	DiskKeys(ctx context.Context, machineID string) ([]DiskKey, error)
	ActiveDiskKeys(ctx context.Context) ([]DiskKey, error)
	MarkDiskKeyChecked(ctx context.Context, machineID string, id int64, opens bool, at time.Time) error
	MarkDiskKeyRevealed(ctx context.Context, id int64, by string, at time.Time) error
	MergeMachines(ctx context.Context, source, target, reason string, e AuditEvent) error
	RetireMachine(ctx context.Context, id, reason, by string) (bool, error)
	DeleteRetiredMachine(ctx context.Context, id string) error
}

func testarChavesDoDisco(t *testing.T, st contratoDisco, registra func(id string)) {
	ctx := context.Background()
	agora := time.Now().UTC().Truncate(time.Microsecond)
	for _, id := range []string{"mac-a", "mac-b", "mac-c", "mac-d"} {
		registra(id)
	}
	n := 0
	guarda := func(id, env string, quer bool) {
		t.Helper()
		n++
		k := DiskKey{MachineID: id, State: "lixo", Escrow: []byte(env), EscrowKeyID: "k1", JobID: int64(n), MadeAt: agora.Add(-time.Hour), CreatedAt: agora.Add(time.Duration(n) * time.Second)}
		if ok, err := st.AddDiskKey(ctx, k); err != nil || ok != quer {
			t.Fatalf("guardar %s em %s: %v %v", env, id, ok, err)
		}
	}
	le := func(id string) (l []DiskKey, s string) {
		t.Helper()
		l, err := st.DiskKeys(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		for _, k := range l {
			s += fmt.Sprintf("%s:%s ", k.Escrow, k.State)
		}
		return l, s
	}
	if _, err := st.AddDiskKey(ctx, DiskKey{MachineID: "nao-existe", Escrow: []byte("x"), MadeAt: agora, CreatedAt: agora}); !errors.Is(err, ErrMachineNotFound) {
		t.Errorf("Mac desconhecido: %v", err)
	}
	guarda("mac-a", "um", true)
	guarda("mac-a", "um", false) // o Mac não soube que chegou, e mandou de novo
	guarda("mac-b", "um", true)
	guarda("mac-a", "dois", true)
	guarda("mac-a", "um", false) // e uma velha, repetida, não toma o lugar da nova
	l, s := le("mac-a")
	if s != "dois:ativa um:substituida " || !l[0].CreatedAt.Equal(l[0].UpdatedAt) || !l[1].UpdatedAt.Equal(l[0].CreatedAt) || !l[0].MadeAt.Equal(agora.Add(-time.Hour)) || l[0].EscrowKeyID != "k1" || l[0].JobID != 4 || l[0].CheckedAt != nil {
		t.Errorf("%s: %+v", s, l)
	}
	dois, um := l[0].ID, l[1].ID
	marca := func(id string, k int64, abre bool, at time.Time) {
		t.Helper()
		if err := st.MarkDiskKeyChecked(ctx, id, k, abre, at); err != nil {
			t.Fatal(err)
		}
	}
	marca("mac-b", dois, false, agora) // de outro Mac: nada
	marca("mac-a", dois, true, agora)
	for range 2 {
		if err := st.MarkDiskKeyRevealed(ctx, dois, "bia", agora); err != nil {
			t.Fatal(err)
		}
	}
	valem, err := st.ActiveDiskKeys(ctx)
	if err != nil || len(valem) != 2 || valem[0].MachineID != "mac-b" || valem[1].ID != dois || len(valem[1].Escrow) != 0 || valem[1].Reveals != 2 || valem[1].LastRevealedBy != "bia" ||
		valem[1].LastRevealedAt == nil || valem[1].CheckedAt == nil || !valem[1].CheckedAt.Equal(agora) {
		t.Errorf("as que valem: %+v %v", valem, err)
	}
	marca("mac-a", dois, false, agora.Add(time.Hour))
	marca("mac-a", dois, false, agora.Add(2*time.Hour)) // a hora é a da primeira vez
	marca("mac-a", um, true, agora)
	if l, s = le("mac-a"); s != "dois:invalida um:substituida " || !l[0].UpdatedAt.Equal(agora.Add(time.Hour)) || l[1].CheckedAt == nil {
		t.Errorf("%s %+v", s, l)
	}
	guarda("mac-a", "tres", true)
	if _, s = le("mac-a"); s != "tres:ativa dois:invalida um:substituida " {
		t.Error(s)
	}

	// Na mescla, vale a que chegou por último, de qualquer dos dois registros.
	guarda("mac-c", "quatro", true)
	if err := st.MergeMachines(ctx, "mac-a", "mac-c", "o mesmo Mac", AuditEvent{Username: "ana", At: agora}); err != nil {
		t.Fatal(err)
	}
	if _, s = le("mac-c"); s != "quatro:ativa tres:substituida dois:invalida um:substituida " {
		t.Errorf("mescla: %s", s)
	}
	guarda("mac-d", "cinco", true)
	guarda("mac-b", "seis", true)
	if err := st.MergeMachines(ctx, "mac-b", "mac-d", "o mesmo Mac", AuditEvent{Username: "ana", At: agora}); err != nil {
		t.Fatal(err)
	}
	if _, s = le("mac-d"); s != "seis:ativa cinco:substituida um:substituida " {
		t.Errorf("mescla com a mais nova na origem: %s", s)
	}

	// O registro com a chave que abre o disco fica.
	registra("mac-e")
	guarda("mac-e", "sete", true)
	if _, err := st.RetireMachine(ctx, "mac-e", "no armário", "ana"); err != nil {
		t.Fatal(err)
	}
	if err := st.DeleteRetiredMachine(ctx, "mac-e"); !errors.Is(err, ErrKeepsDiskKey) {
		t.Errorf("excluiu o Mac com a chave dele: %v", err)
	}
	l, _ = le("mac-e")
	marca("mac-e", l[0].ID, false, agora)
	if err := st.DeleteRetiredMachine(ctx, "mac-e"); err != nil {
		t.Errorf("a chave não abre mais nada, e o registro não sai: %v", err)
	}
}

func TestChavesDoDiscoMemoria(t *testing.T) {
	st := NewMemory()
	testarChavesDoDisco(t, st, registraMaquinas(t, st))
}

func TestChavesDoDiscoPostgres(t *testing.T) {
	pool := bancoDeTeste(t)
	if err := Migrate(t.Context(), pool, silencioso()); err != nil {
		t.Fatal(err)
	}
	st := NewPostgres(pool)
	testarChavesDoDisco(t, st, registraMaquinas(t, st))
}
