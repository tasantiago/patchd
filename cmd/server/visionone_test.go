package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/tasantiago/patchd/internal/machinebox"
)

// O motivo de a chave mestra não carregar, sem o conteúdo dela: a variável ausente, o arquivo
// que não se lê e o formato errado; a chave certa carrega (inclusive com \r\n do Windows).
func TestMotivoDaChaveDasIntegracoes(t *testing.T) {
	dir := t.TempDir()
	key, _ := machinebox.Generate()
	ok := filepath.Join(dir, "ok.key")
	os.WriteFile(ok, []byte(strings.TrimSpace(machinebox.EncodePrivate(key))+"\r\n"), 0600)
	bad := filepath.Join(dir, "ruim.key")
	os.WriteFile(bad, []byte("patchd_mbox_curta-demais-segredo\n"), 0600)
	look := func(env map[string]string) func(string) (string, bool) {
		return func(k string) (string, bool) { v, has := env[k]; return v, has }
	}
	for _, tc := range []struct {
		env  map[string]string
		quer string
	}{
		{map[string]string{}, "não está definida"},
		{map[string]string{"PATCHD_INTEGRATIONS_KEY_FILE": filepath.Join(dir, "nao-existe.key")}, "não foi possível ler"},
		{map[string]string{"PATCHD_INTEGRATIONS_KEY_FILE": bad}, "fora do formato"},
	} {
		m, problem := integrationsMaster(look(tc.env))
		if m != nil || !strings.Contains(problem, tc.quer) || strings.Contains(problem, "segredo") {
			t.Errorf("%v: %q", tc.env, problem)
		}
	}
	if m, problem := integrationsMaster(look(map[string]string{"PATCHD_INTEGRATIONS_KEY_FILE": ok})); m == nil || problem != "" {
		t.Errorf("chave certa: %q", problem)
	}
}
