// Package deskset abre as configurações do ambiente gráfico do Linux na tela que cuida de um assunto. Cada ambiente tem o seu programa, e é a
// janela dele que a pessoa conhece. Roda na Central, na sessão e com a conta dela (docs/resolver.md).
package deskset

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

// Os assuntos.
const (
	Sound    = "som"
	Keyboard = "teclado" // os arranjos das teclas
	Mouse    = "mouse"
	Display  = "tela"
	Access   = "acessibilidade" // as teclas de filtragem e de aderência, a lupa, o leitor
	Panel    = "painel"         // a barra
)

// desks: o programa de cada ambiente, pelo nome que ele se dá no XDG_CURRENT_DESKTOP. Mais de um: vale o primeiro que está instalado. O Budgie
// se diz também GNOME, e por isso vem antes.
var desks = []struct {
	name  string
	pages map[string][]string
}{
	{"BUDGIE", under("budgie-control-center", "sound", "keyboard", "mouse", "display", "universal-access", "")},
	{"GNOME", under("gnome-control-center", "sound", "keyboard", "mouse", "display", "universal-access", "")},
	{"X-CINNAMON", under("cinnamon-settings", "sound", "keyboard", "mouse", "display", "accessibility", "panel")},
	{"KDE", map[string][]string{Sound: {"systemsettings kcm_pulseaudio", "systemsettings5 kcm_pulseaudio"}, Keyboard: {"systemsettings kcm_keyboard", "systemsettings5 kcm_keyboard"},
		Mouse: {"systemsettings kcm_mouse", "systemsettings5 kcm_mouse"}, Display: {"systemsettings kcm_kscreen", "systemsettings5 kcm_kscreen"}, Access: {"systemsettings kcm_access", "systemsettings5 kcm_access"}}},
	{"XFCE", map[string][]string{Sound: {"pavucontrol", "pavucontrol-qt"}, Keyboard: {"xfce4-keyboard-settings"}, Mouse: {"xfce4-mouse-settings"}, Display: {"xfce4-display-settings"},
		Access: {"xfce4-accessibility-settings"}, Panel: {"xfce4-panel --preferences"}}},
	{"MATE", map[string][]string{Sound: {"mate-volume-control", "pavucontrol"}, Keyboard: {"mate-keyboard-properties"}, Mouse: {"mate-mouse-properties"}, Display: {"mate-display-properties"},
		Access: {"mate-at-properties"}}},
	{"LXQT", map[string][]string{Sound: {"pavucontrol-qt", "pavucontrol"}, Keyboard: {"lxqt-config-input"}, Mouse: {"lxqt-config-input"}, Display: {"lxqt-config-monitor"}}},
}

// under: um programa só, com o nome da tela atrás.
func under(bin, sound, keyboard, mouse, display, access, panel string) map[string][]string {
	out := map[string][]string{}
	for page, name := range map[string]string{Sound: sound, Keyboard: keyboard, Mouse: mouse, Display: display, Access: access, Panel: panel} {
		if name != "" {
			out[page] = []string{bin + " " + name}
		}
	}
	return out
}

// ErrUnknown: este ambiente não tem a tela, ou não está instalada.
var ErrUnknown = errors.New("este computador não deixa abrir esta tela por aqui")

var binDir = "/usr/bin"

// command: o que abre a tela neste ambiente; nil: nada.
func command(desktop, page string) []string {
	names := strings.Split(strings.ToUpper(desktop), ":")
	for _, d := range desks {
		if !slices.Contains(names, d.name) {
			continue
		}
		for _, c := range d.pages[page] {
			f := strings.Fields(c)
			f[0] = filepath.Join(binDir, f[0])
			if fi, err := os.Stat(f[0]); err == nil && fi.Mode().IsRegular() {
				return f
			}
		}
		return nil
	}
	return nil
}

// Has: dá para abrir a tela daqui.
func Has(page string) bool { return command(os.Getenv("XDG_CURRENT_DESKTOP"), page) != nil }

// settle: o programa que não consegue abrir sai logo; o que abriu fica, ou entrega o pedido à janela que já estava aberta.
const settle = 1500 * time.Millisecond

// Open abre a tela.
func Open(page string) error {
	c := command(os.Getenv("XDG_CURRENT_DESKTOP"), page)
	if c == nil {
		return ErrUnknown
	}
	cmd := exec.Command(c[0], c[1:]...) // #nosec G204 -- um dos programas da lista
	if err := cmd.Start(); err != nil {
		return err
	}
	left := make(chan error, 1)
	go func() { left <- cmd.Wait() }()
	select {
	case err := <-left:
		return err
	case <-time.After(settle):
		return nil
	}
}
