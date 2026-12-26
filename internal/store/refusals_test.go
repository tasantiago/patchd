package store

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"path"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/tasantiago/patchd/internal/identity"
)

type contratoRecusados interface {
	contratoEnrollment
	RenewEnrollmentToken(ctx context.Context, id int64, expiresAt time.Time, more int) (bool, error)
	NoteRefusedEnrollment(ctx context.Context, r identity.RefusedEnrollment) error
	RefusedEnrollments(ctx context.Context) ([]identity.RefusedEnrollment, error)
	ClearRefusedEnrollments(ctx context.Context) (int64, error)
}

// Quem não conseguiu se registrar ocupa uma linha, com a última recusa, e sai dela quando entra; o token renovado volta a registrar, com o mesmo valor.
func testarRecusados(t *testing.T, st contratoRecusados) {
	ctx := context.Background()
	agora := time.Now().UTC().Truncate(time.Microsecond)
	_, hash := identity.NewSecret(identity.EnrollmentPrefix)
	tok, err := st.CreateEnrollmentToken(ctx, hash, "GPO", agora.Add(-time.Hour), 2)
	if err != nil {
		t.Fatal(err)
	}
	anota := func(r identity.RefusedEnrollment) {
		t.Helper()
		if err := st.NoteRefusedEnrollment(ctx, r); err != nil {
			t.Fatal(err)
		}
	}
	lista := func() []identity.RefusedEnrollment {
		t.Helper()
		l, err := st.RefusedEnrollments(ctx)
		if err != nil {
			t.Fatal(err)
		}
		return l
	}
	anota(identity.RefusedEnrollment{Computer: "hw:1", TokenID: tok, Reason: identity.RefusedExpired, Hostname: " LAB\x00-01\r\n" + strings.Repeat("x", 300), OSFamily: "windows",
		AgentVersion: "v0.90.0", Address: "192.0.2.10", LastAt: agora.Add(-time.Hour)})
	anota(identity.RefusedEnrollment{Computer: "so:2", Reason: identity.RefusedUnknown, Hostname: "lab-02", OSFamily: "linux", ViaRelay: true, LastAt: agora.Add(-2 * time.Minute)})
	anota(identity.RefusedEnrollment{Reason: identity.RefusedUnknown, Hostname: "sem-identidade", LastAt: agora}) // sem chave: não há o que guardar
	anota(identity.RefusedEnrollment{Computer: "hw:1", TokenID: tok, Reason: identity.RefusedUsedUp, Hostname: "LAB-01", OSFamily: "windows", AgentVersion: "v0.90.0",
		Address: "192.0.2.11", LastAt: agora})
	l := lista()
	if len(l) != 2 || l[0].Computer != "hw:1" || l[1].Computer != "so:2" {
		t.Fatalf("a lista, do que tentou por último para trás: %+v", l)
	}
	if x := l[0]; x.Tries != 2 || x.Reason != identity.RefusedUsedUp || x.TokenID != tok || x.Hostname != "LAB-01" || x.Address != "192.0.2.11" ||
		!x.FirstAt.Equal(agora.Add(-time.Hour)) || !x.LastAt.Equal(agora) || x.ViaRelay {
		t.Errorf("o mesmo computador, com a última recusa: %+v", x)
	}
	if x := l[1]; x.Tries != 1 || x.TokenID != 0 || !x.ViaRelay || x.OSFamily != "linux" {
		t.Errorf("o token desconhecido: %+v", x)
	}

	// O nome que vem de fora fica numa linha e tem limite.
	anota(identity.RefusedEnrollment{Computer: "hw:3", TokenID: tok, Reason: identity.RefusedExpired, Hostname: "a\nb " + strings.Repeat("ç", 300), LastAt: agora.Add(-time.Second)})
	if h := lista()[1].Hostname; !strings.HasPrefix(h, "a b ç") || len(h) > 100 {
		t.Errorf("o nome: %d bytes, %q", len(h), h)
	}

	// Renovar: o mesmo valor volta a registrar, para mais um computador.
	novo := agora.Add(48 * time.Hour)
	if ok, err := st.RenewEnrollmentToken(ctx, tok, novo, 1); err != nil || !ok {
		t.Fatalf("renovar: %t %v", ok, err)
	}
	m, _ := novaMaquina()
	m.Keys = identity.Keys{HardwareKey: "1", InstallID: "i1"}
	m.Evidence.Hostname = "outro-nome"
	if _, err := st.Enroll(ctx, hash, m); err != nil {
		t.Fatalf("o token renovado: %v", err)
	}
	if l := lista(); len(l) != 2 || l[0].Computer != "hw:3" || l[1].Computer != "so:2" {
		t.Errorf("quem entrou sai da lista: %+v", l)
	}
	m2, _ := novaMaquina()
	m2.Keys = identity.Keys{HardwareKey: "9", InstallID: "2"} // recusado antes, só com a instalação; agora com o hardware também
	m2.Evidence.Hostname = "x"
	var recusa *identity.RefusedError
	if _, err := st.Enroll(ctx, hash, m2); !errors.As(err, &recusa) || recusa.Reason != identity.RefusedUsedUp || recusa.TokenID != tok {
		t.Fatalf("um computador a mais, e só: %v", err)
	}
	// Sem limite: quem usou conta, e o prazo também sai.
	if ok, err := st.RenewEnrollmentToken(ctx, tok, time.Time{}, 0); err != nil || !ok {
		t.Fatal(ok, err)
	}
	if _, err := st.Enroll(ctx, hash, m2); err != nil {
		t.Fatal(err)
	}
	if l := lista(); len(l) != 1 || l[0].Computer != "hw:3" {
		t.Errorf("a instalação também identifica: %+v", l)
	}
	toks, err := st.EnrollmentTokens(ctx)
	if err != nil || len(toks) != 1 || toks[0].Uses != 2 || toks[0].MaxUses != 0 || !toks[0].ExpiresAt.IsZero() || toks[0].Status(agora) != "válido" {
		t.Errorf("o token: %+v %v", toks, err)
	}
	// Pelo nome, sem diferença de maiúsculas: a placa-mãe trocada muda o resto.
	anota(identity.RefusedEnrollment{Computer: "hw:4", TokenID: tok, Reason: identity.RefusedExpired, Hostname: "Lab-04", LastAt: agora})
	m4, _ := novaMaquina()
	m4.Keys, m4.Evidence.Hostname = identity.Keys{HardwareKey: "44"}, "LAB-04"
	if _, err := st.Enroll(ctx, hash, m4); err != nil {
		t.Fatal(err)
	}
	if l := lista(); len(l) != 1 || l[0].Computer != "hw:3" {
		t.Errorf("o nome também: %+v", l)
	}

	// O revogado e o que não existe não voltam.
	if ok, err := st.RevokeEnrollmentToken(ctx, tok); err != nil || !ok {
		t.Fatal(ok, err)
	}
	for _, id := range []int64{tok, 999} {
		if ok, err := st.RenewEnrollmentToken(ctx, id, novo, 1); err != nil || ok {
			t.Errorf("renovar %d: %t %v", id, ok, err)
		}
	}
	if n, err := st.ClearRefusedEnrollments(ctx); err != nil || n != 1 || len(lista()) != 0 {
		t.Errorf("limpar: %d %v", n, err)
	}
}

