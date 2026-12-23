package macinstall

import (
	"context"
	"io"
	"os"
	"path"
	"strings"

	"github.com/tasantiago/patchd/internal/installomator"
)

const plutilPath = "/usr/bin/plutil"

// openApp confere se o programa está aberto antes de chamar o Installomator, e devolve o nome do processo. O Installomator procura pelo
// nome que está no rótulo, e nem sempre é o do processo: o do GIMP é "gimp", e ele procura "GIMP". Sem achar, trocaria o programa por
// baixo de quem o usa. Aqui vale o executável do próprio aplicativo, o da pasta Aplicativos, que é o que o Installomator troca.
// Sem como saber, fica a conferência dele.
func openApp(ctx context.Context, script, label string, run runner) string {
	b, err := os.ReadFile(script) // #nosec G304 -- o script do job, na pasta do agente, com o SHA-256 conferido
	if err != nil {
		return ""
	}
	app := ""
	for _, l := range installomator.Labels(b) {
		if l.ID == label {
			app = "/Applications/" + l.App + ".app"
			break
		}
	}
	if app == "" {
		return ""
	}
	ctx, cancel := context.WithTimeout(ctx, askLimit)
	defer cancel()
	out, code, err := run(ctx, plutilPath, []string{"-extract", "CFBundleExecutable", "raw", "-o", "-", app + "/Contents/Info.plist"}, io.Discard)
	exe := strings.TrimSpace(string(out))
	if err != nil || code != 0 || exe == "" || path.Base(exe) != exe {
		return "" // não está instalado
	}
	out, _, _ = run(ctx, psPath, []string{"-axww", "-o", "comm="}, io.Discard)
	for line := range strings.Lines(string(out)) {
		if strings.TrimSpace(line) == app+"/Contents/MacOS/"+exe {
			return exe
		}
	}
	return ""
}
