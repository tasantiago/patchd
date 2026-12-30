package store

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"
)

type contratoAdminLocal interface {
	CreateLocalAdmin(ctx context.Context, l LocalAdminPassword) (int64, bool, error)
	AttachLocalAdminJob(ctx context.Context, id, jobID int64) (bool, error)
	SettleLocalAdmin(ctx context.Context, id, jobID int64, state, result string, at time.Time) (bool, error)
	LocalAdminPasswords(ctx context.Context, machineID string) ([]LocalAdminPassword, error)
	LocalAdminLatest(ctx context.Context) ([]LocalAdminPassword, error)
	MarkLocalAdminRevealed(ctx context.Context, id int64, by string, at, rotate time.Time) error
	AttachLocalAdminOn(ctx context.Context, id, jobID int64) error
	LocalAdminRevealedDue(ctx context.Context, now, seen time.Time) ([]string, error)
	MergeMachines(ctx context.Context, source, target, reason string, e AuditEvent) error
	RetireMachine(ctx context.Context, id, reason, by string) (bool, error)
	DeleteRetiredMachine(ctx context.Context, id string) error
}

func testarAdminLocal(t *testing.T, st contratoAdminLocal, registra func(id string)) {
	ctx := context.Background()
	agora := time.Now().UTC().Truncate(time.Microsecond)
	registra("note-a")
	registra("note-b")
	cria := func(id string, quer bool) int64 {
		t.Helper()
		n, ok, err := st.CreateLocalAdmin(ctx, LocalAdminPassword{MachineID: id, Account: "conta-" + id, Escrow: []byte("env-" + id), EscrowKeyID: "k1", CreatedAt: agora, CreatedBy: "ana"})
		if err != nil || ok != quer {
			t.Fatalf("criar em %s: %v %v, quero %v", id, ok, err, quer)
		}
		return n
	}
	fecha := func(id, job int64, estado string, quer bool) {
		t.Helper()
		if ok, err := st.SettleLocalAdmin(ctx, id, job, estado, "r", agora); err != nil || ok != quer {
			t.Fatalf("fechar %d como %s: %v %v, quero %v", id, estado, ok, err, quer)
		}
	}
	troca := func(id string, job int64, estado string) int64 {
		t.Helper()
		n := cria(id, true)
		if ok, err := st.AttachLocalAdminJob(ctx, n, job); err != nil || !ok {
			t.Fatal(ok, err)
		}
		fecha(n, job, estado, true)
		return n
	}
	estados := func(id string) string {
		t.Helper()
		l, err := st.LocalAdminPasswords(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		s := ""
		for _, x := range l {
			s += x.State + " "
			if x.Account != "conta-note-a" && x.Account != "conta-note-b" {
				t.Errorf("a senha perdeu a conta: %+v", x)
			}
		}
		return s
	}
	cria("nao-existe", false)
	a := cria("note-a", true)
	cria("note-a", false) // uma por vez
	if ok, _ := st.AttachLocalAdminJob(ctx, a, 10); !ok {
		t.Fatal("ligar ao job")
	}
	if ok, _ := st.AttachLocalAdminJob(ctx, a, 11); ok {
		t.Error("dois jobs na mesma senha")
	}
	fecha(a, 11, BIOSActive, false) // o resultado de outro job
	fecha(a, 10, BIOSActive, true)
	fecha(a, 10, BIOSFailed, false) // duas vezes
	if _, err := st.SettleLocalAdmin(ctx, a, 10, BIOSPending, "", agora); err == nil {
		t.Error("fechou como pendente")
	}
	troca("note-a", 12, BIOSFailed)
	troca("note-a", 13, BIOSUncertain)
	if s := estados("note-a"); s != "incerta falhou ativa " {
		t.Errorf("a que valia tem de continuar: %s", s)
	}
	b := troca("note-a", 14, BIOSActive)
	if s := estados("note-a"); s != "ativa substituida falhou substituida " {
		t.Errorf("a nova vale: %s", s)
	}
	if err := st.MarkLocalAdminRevealed(ctx, b, "bia", agora, agora.Add(5*time.Minute)); err != nil {
		t.Fatal(err)
	}
	if err := st.AttachLocalAdminOn(ctx, b, 77); err != nil {
		t.Fatal(err)
	}
	if l, err := st.LocalAdminPasswords(ctx, "note-a"); err != nil || l[0].OnJobID != 77 || l[1].OnJobID != 0 {
		t.Errorf("o job que ligou a conta: %+v %v", l, err)
	}
	naHora := func(quando, visto time.Time, quer ...string) {
		t.Helper()
		if ids, err := st.LocalAdminRevealedDue(ctx, quando, visto); err != nil || !slices.Equal(ids, quer) {
			t.Errorf("na hora de trocar: %v %v, quero %v", ids, err, quer)
		}
	}
	ontem := agora.AddDate(0, 0, -1)
	naHora(agora.Add(5*time.Minute-time.Second), ontem)
	naHora(agora.Add(5*time.Minute), ontem, "note-a")
	naHora(agora.Add(5*time.Minute), agora.Add(time.Hour)) // o computador não fala com o servidor desde então
	cria("note-b", true)
	l, err := st.LocalAdminLatest(ctx)
	if err != nil || len(l) != 2 || l[0].ID != b || l[0].Account != "conta-note-a" || l[0].Reveals != 1 || l[0].RotateAt == nil || !l[0].RotateAt.Equal(agora.Add(5*time.Minute)) || l[0].LastRevealedBy != "bia" || len(l[0].Escrow) != 0 || l[1].State != BIOSPending {
		t.Errorf("as que valem: %+v %v", l, err)
	}
	// Vista de novo na página do computador: a hora marcada não se afasta.
	_ = st.MarkLocalAdminRevealed(ctx, b, "ana", agora.Add(time.Minute), agora.Add(8*time.Hour))
	naHora(agora.Add(5*time.Minute), ontem, "note-a")
	// Na mescla, uma ativa só; a pendente do outro registro fica como não confirmada, e continua guardada.
	if err := st.MergeMachines(ctx, "note-b", "note-a", "o mesmo equipamento", AuditEvent{Username: "ana", At: agora}); err != nil {
		t.Fatal(err)
	}
	if s := estados("note-a"); s != "incerta ativa substituida falhou substituida " {
		t.Errorf("mescla: %s", s)
	}
	registra("note-c")
	c := troca("note-c", 20, BIOSActive)
	_ = st.MarkLocalAdminRevealed(ctx, c, "ana", agora, agora)
	naHora(agora, ontem, "note-c")
	troca("note-c", 21, BIOSActive)
	naHora(agora, ontem) // a que foi vista já não vale
	if _, err := st.RetireMachine(ctx, "note-c", "troca de equipamento", "ana"); err != nil {
		t.Fatal(err)
	}
	if err := st.DeleteRetiredMachine(ctx, "note-c"); !errors.Is(err, ErrKeepsBIOS) {
		t.Errorf("excluiu a máquina com a senha que ainda abre ela: %v", err)
	}
}

func TestAdminLocalMemoria(t *testing.T) {
	st := NewMemory()
	testarAdminLocal(t, st, registraMaquinas(t, st))
}

func TestAdminLocalPostgres(t *testing.T) {
	pool := bancoDeTeste(t)
	if err := Migrate(t.Context(), pool, silencioso()); err != nil {
		t.Fatal(err)
	}
	st := NewPostgres(pool)
	testarAdminLocal(t, st, registraMaquinas(t, st))
}
