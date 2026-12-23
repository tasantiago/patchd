package filevault

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/adminpw"
	"github.com/tasantiago/patchd/internal/hoststate"
	"github.com/tasantiago/patchd/internal/jobs"
	"github.com/tasantiago/patchd/internal/macupdate"
	"github.com/tasantiago/patchd/internal/platform"
	"github.com/tasantiago/patchd/internal/protocol"
)

// senhaDeEntrada: a do login automático do executor da CI, que o macOS guarda embaralhada. Só assim o teste cria uma conta com o
// token, como uma pessoa faria nos Ajustes.
func senhaDeEntrada(t *testing.T) string {
	t.Helper()
	b, err := os.ReadFile("/etc/kcpassword")
	if err != nil {
		t.Skip("sem login automático: ", err)
	}
	chave := []byte{0x7D, 0x89, 0x52, 0x23, 0xD2, 0xBC, 0xDD, 0xEA, 0xA3, 0xB9, 0x1F}
	for i := range b {
		b[i] ^= chave[i%len(chave)]
	}
	s, _, _ := strings.Cut(string(b), "\x00")
	return s
}

// Num Mac de verdade: o pedido à pessoa e o desfazer; ligar com a conta de suporte, conferir, trocar e guardar de novo. Deixa o
// disco como estava.
func TestFileVaultDeVerdade(t *testing.T) {
	if os.Geteuid() != 0 || os.Getenv("PATCHD_TEST_CORRECOES") != "1" {
		t.Skip("precisa de root e de um Mac descartável (PATCHD_TEST_CORRECOES=1)")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 8*time.Minute)
	defer cancel()
	m := novo(t) // só a guarda e a caixa; o resto é de verdade
	k := m.liga()
	k.Exec, k.Now, k.Users = run, time.Now, hoststate.LoggedUsers
	k.Owners = (&macupdate.Keeper{Run: platform.ExecRunner{Timeout: time.Minute}}).Owners
	if on, _, err := k.status(ctx); err != nil || on {
		t.Skipf("precisa de um Mac com o FileVault desligado: %v %v", on, err)
	}
	donos, ok := k.Owners(ctx)
	users, err := k.Users(ctx)
	i := slices.IndexFunc(users, func(u protocol.LoggedUser) bool { return u.Active && u.Session == protocol.SessionConsole })
	if err != nil || !ok || i < 0 || !slices.Contains(donos, users[i].Account) {
		t.Skipf("quem está na tela não tem o token: %v %v %v", donos, users, err)
	}
	ana := users[i].Account

	// A pessoa ainda não ligou, e a TI desiste.
	d, err := k.Do(ctx, 1, jobs.FileVaultParams{Action: jobs.FileVaultOn, Escrow: m.escrow()})
	_, adiado, _ := k.status(ctx)
	t.Logf("pedir: %q %v; adiado %v; %+v", d, err, adiado, k.Report())
	if err != nil || !adiado || m.recados != 1 {
		t.Fatal("o macOS não ficou de perguntar")
	}
	d, err = k.Do(ctx, 2, jobs.FileVaultParams{Action: jobs.FileVaultCancel})
	if _, adiado, _ = k.status(ctx); err != nil || adiado || k.Report() != nil {
		t.Fatalf("desfazer: %q %v; adiado %v", d, err, adiado)
	}

	// A conta de suporte, com o token.
	const conta = "patchd-fv"
	senha := adminpw.Generate()
	cria := exec.CommandContext(ctx, "/usr/sbin/sysadminctl", "-addUser", conta, "-password", senha, "-admin", "-adminUser", ana, "-adminPassword", senhaDeEntrada(t))
	if err := cria.Run(); err != nil {
		t.Fatal("criar a conta: ", err)
	}
	t.Cleanup(func() { _ = exec.Command("/usr/sbin/sysadminctl", "-deleteUser", conta).Run() })
	if donos, _ = k.Owners(ctx); !slices.Contains(donos, conta) {
		t.Fatalf("a conta nova não abre o disco: %v", donos)
	}
	comConta := func(acao, senha string) jobs.FileVaultParams {
		p := m.comConta(acao, senha)
		p.Account = conta
		return p
	}
	if d, err := k.Do(ctx, 3, comConta(jobs.FileVaultOn, adminpw.Generate())); err == nil || errors.Is(err, jobs.ErrRefused) {
		t.Errorf("com a senha errada: %q %v", d, err)
	} else {
		t.Logf("com a senha errada: %v", err)
	}
	var velha string
	t.Cleanup(func() {
		out, err := run(context.Background(), plist(entry("Password", m.guardada())), "", fdesetupPath, "disable", "-inputplist")
		t.Logf("desligar: %s %v", strings.TrimSpace(out), err)
	})
	for i, passo := range []struct {
		nome, diz string
		p         func() jobs.FileVaultParams
	}{
		{"ligar", "FileVault ligado; a guarda recebeu a chave", func() jobs.FileVaultParams { return comConta(jobs.FileVaultOn, senha) }},
		{"conferir", "a chave guardada abre este disco", func() jobs.FileVaultParams { return m.comChave(jobs.FileVaultCheck, m.guardada()) }},
		{"trocar", "chave trocada; a guarda recebeu a chave", func() jobs.FileVaultParams { velha = m.guardada(); return m.comChave(jobs.FileVaultRotate, velha) }},
		{"guardar de novo", "chave nova feita; a guarda recebeu a chave", func() jobs.FileVaultParams { return comConta(jobs.FileVaultKeep, senha) }},
		{"conferir a última", "a chave guardada abre este disco", func() jobs.FileVaultParams { return m.comChave(jobs.FileVaultCheck, m.guardada()) }},
	} {
		start := time.Now()
		d, err := k.Do(ctx, int64(10+i), passo.p())
		t.Logf("%s: %q %v, em %s", passo.nome, d, err, time.Since(start).Round(time.Millisecond))
		if err != nil || d != passo.diz || k.Report() != nil {
			t.Fatalf("%s: %+v", passo.nome, k.Report())
		}
	}
	if len(m.chegou) != 3 || velha == m.guardada() {
		t.Errorf("chegaram %d chaves", len(m.chegou))
	}
	if _, err := k.Do(ctx, 20, m.comChave(jobs.FileVaultCheck, velha)); !errors.Is(err, jobs.ErrStaleDiskKey) {
		t.Errorf("a chave de antes ainda vale: %v", err)
	}
	if _, err := k.Do(ctx, 21, jobs.FileVaultParams{Action: jobs.FileVaultCancel}); !errors.Is(err, jobs.ErrRefused) {
		t.Errorf("desfazer com o FileVault ligado: %v", err)
	}
	if on, _, err := k.status(ctx); err != nil || !on {
		t.Errorf("terminou desligado: %v", err)
	}
	m.limpo(k)
}
