package macsession

import (
	"context"
	"os"
	"os/exec"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/hoststate"
	"github.com/tasantiago/patchd/internal/platform"
)

// Na sessão de verdade: lista os programas, abre a Calculadora e a fecha com educação, sem nenhuma permissão especial.
func TestSessaoDeVerdade(t *testing.T) {
	if os.Geteuid() != 0 {
		t.Skip("precisa de root, como o agente")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Minute)
	defer cancel()
	m := Mac{Run: platform.ExecRunner{}, Users: hoststate.LoggedUsers}
	people, err := m.Sessions(ctx)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("sessões: %+v", people)
	if len(people) == 0 {
		t.Skip("ninguém com a sessão gráfica aberta")
	}
	s := people[0]
	apps, err := m.Apps(ctx, s)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("abertos: %+v", apps)
	if os.Getenv("PATCHD_TEST_CORRECOES") != "1" {
		t.Skip("PATCHD_TEST_CORRECOES não é 1: não abre nem fecha programas")
	}
	const calculadora = "com.apple.calculator"
	if out, err := exec.CommandContext(ctx, launchctlPath, "asuser", s.UID, sudoPath, "-u", "#"+s.UID, "/usr/bin/open", "-b", calculadora).CombinedOutput(); err != nil {
		t.Fatalf("abrir a Calculadora: %v %s", err, out)
	}
	espera := func(aberta bool) bool {
		for range 40 {
			l, err := m.Apps(ctx, s, calculadora)
			if err != nil {
				t.Fatal(err)
			}
			if (len(l) > 0) == aberta {
				t.Logf("aberta=%t: %+v", aberta, l)
				return true
			}
			time.Sleep(time.Second)
		}
		return false
	}
	if !espera(true) {
		t.Fatal("a Calculadora não apareceu na lista")
	}
	if l, err := m.Quit(ctx, s, calculadora); err != nil || len(l) != 1 {
		t.Fatalf("fechar: %+v %v", l, err)
	}
	if !espera(false) {
		t.Error("a Calculadora não fechou")
	}
}
