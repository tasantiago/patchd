package winmedia

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/tasantiago/patchd/internal/credential"
)

// O passo que guarda o agente, rodado pelo cmd de verdade, com o Windows e o ProgramData em pastas do teste. A imagem da casa pode ter vindo com o agente já
// registrado, ou instalado sem rede: nos dois casos, a identidade de lá não pode ir para este computador, e o resto da pasta fica.
func TestImagemQueTrouxeOAgente(t *testing.T) {
	const espera = "offline-enrollment.json"
	for nome, veio := range map[string][]string{"sem agente": nil, "registrado": {credential.FileName, credential.BoxKeyFile}, "instalado sem rede": {espera}} {
		t.Run(nome, func(t *testing.T) {
			dir := t.TempDir()
			pen, dados, win := filepath.Join(dir, "pen"), filepath.Join(dir, "dados", "patchd"), filepath.Join(dir, "win")
			for _, d := range []string{pen, dados, win} {
				if err := os.MkdirAll(d, 0o755); err != nil {
					t.Fatal(err)
				}
			}
			for p, c := range pacote(t, Kit{Answer: resposta(), Order: 7, Tombo: "41200", Serial: "ABC1200", Image: "Windows 11 Pro", Agent: []byte("msi")}) {
				p = filepath.Join(pen, filepath.FromSlash(p))
				if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(p, []byte(c), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			for _, f := range append(slices.Clone(veio), "outro.txt") {
				if err := os.WriteFile(filepath.Join(dados, f), []byte("x"), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			c := exec.Command("cmd", "/c", filepath.Join(pen, "patchd", "agente.cmd"), pen)
			c.Env = append(os.Environ(), "WINDIR="+win, "ProgramData="+filepath.Dir(dados))
			if out, err := c.CombinedOutput(); err != nil {
				t.Fatalf("%v: %s", err, out)
			}
			sobrou, err := os.ReadDir(dados)
			if err != nil || len(sobrou) != 1 || sobrou[0].Name() != "outro.txt" {
				t.Errorf("sobrou na pasta do agente: %v %v", sobrou, err)
			}
			nota, err := os.ReadFile(filepath.Join(pen, "patchd", "instalacao.txt"))
			if err != nil || strings.Contains(string(nota), "a identidade dele saiu") != (len(veio) > 0) || !strings.Contains(string(nota), "agente guardado") {
				t.Errorf("instalacao.txt: %q %v", nota, err)
			}
			fim, err := os.ReadFile(filepath.Join(win, "Setup", "Scripts", "SetupComplete.cmd"))
			if err != nil || !strings.Contains(string(fim), `if exist "%~dp0patchd.cmd" call "%~dp0patchd.cmd"`) {
				t.Errorf("SetupComplete.cmd: %q %v", fim, err)
			}
			for _, f := range []string{"patchd-agente.msi", "patchd.cmd"} {
				if _, err := os.Stat(filepath.Join(win, "Setup", "Scripts", f)); err != nil {
					t.Error(err)
				}
			}
		})
	}
}
