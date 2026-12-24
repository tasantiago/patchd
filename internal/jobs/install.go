package jobs

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/tasantiago/patchd/internal/linuxapps"
	"github.com/tasantiago/patchd/internal/protocol"
)

// TypeInstall (docs/linux.md, "Instalar um programa"): o agente do Linux instala um programa dos repositórios que o computador já tem: o apt,
// o dnf ou o zypper da distribuição, o Snap ou o Flatpak. O job leva só nomes de pacote; nenhum arquivo vem do servidor, nenhum repositório novo
// entra, e nada sai para o programa entrar. Só vai a agentes que anunciam protocol.CapabilityLinuxInstall.
const TypeInstall = "instalar"

// LinuxPackages diz com que nome um programa se instala em cada família do Linux. O agente usa a primeira forma que o computador tem, nesta
// ordem. Em Apt, Dnf e Zypper, todos os itens são instalados, e cada um pode ter alternativas ("firefox-esr|firefox"): vale a primeira que os
// repositórios têm.
type LinuxPackages struct {
	Apt     []string `json:"apt,omitempty"`
	Dnf     []string `json:"dnf,omitempty"`
	Zypper  []string `json:"zypper,omitempty"` // o openSUSE e o SUSE; vazio: os mesmos nomes do dnf
	Snap    string   `json:"snap,omitempty"`
	Classic bool     `json:"classic,omitempty"` // o Snap que só roda sem o isolamento (o VS Code)
	Flatpak string   `json:"flatpak,omitempty"` // org.videolan.VLC
}

const (
	maxInstallPackages     = 16
	maxInstallAlternatives = 4
)

// Alternatives separa as alternativas de um item.
func Alternatives(item string) []string { return strings.Split(item, "|") }

// Validate confere os nomes.
func (l LinuxPackages) Validate() error {
	if len(l.Apt)+len(l.Dnf)+len(l.Zypper) == 0 && l.Snap == "" && l.Flatpak == "" {
		return errors.New("diga o nome do programa em pelo menos uma forma: apt, dnf, zypper, Snap ou Flatpak")
	}
	for _, f := range []struct {
		name string
		list []string
	}{{"apt", l.Apt}, {"dnf", l.Dnf}, {"zypper", l.Zypper}} {
		if len(f.list) > maxInstallPackages {
			return fmt.Errorf("%s: no máximo %d pacotes", f.name, maxInstallPackages)
		}
		for i, item := range f.list {
			alt := Alternatives(item)
			if len(alt) > maxInstallAlternatives {
				return fmt.Errorf("%s: no máximo %d alternativas para um pacote", f.name, maxInstallAlternatives)
			}
			for _, n := range alt {
				if !ValidPackage(n) {
					return fmt.Errorf("%s: nome de pacote inválido %q", f.name, n)
				}
			}
			if slices.Contains(f.list[:i], item) {
				return fmt.Errorf("%s: pacote repetido %q", f.name, item)
			}
		}
	}
	switch {
	case l.Snap != "" && !ValidSnap(l.Snap):
		return fmt.Errorf("nome inválido no Snap: %q", l.Snap)
	case l.Classic && l.Snap == "":
		return errors.New("a instalação clássica é do Snap")
	case l.Flatpak != "" && !linuxapps.ValidFlatpakID(l.Flatpak):
		return fmt.Errorf("nome inválido no Flatpak: %q (é como org.videolan.VLC)", l.Flatpak)
	}
	return nil
}

// ValidPackage confere o nome de um pacote do apt, do dnf ou do zypper.
func ValidPackage(name string) bool { return packageName.MatchString(name) }

// For: a forma do programa na distribuição de quem usa este gerenciador (dpkg, rpm ou zypper, como em inventory.DetectPackageManager).
func (l LinuxPackages) For(manager string) []string {
	switch {
	case manager == "dpkg":
		return l.Apt
	case manager == "zypper" && len(l.Zypper) > 0:
		return l.Zypper
	case manager == "rpm", manager == "zypper":
		return l.Dnf
	}
	return nil
}

// To: a forma que vai no job de um computador com estas origens. Os nomes do SUSE vão no lugar dos do dnf: é uma lista de pacotes do rpm do mesmo jeito,
// e o agente recusa o campo que não conhece.
func (l LinuxPackages) To(o LinuxSources) LinuxPackages {
	if o.Manager == "zypper" {
		l.Dnf = l.For(o.Manager)
	}
	l.Zypper = nil
	return l
}

