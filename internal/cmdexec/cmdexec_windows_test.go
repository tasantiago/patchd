package cmdexec

import (
	"strings"
	"testing"

	"github.com/tasantiago/patchd/internal/jobs"
)

// O PowerShell de verdade recebe o texto como a pessoa o escreveu: as aspas, a barra antes delas, os acentos e o código de saída. E o erro volta em
// texto, e não no XML dele.
func TestPowerShellDeVerdade(t *testing.T) {
	t.Setenv("PSModulePath", "") // o CI roda os testes dentro do PowerShell 7, e os módulos dele não abrem no do Windows
	r := New()
	r.Dir = t.TempDir()
	res, err := r.Execute(t.Context(), jobs.CommandParams{Shell: jobs.ShellPowerShell, TimeoutSec: 120,
		Command: `Write-Output "ação ""entre aspas"" em 'C:\Program Files\'"; 'a','b' | ForEach-Object { "item $_" }; Write-Error 'não deu'; exit 7`})
	if err != nil {
		t.Fatal(err)
	}
	if res.ExitCode != 7 {
		t.Errorf("código %d", res.ExitCode)
	}
	for _, quer := range []string{`ação "entre aspas" em 'C:\Program Files\'`, "item a", "item b", "não deu"} {
		if !strings.Contains(res.Output, quer) {
			t.Errorf("faltou %q em %q", quer, res.Output)
		}
	}
	if strings.Contains(res.Output, "CLIXML") {
		t.Errorf("o erro veio em XML: %q", res.Output)
	}
}
