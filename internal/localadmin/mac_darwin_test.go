package localadmin

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/adminpw"
	"github.com/tasantiago/patchd/internal/hoststate"
	"github.com/tasantiago/patchd/internal/jobs"
)

// contaComToken: a conta que já existia e abre o disco, como a que a TI cria ao preparar um Mac. Com a senha de hoje, o patchd a
// assume, e ela não perde o token.
func contaComToken(t *testing.T, m macSupport, deHoje string) {
	t.Helper()
	b, err := os.ReadFile("/etc/kcpassword") // o login automático do executor da CI: a senha de quem dá o token
	people, uerr := m.users(t.Context())
	if err != nil || uerr != nil || len(people) == 0 {
		t.Logf("sem quem dê o token: %v %v", err, uerr)
		return
	}
	for i, k := 0, []byte{0x7D, 0x89, 0x52, 0x23, 0xD2, 0xBC, 0xDD, 0xEA, 0xA3, 0xB9, 0x1F}; i < len(b); i++ {
		b[i] ^= k[i%len(k)]
	}
	senha, _, _ := strings.Cut(string(b), "\x00")
	const conta = "patchd-token"
	if err := exec.Command("/usr/sbin/sysadminctl", "-addUser", conta, "-password", deHoje, "-admin", "-adminUser", people[0].Account, "-adminPassword", senha).Run(); err != nil {
		t.Fatal("criar a conta com o token: ", err)
	}
	t.Cleanup(func() { _ = exec.Command("/usr/sbin/sysadminctl", "-deleteUser", conta).Run() })
	// O sysadminctl volta antes de o macOS terminar, e no executor da CI às vezes o token não vem. Isto ainda é o preparo: nada do patchd rodou.
	tem, err := m.hasToken(t.Context(), conta)
	for i := 0; i < 15 && err == nil && !tem; i++ {
		time.Sleep(2 * time.Second)
		tem, err = m.hasToken(t.Context(), conta)
	}
	if err != nil {
		t.Fatalf("ler o token: %v", err)
	}
	if !tem {
		t.Log("o macOS não deu o token à conta de teste: a troca numa conta com token NÃO foi testada nesta rodada")
		return
	}
	nova := adminpw.Generate()
	if d, err := m.set(t.Context(), conta, nova, nil); !errors.Is(err, jobs.ErrRefused) {
		t.Errorf("sem a senha de hoje: %q %v", d, err)
	}
	d, err := m.set(t.Context(), conta, nova, []string{deHoje})
	tem, terr := m.hasToken(t.Context(), conta)
	t.Logf("assumir a conta com o token: %q %v; continua com ele: %v %v", d, err, tem, terr)
	if err != nil || !tem || m.works(t.Context(), conta, nova) != nil {
		t.Error("a conta não foi assumida, ou perdeu o token")
	}
}

// Num Mac de verdade: cria a conta, troca a senha com a de antes, assume a que alguém mudou à mão, e recusa a de uma pessoa.
func TestContaDeSuporteDeVerdade(t *testing.T) {
	if os.Geteuid() != 0 || os.Getenv("PATCHD_TEST_CORRECOES") != "1" {
		t.Skip("precisa de root e de um Mac descartável (PATCHD_TEST_CORRECOES=1)")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 4*time.Minute)
	defer cancel()
	m := macSupport{exec: runInput, users: hoststate.LoggedUsers}
	const conta = "patchd-teste"
	t.Cleanup(func() { _ = exec.Command("/usr/sbin/sysadminctl", "-deleteUser", conta).Run() })
	um, dois, tres := adminpw.Generate(), adminpw.Generate(), adminpw.Generate()
	for _, passo := range []struct {
		nome, senha string
		antes       []string
	}{{"criar", um, nil}, {"trocar com a de antes", dois, []string{tres, um}}, {"assumir sem a de antes", tres, nil}, {"trocaram à mão", um, []string{dois}}} {
		d, err := m.set(ctx, conta, passo.senha, passo.antes)
		t.Logf("%s: %q %v", passo.nome, d, err)
		if err != nil {
			t.Fatalf("%s: %v", passo.nome, err)
		}
		if err := m.works(ctx, conta, passo.senha); err != nil {
			t.Errorf("%s: a senha nova não vale: %v", passo.nome, err)
		}
		for _, velha := range []string{um, dois, tres} {
			if velha != passo.senha && m.works(ctx, conta, velha) == nil {
				t.Errorf("%s: uma senha de antes continua valendo", passo.nome)
			}
		}
	}
	// A que uma pessoa escolheu, com tudo o que não cabe numa linha do dscl.
	const deGente = `Suporte é "2026" 'x' \ $y`
	if err := m.od(ctx, conta, um, deGente); err != nil {
		t.Fatalf("pôr a senha de uma pessoa: %v", err)
	}
	if !m.opens(ctx, conta, deGente) || m.opens(ctx, conta, "outra senha") {
		t.Error("a conferência da senha de hoje errou")
	}
	if d, err := m.set(ctx, conta, dois, []string{"outra senha", deGente}); err != nil || d != "senha de "+conta+" trocada" || m.works(ctx, conta, dois) != nil {
		t.Errorf("assumir com a senha de hoje: %q %v", d, err)
	}
	contaComToken(t, m, deGente)
	if tem, err := m.hasToken(ctx, conta); err != nil {
		t.Errorf("token: %v", err)
	} else {
		t.Logf("a conta criada pelo root tem o token seguro: %v", tem)
	}
	people, err := hoststate.LoggedUsers(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range people { // a de quem está usando o Mac, nunca
		if _, err := m.set(ctx, p.Account, um, nil); !errors.Is(err, jobs.ErrRefused) {
			t.Errorf("mexeu na conta de %s: %v", p.Account, err)
		}
	}
}