// LinuxSources: de onde um computador instala programas.
type LinuxSources struct {
	Manager       string // o gerenciador: dpkg, rpm ou zypper
	Snap, Flatpak bool
}

// Tool: o programa que instala os pacotes da distribuição, para as telas (apt, dnf ou zypper).
func (o LinuxSources) Tool() string {
	return map[string]string{"dpkg": "apt", "rpm": "dnf", "zypper": "zypper"}[o.Manager]
}

// SourcesOf descobre as origens de um computador pelo inventário. A loja pode estar lá sem nenhum programa ainda: vale o pacote dela.
func SourcesOf(sw []protocol.Software) (o LinuxSources) {
	for _, s := range sw {
		switch store, _ := s.Store(); {
		case store == "Snap":
			o.Snap = true
		case store == "Flatpak":
			o.Flatpak = true
		case s.Source == protocol.SourceDpkg:
			o.Manager = "dpkg"
		case s.Source == protocol.SourceRPM:
			if o.Manager != "zypper" {
				o.Manager = "rpm"
			}
			if s.Name == "zypper" && strings.Contains(strings.ToLower(s.Publisher), "suse") { // o Fedora também o oferece, e lá quem manda é o dnf
				o.Manager = "zypper"
			}
		default:
			continue
		}
		o.Snap, o.Flatpak = o.Snap || s.Name == "snapd", o.Flatpak || s.Name == "flatpak"
	}
	return o
}

// From diz se há por onde instalar o programa num computador com estas origens.
func (l LinuxPackages) From(o LinuxSources) bool {
	return len(l.For(o.Manager)) > 0 || l.Snap != "" && o.Snap || l.Flatpak != "" && o.Flatpak
}

// Has diz se a entrada do inventário é o programa, por qualquer das formas.
func (l LinuxPackages) Has(s protocol.Software) bool {
	switch store, id := s.Store(); store {
	case "Snap":
		return id == l.Snap
	case "Flatpak":
		return id == l.Flatpak
	}
	// O primeiro pacote é o programa; os outros vêm junto (o idioma, um plugin).
	first := func(list []string) bool { return len(list) > 0 && slices.Contains(Alternatives(list[0]), s.Name) }
	switch s.Source {
	case protocol.SourceDpkg:
		return first(l.Apt)
	case protocol.SourceRPM: // uma entrada só não diz se o computador é um Fedora ou um openSUSE
		return first(l.Dnf) || first(l.Zypper)
	}
	return false
}

// Complete diz se tudo o que o programa instala já está no computador: o de uma loja, ou todos os pacotes da lista.
func (l LinuxPackages) Complete(sw []protocol.Software) bool {
	have := map[string]bool{}
	for _, s := range sw {
		if s.Scope == "user" {
			continue
		}
		switch store, id := s.Store(); {
		case store == "Snap" && id == l.Snap, store == "Flatpak" && id == l.Flatpak:
			return true
		case s.Source == protocol.SourceDpkg, s.Source == protocol.SourceRPM:
			have[s.Name] = true
		}
	}
	list := l.For(SourcesOf(sw).Manager)
	return len(list) > 0 && !slices.ContainsFunc(list, func(item string) bool {
		return !slices.ContainsFunc(Alternatives(item), func(n string) bool { return have[n] })
	})
}

// InstallParams: o programa a instalar.
type InstallParams struct {
	App  string `json:"app,omitempty"` // o da lista da TI (thirdparty); vazio: um pacote pedido pelo nome
	Name string `json:"name"`          // para as telas: "VLC"
	LinuxPackages
}

// Validate confere os parâmetros.
func (p InstallParams) Validate() error {
	switch {
	case p.App != "" && !appID.MatchString(p.App):
		return fmt.Errorf("programa %q inválido", p.App)
	case strings.TrimSpace(p.Name) == "" || utf8.RuneCountInString(p.Name) > 100 || strings.ContainsFunc(p.Name, unicode.IsControl):
		return errors.New("o programa a instalar precisa de um nome, de até 100 caracteres")
	}
	return p.LinuxPackages.Validate()
}

// ParseInstallParams lê e confere os parâmetros.
func ParseInstallParams(raw json.RawMessage) (InstallParams, error) {
	var p InstallParams
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&p); err != nil {
		return p, fmt.Errorf("parâmetros da instalação ilegíveis: %w", err)
	}
	return p, p.Validate()
}
