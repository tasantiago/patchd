package tempadmin

import (
	"os"
	"os/exec"
	"testing"
	"time"

	"golang.org/x/sys/windows"
)

// O grupo de verdade: ler sempre; pôr e tirar só no CI, com uma conta criada para o teste.
func TestGrupoDoWindowsDeVerdade(t *testing.T) {
	g := localAdmins{}
	if ok, err := g.Has("S-1-5-21-1-2-3-4"); err != nil || ok {
		t.Fatalf("conta que não existe: %v %v", ok, err)
	}
	if _, refusal, err := g.Person("BUILTIN\\Users"); err != nil && refusal == "" {
		t.Logf("grupo: %v", err)
	} else if refusal == "" {
		t.Error("aceitou um grupo como pessoa")
	}
	if os.Getenv("PATCHD_TEST_CORRECOES") == "" {
		t.Skip("PATCHD_TEST_CORRECOES não definido: cria uma conta e a põe no grupo (só no CI)")
	}
	const conta = "patchd-teste-adm"                                                                           // a senha tem até 14 letras: com mais, o net user faz uma pergunta
	if out, err := exec.Command("net", "user", conta, "Tx9!pd-teste42", "/add").CombinedOutput(); err != nil { // #nosec G204
		t.Fatalf("criar a conta: %v %s", err, out)
	}
	defer exec.Command("net", "user", conta, "/delete").Run() //nolint:errcheck // o executor do CI é descartável
	computador, err := windows.ComputerName()
	if err != nil {
		t.Fatal(err)
	}
	id, refusal, err := g.Person(computador + `\` + conta)
	if err != nil || refusal != "" {
		t.Fatalf("%q %v", refusal, err)
	}
	tem := func(quer bool) {
		t.Helper()
		if ok, err := g.Has(id); err != nil || ok != quer {
			t.Fatalf("no grupo: %v, queria %v: %v", ok, quer, err)
		}
	}
	tem(false)
	for range 2 { // pôr quem já está, e tirar quem já saiu, não é erro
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
}
