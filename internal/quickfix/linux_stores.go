package quickfix

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/tasantiago/patchd/internal/linuxapps"
)

// updateStores traz a versão nova dos programas que vieram do Snap e do Flatpak. As atualizações do sistema não passam por eles, e o
// Flatpak só se atualiza sozinho onde a loja da área de trabalho faz isso.
func (f *Fixer) updateStores(ctx context.Context) (string, error) {
	snap, flatpak := f.Stores.Snapd.Present(), f.Stores.HasFlatpak()
	if !snap && !flatpak {
		return "", errors.New("este computador não tem o Snap nem o Flatpak: os programas dele vêm dos pacotes, e atualizam com o sistema")
	}
	before, errs := f.Stores.Apps(ctx)
	if len(before) == 0 {
		return "não há programa do Snap nem do Flatpak instalado para todos neste computador", errors.Join(errs...)
	}
	// O que começou termina, mesmo que o agente pare.
	work := context.WithoutCancel(ctx)
	if snap {
		if _, err := f.Outside.Run(work, linuxapps.SnapPath, "refresh"); err != nil {
			errs = append(errs, fmt.Errorf("a loja do Snap: %w", err))
		}
	}
	if flatpak {
		if _, err := f.Outside.Run(work, linuxapps.FlatpakPath, "update", "--system", "-y", "--noninteractive"); err != nil {
			errs = append(errs, fmt.Errorf("o Flatpak: %w", err))
		}
	}
	after, _ := f.Stores.Apps(work)
	var did []string
	if ch := linuxapps.Changed(before, after); len(ch) > 0 {
		did = append(did, plural(len(ch), "programa atualizado", "programas atualizados")+": "+joinSome(ch, 12))
	} else if len(errs) == 0 {
		did = append(did, plural(len(after), "programa, já na versão mais nova", "programas, todos na versão mais nova"))
	}
	if snap && len(errs) == 0 {
		// O Snap não troca o programa aberto: ele fica para quando a pessoa fechar.
		if late, err := f.Stores.Snapd.Outdated(work); err == nil {
			var names []string
			for _, s := range late {
				if slices.ContainsFunc(after, func(a linuxapps.App) bool { return a.Store == "Snap" && a.ID == s.Name }) {
					names = append(names, s.Title)
				}
			}
			if len(names) > 0 {
				did = append(did, "ficou para quando fechar, porque está aberto: "+joinSome(names, 8))
			}
		}
	}
	return strings.Join(did, "; "), errors.Join(errs...)
}
