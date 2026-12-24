package patch

import (
	"context"
	"fmt"
	"strings"

	"github.com/tasantiago/patchd/internal/pkgstate"
	"github.com/tasantiago/patchd/internal/platform"
)

// sickFunc diz o que está quebrado no gerenciador de pacotes, com a correção que resolve; vazio: nada. A mensagem do apt fala do pacote que
// ele não conseguiu terminar, e quem atende só vê um código.
type sickFunc func(ctx context.Context, manager string) string

func packageHealth(run platform.Runner) sickFunc {
	return func(ctx context.Context, manager string) string {
		return sickText(pkgstate.New(run, manager).Read(ctx))
	}
}

func sickText(s pkgstate.State) string {
	var what string
	switch {
	case s.Problem != "":
		what = "a lista de pacotes instalados deste computador está com defeito"
	case len(s.Broken) > 5:
		what = fmt.Sprintf("há %d programas instalados pela metade neste computador (%s...)", len(s.Broken), strings.Join(s.Broken[:5], ", "))
	case len(s.Broken) > 0:
		what = "há programa instalado pela metade neste computador (" + strings.Join(s.Broken, ", ") + ")"
	case len(s.Missing) > 0:
		what = "faltam dependências de outros programas neste computador"
	default:
		return ""
	}
	return what + `; use a correção "Reparar o gerenciador de pacotes", na aba Diagnóstico`
}

// with junta ao erro o que está quebrado, se houver.
func (f sickFunc) with(ctx context.Context, manager string, err error) error {
	if f == nil || err == nil {
		return err
	}
	if s := f(ctx, manager); s != "" {
		return fmt.Errorf("%s (%w)", s, err)
	}
	return err
}
