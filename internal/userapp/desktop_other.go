//go:build !windows && !linux && !darwin

package userapp

import "context"

// OpenURL não faz nada neste sistema (o endereço é mostrado no terminal).
func OpenURL(string) {}

// RevealFile: sem janela neste sistema.
func RevealFile(string) {}

func desktopNotify(context.Context, string, string) {}

func runTray(context.Context, TrayOptions) error { return ErrNoTray }
