package macinstall

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

// O pmset, o ps e o pgrep de um Mac de verdade: um aplicativo que segura a tela conta, e o caffeinate, que só a mantém acesa, não.
func TestQuemSeguraATelaDeVerdade(t *testing.T) {
	segura := func(exe string) {
		t.Helper()
		c := exec.Command(exe, "-d", "-t", "60")
		if err := c.Start(); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = c.Process.Kill(); _ = c.Wait() })
		time.Sleep(time.Second)
	}
	e := &Executor{}
	if e.presenting(t.Context(), execRun) {
		out, _ := exec.Command(pmsetPath, "-g", "assertions").Output()
		t.Skipf("já há um aplicativo segurando a tela deste Mac:\n%s", out)
	}
	segura("/usr/bin/caffeinate")
	if e.presenting(t.Context(), execRun) {
		t.Error("o caffeinate conta como apresentação")
	}
	b, err := os.ReadFile("/usr/bin/caffeinate")
	if err != nil {
		t.Fatal(err)
	}
	app := filepath.Join(t.TempDir(), "Palestra.app", "Contents", "MacOS", "Palestra")
	if err := os.MkdirAll(filepath.Dir(app), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(app, b, 0o755); err != nil {
		t.Fatal(err)
	}
	segura(app)
	if !e.presenting(t.Context(), execRun) {
		out, _ := exec.Command(pmsetPath, "-g", "assertions").Output()
		t.Errorf("um aplicativo segura a tela, e o agente não viu:\n%s", out)
	}
	for nome, quer := range map[string]bool{"Palestra": true, app: true, "Nenhum Programa Com Este Nome": false, app + "2": false} {
		if got, err := Open(t.Context(), []string{nome}, nil); got != quer || err != nil {
			t.Errorf("%s aberto: %t %v", nome, got, err)
		}
	}
}
