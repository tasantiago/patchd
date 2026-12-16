package userapp

import "context"

// runTray: o ícone da barra de menus do Mac ainda não existe: sem ele, ErrNoTray.
func runTray(context.Context, TrayOptions) error { return ErrNoTray }
