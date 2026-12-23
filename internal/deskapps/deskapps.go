// Package deskapps são os programas abertos na tela da pessoa (docs/resolver.md): quais têm janela, qual parou de
// responder, e fechar um deles quando ela pede. Roda na Central, com a conta dela, e só alcança o que é dela.
package deskapps

import (
	"errors"
	"slices"
	"strings"
)

// App é um programa com janela aberta.
type App struct {
	Exe   string // excel.exe
	Title string // de uma janela dele; da travada, se há uma
	Hung  bool   // uma janela parou de responder
}

var (
	ErrUnsupported = errors.New("só no Windows")
	ErrNotOpen     = errors.New("o programa não está mais aberto")
	ErrStillOpen   = errors.New("o programa continua aberto")       // provavelmente pergunta se é para salvar
	ErrAnswered    = errors.New("o programa voltou a responder")    // não se encerra quem responde
	ErrElevated    = errors.New("o programa é de um administrador") // o Windows não deixa outra conta mexer nele
)

// system: as janelas do próprio Windows e as da Central. Não aparecem na lista, nem se fecham por aqui.
var system = []string{"applicationframehost.exe", "textinputhost.exe", "shellexperiencehost.exe", "startmenuexperiencehost.exe", "searchhost.exe", "searchapp.exe", "searchui.exe",
	"lockapp.exe", "logonui.exe", "dwm.exe", "csrss.exe", "winlogon.exe", "sihost.exe", "taskmgr.exe", "patchd-app.exe", "patchd.exe"}

func ours(exe string) bool { return slices.Contains(system, strings.ToLower(exe)) }

// Closable: dá para fechar daqui. O Explorador é também a barra de tarefas e a área de trabalho.
func Closable(exe string) bool {
	return exe != "" && !ours(exe) && !strings.EqualFold(exe, "explorer.exe")
}

// window é uma janela de primeiro nível.
type window struct {
	exe   string
	title string
	hung  bool
}

// group junta as janelas por programa, os travados na frente.
func group(list []window) []App {
	var out []App
	for _, w := range list {
		if ours(w.exe) || w.exe == "" {
			continue
		}
		i := slices.IndexFunc(out, func(a App) bool { return strings.EqualFold(a.Exe, w.exe) })
		if i < 0 {
			out = append(out, App{Exe: w.exe, Title: w.title, Hung: w.hung})
			continue
		}
		if w.hung && !out[i].Hung {
			out[i].Title, out[i].Hung = w.title, true
		}
	}
	slices.SortStableFunc(out, func(a, b App) int {
		switch {
		case a.Hung == b.Hung:
			return strings.Compare(strings.ToLower(a.Exe), strings.ToLower(b.Exe))
		case a.Hung:
			return -1
		}
		return 1
	})
	return out
}