// A lista dos que chegam com um token inventado tem teto próprio, e não empurra ninguém para fora.
func testarTetoDosRecusados(t *testing.T, st contratoRecusados) {
	ctx := context.Background()
	agora := time.Now().UTC().Truncate(time.Microsecond)
	_, hash := identity.NewSecret(identity.EnrollmentPrefix)
	tok, err := st.CreateEnrollmentToken(ctx, hash, "GPO", agora, 1)
	if err != nil {
		t.Fatal(err)
	}
	if err := st.NoteRefusedEnrollment(ctx, identity.RefusedEnrollment{Computer: "hw:real", TokenID: tok, Reason: identity.RefusedExpired, LastAt: agora.Add(-time.Hour)}); err != nil {
		t.Fatal(err)
	}
	for i := range maxRefusedUnknown + 5 {
		if err := st.NoteRefusedEnrollment(ctx, identity.RefusedEnrollment{Computer: fmt.Sprintf("hw:inventado-%d", i), Reason: identity.RefusedUnknown, LastAt: agora.Add(time.Duration(i) * time.Second)}); err != nil {
			t.Fatal(err)
		}
	}
	l, err := st.RefusedEnrollments(ctx)
	if err != nil || len(l) != maxRefusedUnknown+1 || l[0].Computer != fmt.Sprintf("hw:inventado-%d", maxRefusedUnknown+4) ||
		l[maxRefusedUnknown-1].Computer != "hw:inventado-5" || l[maxRefusedUnknown].Computer != "hw:real" {
		t.Fatalf("%d na lista, %v", len(l), err)
	}
}

