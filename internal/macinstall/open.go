package macinstall

import (
	"context"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/tasantiago/patchd/internal/installomator"
)

const plutilPath = "/usr/bin/plutil"

// openApp confere se o programa está aberto antes de chamar o Installomator, e devolve o caminho do executável que está rodando. O
// Installomator procura pelo nome que está no rótulo, e nem sempre é o do processo: o do GIMP é "gimp", e ele procura "GIMP". Sem achar,
// trocaria o programa por baixo de quem o usa. Aqui vale o executável do próprio aplicativo, o da pasta Aplicativos, que é o que o
// Installomator troca. Sem como saber, fica a conferência dele; e o rótulo que diz que o programa pode ser trocado aberto é respeitado.
func openApp(ctx context.Context, script, label string, run runner) string {
	b, err := os.ReadFile(script) // #nosec G304 -- o script do job, na pasta do agente, com o SHA-256 conferido
	if err != nil {
		return ""
	}
	app := ""
	for _, l := range installomator.Labels(b) {
		if l.ID == label && !l.WhileOpen {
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
	if err != nil || code != 0 {
		return "" // não está instalado
	}
	exe := app + "/Contents/MacOS/" + strings.TrimSpace(string(out))
	if open, err := running(ctx, exe, run); err != nil || !open {
		return ""
	}
	return exe
}

// running diz se alguém, em qualquer sessão, está com o executável aberto. O disco do Mac não distingue maiúsculas.
func running(ctx context.Context, exe string, run runner) (bool, error) {
	out, code, err := run(ctx, psPath, []string{"-axww", "-o", "comm="}, io.Discard)
	if err != nil {
		return false, err
	}
	if code != 0 {
		return false, fmt.Errorf("ps saiu com o código %d", code)
	}
	for line := range strings.Lines(string(out)) {
		if strings.EqualFold(strings.TrimSpace(line), exe) {
			return true, nil
		}
	}
	return false, nil
}
