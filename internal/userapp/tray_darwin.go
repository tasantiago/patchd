package userapp

import (
	"context"
	"os"
)

const osascriptPath = "/usr/bin/osascript"

// runTray: o escudo na barra de menus do Mac, pelo auxiliar em JavaScript for Automation
// (trayhelper.go). Sem o osascript, ou se o ícone não aparece, ErrNoTray: a Central segue sem
// ele, com os avisos na Central de Notificações.
func runTray(ctx context.Context, opts TrayOptions) error {
	if _, err := os.Stat(osascriptPath); err != nil {
		return ErrNoTray
	}
	return runHelperTray(ctx, opts, []string{osascriptPath, "-l", "JavaScript", "-e", macMenuScript(Title)})
}