func TestRecusadosMemoria(t *testing.T) {
	testarRecusados(t, NewMemory())
	testarTetoDosRecusados(t, NewMemory())
}

func TestRecusadosPostgres(t *testing.T) {
	ctx := context.Background()
	for _, f := range []func(*testing.T, contratoRecusados){testarRecusados, testarTetoDosRecusados} {
		pool := bancoDeTeste(t)
		if err := Migrate(ctx, pool, silencioso()); err != nil {
			t.Fatal(err)
		}
		f(t, NewPostgres(pool))
	}
}

// Quem parou de tentar há mais de um mês sai na limpeza do banco, com qualquer prazo configurado.
func TestRecusadosVelhosSaem(t *testing.T) {
	ctx := context.Background()
	pool := bancoDeTeste(t)
	if err := Migrate(ctx, pool, silencioso()); err != nil {
		t.Fatal(err)
	}
	st, agora := NewPostgres(pool), time.Now().UTC()
	for nome, dias := range map[string]int{"velho": 31, "novo": 29} {
		if err := st.NoteRefusedEnrollment(ctx, identity.RefusedEnrollment{Computer: nome, Hostname: nome, Reason: identity.RefusedUnknown, LastAt: agora.AddDate(0, 0, -dias)}); err != nil {
			t.Fatal(err)
		}
	}
	for _, dry := range []bool{true, false} {
		r, err := st.Prune(ctx, Retention{History: 90 * 24 * time.Hour}, agora, dry)
		if err != nil || r.Help != 1 {
			t.Fatalf("limpeza (simulação %t): %+v %v", dry, r, err)
		}
	}
	if l, err := st.RefusedEnrollments(ctx); err != nil || len(l) != 1 || l[0].Hostname != "novo" {
		t.Errorf("%+v %v", l, err)
	}
}

// migraAte aplica as migrações até a de número n, sem ela.
func migraAte(t *testing.T, n string) fstest.MapFS {
	t.Helper()
	antes := fstest.MapFS{}
	entries, err := fs.ReadDir(migrationFiles, "migrations")
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if e.Name() < n {
			b, _ := fs.ReadFile(migrationFiles, path.Join("migrations", e.Name()))
			antes["m/"+e.Name()] = &fstest.MapFile{Data: b}
		}
	}
	return antes
}

// testarAvisoNovoNoCanal: a migração de número n põe o aviso novo na lista de quem escolheu os avisos do canal pela tela, uma vez, e em mais nada.
func testarAvisoNovoNoCanal(t *testing.T, n, seguinte, aviso string) {
	ctx := context.Background()
	for valor, quer := range map[string]string{
		"pedidos,campanhas":        "pedidos,campanhas," + aviso,
		"pedidos, " + aviso:        "pedidos, " + aviso,
		aviso + ",sistemas":        aviso + ",sistemas",
		"pedidos," + aviso + "-de": "pedidos," + aviso + "-de," + aviso,
	} {
		pool := bancoDeTeste(t)
		if err := migrate(ctx, pool, silencioso(), migraAte(t, n), "m"); err != nil {
			t.Fatal(err)
		}
		if _, err := pool.Exec(ctx, `INSERT INTO settings (key, value) VALUES ('PATCHD_TELEGRAM_EVENTS', $1), ('PATCHD_NOTIFY_EVENTS', 'pedidos')`, valor); err != nil {
			t.Fatal(err)
		}
		if err := migrate(ctx, pool, silencioso(), migraAte(t, seguinte), "m"); err != nil {
			t.Fatal(err)
		}
		var canal, email string
		if err := pool.QueryRow(ctx, `SELECT (SELECT value FROM settings WHERE key = 'PATCHD_TELEGRAM_EVENTS'), (SELECT value FROM settings WHERE key = 'PATCHD_NOTIFY_EVENTS')`).Scan(&canal, &email); err != nil {
			t.Fatal(err)
		}
		if canal != quer || email != "pedidos" {
			t.Errorf("%q: canal %q, e-mail %q", valor, canal, email)
		}
	}
}

func TestMigracaoDoAvisoDosRegistrosRecusados(t *testing.T) {
	testarAvisoNovoNoCanal(t, "0142", "0143", "registros")
}
