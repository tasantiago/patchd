package userapp

import "context"

// runTray: o ícone do Linux (StatusNotifierItem) ainda não existe: sem ele, ErrNoTray.
func runTray(context.Context, TrayOptions) error { return ErrNoTray }
