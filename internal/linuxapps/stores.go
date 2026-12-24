package linuxapps

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// SnapPath: o comando do Snap. Quem muda alguma coisa é ele; a leitura vem do serviço (Snapd).
const SnapPath = "/usr/bin/snap"

// Stores são as lojas deste computador. O que falta nele não é erro: um Fedora não tem o Snap, um Ubuntu novo não tem o Flatpak.
type Stores struct {
	Run     Runner
	Snapd   Snapd
	Flatpak string // o comando
	Menu    string // os programas do Flatpak que estão no menu de todos
}

// Here são as lojas de verdade.
func Here(run Runner) Stores {
	return Stores{Run: run, Snapd: Snapd{Socket: SnapdSocket}, Flatpak: FlatpakPath, Menu: FlatpakMenu}
}

// HasFlatpak: o computador tem o Flatpak.
func (s Stores) HasFlatpak() bool {
	_, err := os.Stat(s.Flatpak)
	return s.Flatpak != "" && err == nil
}

// Flatpaks lista os programas do Flatpak instalados para o computador inteiro.
func (s Stores) Flatpaks(ctx context.Context) ([]Flatpak, error) {
	out, err := s.Run.Run(ctx, FlatpakPath, "list", "--system", "--app", "--columns="+strings.Join(flatpakColumns, ","))
	if err != nil {
		return nil, err
	}
	list := parseFlatpaks(string(out))
	for i, a := range list {
		if n := fileMenuName(filepath.Join(s.Menu, a.ID+".desktop")); n != "" {
			list[i].Title = n
		} else {
			list[i].Title = a.Name
		}
	}
	return list, nil
}

// OutdatedFlatpaks lista os programas do Flatpak com versão nova nos repositórios. Precisa de rede.
func (s Stores) OutdatedFlatpaks(ctx context.Context) ([]Flatpak, error) {
	out, err := s.Run.Run(ctx, FlatpakPath, "remote-ls", "--system", "--updates", "--app", "--columns="+strings.Join(flatpakColumns, ","))
	if err != nil {
		return nil, err
	}
	return parseFlatpaks(string(out)), nil
}

// App é um programa de uma loja, instalado para o computador inteiro.
type App struct {
	Store, ID, Title, Version string // Store: Snap ou Flatpak
}

// Apps lista os programas das duas lojas. O erro de uma não esconde os da outra.
func (s Stores) Apps(ctx context.Context) ([]App, []error) {
	var out []App
	var errs []error
	if s.Snapd.Present() {
		l, err := s.Snapd.List(ctx, false)
		if err != nil {
			errs = append(errs, err)
		}
		for _, a := range l {
			if a.Program() {
				out = append(out, App{"Snap", a.Name, a.Menu(), a.Version})
			}
		}
	}
	if s.HasFlatpak() {
		l, err := s.Flatpaks(ctx)
		if err != nil {
			errs = append(errs, fmt.Errorf("o Flatpak: %w", err))
		}
		for _, a := range l {
			out = append(out, App{"Flatpak", a.ID, a.Title, a.Version})
		}
	}
	return out, errs
}

// Changed diz o que mudou de versão entre duas listas: "Firefox (146.0 → 147.0)".
func Changed(before, after []App) []string {
	var out []string
	for _, a := range after {
		i := slices.IndexFunc(before, func(b App) bool { return b.Store == a.Store && b.ID == a.ID })
		if i >= 0 && before[i].Version != a.Version {
			out = append(out, fmt.Sprintf("%s (%s → %s)", a.Title, orUnknown(before[i].Version), orUnknown(a.Version)))
		}
	}
	return out
}

func orUnknown(v string) string {
	if v == "" {
		return "?"
	}
	return v
}
