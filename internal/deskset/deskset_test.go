package deskset

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"testing"
	"time"
)

func instala(t *testing.T, programas map[string]string) {
	t.Helper()
	antes := binDir
	binDir = t.TempDir()
	t.Cleanup(func() { binDir = antes })
	for nome, texto := range programas {
		if err := os.WriteFile(filepath.Join(binDir, nome), []byte(texto), 0o700); err != nil { // #nosec G306 -- programa de teste, precisa rodar
			t.Fatal(err)
		}
	}
}

func TestTelaDeCadaAmbiente(t *testing.T) {
	instala(t, map[string]string{"gnome-control-center": "", "budgie-control-center": "", "cinnamon-settings": "", "systemsettings5": "", "pavucontrol": "", "xfce4-panel": "", "mate-at-properties": ""})
	for _, c := range []struct {
		ambiente, tela string
		quer           []string
	}{
		{"ubuntu:GNOME", Sound, []string{"gnome-control-center", "sound"}},
		{"GNOME", Access, []string{"gnome-control-center", "universal-access"}},
		{"GNOME", Panel, nil},
		{"Budgie:GNOME", Display, []string{"budgie-control-center", "display"}},
		{"X-Cinnamon", Panel, []string{"cinnamon-settings", "panel"}},
		{"KDE", Keyboard, []string{"systemsettings5", "kcm_keyboard"}},
		{"XFCE", Sound, []string{"pavucontrol"}},
		{"XFCE", Panel, []string{"xfce4-panel", "--preferences"}},
		{"XFCE", Mouse, nil}, // não está instalada
		{"MATE", Access, []string{"mate-at-properties"}},
		{"MATE", Sound, []string{"pavucontrol"}},
		{"sway", Sound, nil},
		{"", Sound, nil},
		{"GNOME", "outra", nil},
	} {
		g := command(c.ambiente, c.tela)
		if len(g) > 0 {
			g[0] = filepath.Base(g[0])
		}
		if !slices.Equal(g, c.quer) {
			t.Errorf("%s, %s: %q", c.ambiente, c.tela, g)
		}
	}
}

func TestAbreATela(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("os programas de teste são scripts do Linux")
	}
	marca := filepath.Join(t.TempDir(), "abriu")
	instala(t, map[string]string{"gnome-control-center": "#!/bin/sh\necho \"$1\" > " + marca + "\nexec sleep 5\n", "pavucontrol": "#!/bin/sh\nexit 3\n"})
	t.Setenv("XDG_CURRENT_DESKTOP", "GNOME")
	antes := time.Now()
	if err := Open(Keyboard); err != nil || time.Since(antes) > 4*time.Second {
		t.Errorf("a janela que fica aberta não segura a Central: %v, %v", err, time.Since(antes))
	}
	if b, err := os.ReadFile(marca); err != nil || string(b) != "keyboard\n" { // #nosec G304 -- pasta do teste
		t.Errorf("%q %v", b, err)
	}
	if err := Open(Panel); !errors.Is(err, ErrUnknown) || Has(Panel) || !Has(Sound) {
		t.Errorf("a tela que o ambiente não tem: %v", err)
	}
	t.Setenv("XDG_CURRENT_DESKTOP", "XFCE")
	if err := Open(Sound); err == nil {
		t.Error("o programa que não abriu passa por aberto")
	}
}
