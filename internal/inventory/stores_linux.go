package inventory

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"time"

	"github.com/tasantiago/patchd/internal/linuxapps"
	"github.com/tasantiago/patchd/internal/platform"
	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/sensor"
)

// dpkgInfoDir: a pasta em que o dpkg guarda a lista de arquivos de cada pacote, escrita quando ele é instalado ou atualizado.
const dpkgInfoDir = "/var/lib/dpkg/info"

// stores lê o que o Linux tem de programa além dos pacotes, e o que dos pacotes é programa para a pessoa. Substituível nos testes.
type stores struct {
	linuxapps.Stores
	menu  string // a pasta dos programas do menu que vieram de pacote
	info  string // a pasta do dpkg
	homes func() ([]sensor.Profile, error)
}

func newStores(run platform.Runner) *stores {
	return &stores{Stores: linuxapps.Here(run), menu: linuxapps.DesktopDir, info: dpkgInfoDir, homes: sensor.Profiles}
}

// add completa os pacotes de list (o nome no menu e a data) e devolve os programas do Snap e do Flatpak.
func (s *stores) add(ctx context.Context, manager string, list []Software) ([]Software, error) {
	titles := linuxapps.Titles(ctx, s.Run, manager, s.menu)
	for i := range list {
		list[i].Title = titles[list[i].Name]
		if manager == "dpkg" { // o dpkg não guarda a data; o rpm, sim
			list[i].InstallDate = s.dpkgDate(list[i])
		}
	}
	var out []Software
	var errs []error
	if s.Snapd.Present() {
		snaps, err := s.Snapd.List(ctx, false)
		if err != nil {
			errs = append(errs, err)
		}
		for _, a := range snaps {
			sw := Software{Name: a.Name, Version: a.Version, Publisher: a.Publisher.Name, Scope: "machine", Source: protocol.SourceSnap + a.Name}
			if !a.Installed.IsZero() {
				sw.InstallDate = a.Installed.UTC().Format(time.DateOnly)
			}
			if a.Program() {
				sw.Title, sw.Uninstall = a.Menu(), protocol.UninstallSnap
			} else {
				sw.SystemComponent = true // a base dos outros (core24, gnome-46-2404), e o próprio snapd
			}
			out = append(out, sw)
		}
	}
	if s.HasFlatpak() {
		apps, err := s.Flatpaks(ctx)
		if err != nil {
			errs = append(errs, err)
		}
		homes, err := s.homes()
		if err != nil {
			errs = append(errs, err)
		}
		for _, h := range homes {
			apps = append(apps, linuxapps.UserFlatpaks(h.Home, h.User)...)
		}
		for _, a := range apps {
			sw := Software{Name: a.Name, Title: a.Title, Version: a.Version, Publisher: a.Origin, Arch: a.Arch, Scope: "machine", Source: protocol.SourceFlatpak + a.ID}
			if a.User != "" {
				sw.Scope, sw.User = "user", a.User
			} else {
				sw.Uninstall = protocol.UninstallFlatpak
			}
			out = append(out, sw)
		}
	}
	return out, errors.Join(errs...)
}

// dpkgDate: quando o pacote foi instalado ou atualizado pela última vez, como o rpm informa.
func (s *stores) dpkgDate(p Software) string {
	for _, name := range []string{p.Name, p.Name + ":" + p.Arch} { // o pacote que aceita duas arquiteturas leva a dele no nome
		if fi, err := os.Stat(filepath.Join(s.info, name+".list")); err == nil {
			return fi.ModTime().UTC().Format(time.DateOnly)
		}
	}
	return ""
}
