package tempadmin

import (
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/platform"
)

// O grupo de verdade: ler sempre; pôr e tirar só no CI, com uma conta criada para o teste.
func TestGrupoDoMacDeVerdade(t *testing.T) {
	g := macAdmins{run: platform.ExecRunner{}}
	for conta, quer := range map[string]bool{"root": true, "nobody": false} {
		if ok, err := g.Has(conta); err != nil || ok != quer {
			t.Errorf("%s: %v %v", conta, ok, err)
		}
		if _, refusal, err := g.Person(conta); err != nil || refusal == "" {
			t.Errorf("%s: aceitou como pessoa: %v", conta, err)
		}
	}
	if os.Geteuid() != 0 || os.Getenv("PATCHD_TEST_CORRECOES") != "1" {
		t.Skip("precisa de root e de um Mac descartável (PATCHD_TEST_CORRECOES=1)")
	}
	const conta = "patchd.teste-adm"
	cria := exec.Command("/usr/sbin/sysadminctl", "-addUser", conta, "-password", "-")
	cria.Stdin = strings.NewReader("Tx9!pd-teste-42-mac\n")
	if out, err := cria.CombinedOutput(); err != nil {
		t.Fatalf("criar a conta: %v %s", err, out)
	}
	id, refusal, err := g.Person(conta)
	if err != nil || refusal != "" {
		t.Fatalf("%q %v", refusal, err)
	}
	tem := func(quer bool) {
		t.Helper()
		if ok, err := g.Has(id); err != nil || ok != quer {
			t.Fatalf("no grupo: %v, queria %v: %v", ok, quer, err)
		}
		// O sudo é quem diz se vale: sem ser administrador, ele nem pergunta a senha.
		out, _ := exec.Command("/usr/bin/sudo", "-u", conta, "/usr/bin/sudo", "-n", "-l").CombinedOutput()
		t.Logf("administrador=%v: %s", quer, strings.TrimSpace(string(out)))
	}
	tem(false)
	for range 2 {
		if err := g.Add(id, time.Time{}); err != nil {
			t.Fatal(err)
		}
	}
	tem(true)
	for range 2 {
		if err := g.Remove(id); err != nil {
			t.Fatal(err)
		}
	}
	tem(false)
	if err := g.Add(id, time.Time{}); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command("/usr/sbin/sysadminctl", "-deleteUser", conta).CombinedOutput(); err != nil {
		t.Logf("apagar a conta: %v %s", err, out)
	}
	if err := g.Remove(id); err != nil {
		t.Errorf("a conta apagada prende o prazo: %v", err)
	}
}
