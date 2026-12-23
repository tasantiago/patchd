package localadmin

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/adminpw"
	"github.com/tasantiago/patchd/internal/hoststate"
	"github.com/tasantiago/patchd/internal/jobs"
)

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
