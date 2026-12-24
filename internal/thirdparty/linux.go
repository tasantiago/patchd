package thirdparty

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/tasantiago/patchd/internal/jobs"
	"github.com/tasantiago/patchd/internal/protocol"
)

// Os programas que a TI instala nos computadores com Linux (docs/linux.md, "Instalar um programa"). A regra diz só com que nome cada um se
// instala em cada família; a versão é a da distribuição, e chega às máquinas com as atualizações dela. Por isso não há o que aprovar nem
// o que comparar: a regra do Linux não entra na avaliação do parque.

// compileLinux confere a regra de um programa do Linux.
func (a *App) compileLinux() error {
	switch {
	case !customIDPattern.MatchString(a.ID):
		return fmt.Errorf("id %q: minúsculas, números e hífen", a.ID)
	case strings.TrimSpace(a.Name) == "" || utf8.RuneCountInString(a.Name) > 80 || strings.ContainsFunc(a.Name, unicode.IsControl):
		return errors.New("name: o nome do programa, até 80 caracteres")
	case a.Install == nil || a.Install.Linux == nil:
		return errors.New("no Linux, a regra leva install.linux: com que nome o programa se instala")
	case a.Category != CategoryOSVendor:
		return errors.New("no Linux, a categoria é os-vendor: as correções vêm com as da distribuição")
	case a.Match != "" || a.Publisher != "" || a.VersionFrom != "" || a.VersionMatch != "" || a.Arch != "" || a.Source != nil || a.Check != nil || a.MinVersion != "" ||
		a.Lifecycle != "" || a.Shortcut != nil:
		return errors.New("no Linux, a regra leva só id, name, category, note e install.linux")
	}
	in := *a.Install
	in.Linux = nil
	if !emptyInstall(in) {
		return errors.New("no Linux, install leva só linux")
	}
	return a.Install.Linux.Validate()
}

// emptyInstall: nada dos outros sistemas.
func emptyInstall(in Install) bool {
	return in.Winget == "" && in.Installomator == "" && in.Type == "" && in.Signer == "" && in.UnsignedReason == "" && len(in.Processes) == 0 && in.Arguments == "" &&
		in.Regularize == "" && !in.UninstallFirst && !in.Upload && in.Chocolatey == "" && !in.Vendor && !in.TryOpen && !in.PerUser && !in.NoVersion
}

// ForLinux: a regra de um programa dos repositórios do Linux.
func (a App) ForLinux() bool { return a.OS == "linux" && a.Install != nil && a.Install.Linux != nil }

// InstalledOn acha o programa no inventário de um Linux.
func (a App) InstalledOn(sw []protocol.Software) (protocol.Software, bool) {
	if !a.ForLinux() {
		return protocol.Software{}, false
	}
	i := slices.IndexFunc(sw, func(s protocol.Software) bool { return s.Scope != "user" && a.Install.Linux.Has(s) })
	if i < 0 {
		return protocol.Software{}, false
	}
	return sw[i], true
}

// LinuxApps: os programas do Linux deste manifesto, por nome.
func (m Manifest) LinuxApps() []App {
	out := slices.DeleteFunc(m.For("linux"), func(a App) bool { return !a.ForLinux() })
	slices.SortFunc(out, func(x, y App) int { return strings.Compare(strings.ToLower(x.Name), strings.ToLower(y.Name)) })
	return out
}

// BuildLinux monta e confere a regra de um programa incluído pelo painel.
func BuildLinux(name string, l jobs.LinuxPackages) (App, error) {
	if err := oneLine("o nome", name, 80, true); err != nil {
		return App{}, err
	}
	id := CustomID(name)
	if !customIDPattern.MatchString(id) {
		return App{}, errors.New("o nome não dá um identificador válido: use letras e números")
	}
	m, err := ParseCustom([]App{{ID: id, OS: "linux", Name: name, Category: CategoryOSVendor, Install: &Install{Linux: &l}}})
	if err != nil {
		return App{}, err
	}
	return m.Apps[0], nil
}
