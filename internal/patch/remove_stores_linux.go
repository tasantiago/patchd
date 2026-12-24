package patch

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/tasantiago/patchd/internal/jobs"
	"github.com/tasantiago/patchd/internal/linuxapps"
	"github.com/tasantiago/patchd/internal/protocol"
)

// removeFromStore remove um programa do Snap ou do Flatpak (os métodos snap e flatpak). Cada loja só tira o programa pedido: as peças que
// ele dividia com outros ficam. A versão não barra, porque o Snap se atualiza sozinho entre um inventário e outro.
func (r *PackageRemover) removeFromStore(ctx context.Context, unit func(cmd ...string) ([]byte, error), p jobs.UninstallParams) (string, error) {
	store, id := protocol.Software{Source: p.Key}.Store()
	find := func() (linuxapps.App, bool, error) {
		apps, errs := r.Stores.Apps(ctx)
		i := slices.IndexFunc(apps, func(a linuxapps.App) bool { return a.Store == store && a.ID == id })
		if i < 0 {
			return linuxapps.App{}, false, errors.Join(errs...)
		}
		return apps[i], true, nil
	}
	app, found, err := find()
	switch {
	case err != nil:
		return "", fmt.Errorf("ler os programas instalados: %w", err)
	case !found:
		return "", fmt.Errorf("%w: %s não está instalado pelo %s (já saiu?)", jobs.ErrRefused, p.Name, store)
	}
	cmd, kept := []string{linuxapps.SnapPath, "remove", id}, ""
	if store == "Flatpak" {
		cmd, kept = []string{linuxapps.FlatpakPath, "uninstall", "--system", "-y", "--noninteractive", id}, "; os arquivos dele ficam na pasta de cada pessoa, em .var/app/"+id
	}
	out, err := unit(cmd...)
	if err != nil {
		return lastLines(out, 2), fmt.Errorf("%s: %w", store, err)
	}
	if strings.Contains(string(out), "snapshot saved") {
		kept = "; o Snap guardou os dados dele por 31 dias (snap saved mostra)"
	}
	// O snap remove termina bem até com um nome que não existe: quem diz é a lista.
	if _, still, err := find(); err != nil {
		return "", fmt.Errorf("o %s terminou, mas não deu para conferir: %w", store, err)
	} else if still {
		return lastLines(out, 2), fmt.Errorf("o %s terminou, mas %s continua instalado", store, app.Title)
	}
	return fmt.Sprintf("%s: %s %s removido%s", store, app.Title, app.Version, kept), nil
}
