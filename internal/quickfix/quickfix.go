// Package quickfix faz, no agente, as correções rápidas do atendimento (jobs.TypeQuickFix,
// docs/correcoes-rapidas.md). O catálogo é fechado: o job traz o nome da correção e mais nada;
// os comandos, as pastas e os serviços de cada uma são fixos aqui. Cada correção confere o
// efeito e conta o que fez; o que não deu certo volta como erro, com o ponto em que parou.
package quickfix

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/tasantiago/patchd/internal/askscreen"
	"github.com/tasantiago/patchd/internal/jobs"
	"github.com/tasantiago/patchd/internal/linuxapps"
	"github.com/tasantiago/patchd/internal/pkgstate"
	"github.com/tasantiago/patchd/internal/platform"
)

// ErrNotHere: a correção não existe neste sistema.
var ErrNotHere = errors.New("esta correção não serve a este sistema")

// Fixer faz as correções. Os campos são injetáveis nos testes.
type Fixer struct {
	Run    platform.Runner
	Slow   platform.Runner // para o que demora (DISM); nil: Run
	Exists func(path string) bool
	// O gerenciador de pacotes do Linux (packages.go).
	Outside  platform.Runner         // fora das proteções do serviço: o que instala
	Packages func() *pkgstate.Reader // nil: a distribuição não tem apt, dnf nem zypper
	Full     func() bool             // o disco do sistema está cheio
	Root     string                  // a raiz do sistema; nos testes, uma pasta
	// Session: a sessão gráfica de quem está na tela do Linux (linux_fixes.go).
	Session func() (*askscreen.Session, error)
	Stores  linuxapps.Stores // o Snap e o Flatpak (linux_stores.go)
	sys     system
}

// system é o que muda de um sistema para o outro.
type system interface {
	fix(ctx context.Context, f *Fixer, id string) (string, error)
}

// New monta o Fixer deste sistema.
func New() *Fixer {
	run := platform.ExecRunner{Timeout: 3 * time.Minute}
	return &Fixer{Run: run, Slow: platform.ExecRunner{Timeout: 15 * time.Minute}, Exists: func(p string) bool { _, err := os.Stat(p); return err == nil }, sys: newSystem(),
		Outside: platform.OutsideRunner{Timeout: 25 * time.Minute}, Packages: packageReader(run), Full: systemFull, Session: askscreen.New().Session, Stores: linuxapps.Here(run)}
}

// Fix faz a correção. Correção desconhecida ou de outro sistema: jobs.ErrRefused (nada mudou).
func (f *Fixer) Fix(ctx context.Context, p jobs.QuickFixParams) (string, error) {
	if _, ok := jobs.QuickFixByID(p.Fix); !ok {
		return "", fmt.Errorf("%w: correção desconhecida %q", jobs.ErrRefused, p.Fix)
	}
	detail, err := f.sys.fix(ctx, f, p.Fix)
	if errors.Is(err, ErrNotHere) {
		return "", fmt.Errorf("%w: %w", jobs.ErrRefused, err)
	}
	return detail, err
}

// CanLock: a máquina sabe bloquear a tela (o agente só anuncia a capacidade assim). No Linux, quem
// bloqueia é o logind: sem o systemd no comando (contêiner, outro init), o loginctl existe e não faz nada.
func (f *Fixer) CanLock(goos string) bool {
	return goos == "windows" || goos == "darwin" || goos == "linux" && f.Exists("/run/systemd/system") && f.first("/usr/bin/loginctl", "/bin/loginctl") != ""
}

// first: o primeiro caminho que existe.
func (f *Fixer) first(paths ...string) string {
	for _, p := range paths {
		if f.Exists(p) {
			return p
		}
	}
	return ""
}

func plural(n int, one, many string) string {
	if n == 1 {
		return "1 " + one
	}
	return fmt.Sprintf("%d %s", n, many)
}

// oneLine: a saída de um comando numa linha curta, para o detalhe.
func oneLine(b []byte) string {
	s := strings.Join(strings.Fields(string(b)), " ")
	if r := []rune(s); len(r) > 200 {
		s = string(r[:200]) + "…"
	}
	return s
}
