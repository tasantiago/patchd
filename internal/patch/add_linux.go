package patch

import (
	"context"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"

	"github.com/tasantiago/patchd/internal/inventory"
	"github.com/tasantiago/patchd/internal/jobs"
	"github.com/tasantiago/patchd/internal/linuxapps"
	"github.com/tasantiago/patchd/internal/platform"
	"github.com/tasantiago/patchd/internal/zypper"
)

// ProgramAdder instala um programa (o job instalar) dos repositórios que o computador já tem: o pacote da distribuição e, se ela não o tem,
// o Snap ou o Flatpak. Quem confere a assinatura é o apt, o dnf, o zypper ou a loja, como sempre. Nada sai para o programa entrar: se a instalação
// exigir tirar outro, ela não acontece, e o motivo diz qual. Tudo roda numa unidade transitória do systemd, como as atualizações.
type ProgramAdder struct {
	Run      platform.Runner
	ReadFile func(string) ([]byte, error)
	Stores   linuxapps.Stores
	sick     sickFunc      // nil: não confere (testes)
	image    func() string // imageOnly; nil: não confere (testes)
}

// NewProgramAdder: com os caminhos de verdade. run precisa de prazo longo: um programa grande leva minutos para baixar.
func NewProgramAdder(run platform.Runner) *ProgramAdder {
	return &ProgramAdder{Run: run, ReadFile: os.ReadFile, Stores: linuxapps.Here(run), sick: packageHealth(run), image: imageOnly}
}

// errNotOffered: esta origem não tem o programa. Tenta-se a próxima.
var errNotOffered = errors.New("não tem o programa")

// Add instala o programa. Já instalado, por qualquer origem, é sucesso.
func (a *ProgramAdder) Add(ctx context.Context, jobID int64, p jobs.InstallParams) (string, error) {
	if err := p.Validate(); err != nil {
		return "", fmt.Errorf("%w: %w", jobs.ErrRefused, err)
	}
	manager, _, err := inventory.DetectPackageManager(a.ReadFile)
	if err != nil {
		return "", err
	}
	unit := func(cmd ...string) ([]byte, error) {
		run, args := platform.SystemdRun(append([]string{"--unit=patchd-job-" + fmt.Sprint(jobID) + "-instalar", "--wait", "--pipe", "--collect", "--quiet",
			"--setenv=LC_ALL=C", "--setenv=DEBIAN_FRONTEND=noninteractive", "--"}, cmd...)...)
		return a.Run.Run(ctx, run, args...)
	}
	apps, _ := a.Stores.Apps(ctx)
	for _, s := range apps {
		if s.Store == "Snap" && s.ID == p.Snap || s.Store == "Flatpak" && s.ID == p.Flatpak {
			return fmt.Sprintf("%s já estava instalado, pelo %s (%s)", p.Name, s.Store, s.Version), nil
		}
	}
	type way struct {
		name string
		do   func() (string, error)
	}
	var ways []way
	if list := p.For(manager); len(list) > 0 {
		switch manager {
		case "dpkg":
			ways = append(ways, way{"os repositórios do apt", func() (string, error) { return a.addApt(ctx, unit, p.Name, list) }})
		case "rpm":
			ways = append(ways, way{"os repositórios do dnf", func() (string, error) { return a.addDnf(ctx, unit, p.Name, list) }})
		case "zypper":
			ways = append(ways, way{"os repositórios do zypper", func() (string, error) { return a.addZypper(ctx, unit, p.Name, list) }})
		}
	}
	if p.Snap != "" && a.Stores.Snapd.Present() {
		ways = append(ways, way{"a loja do Snap", func() (string, error) { return a.addSnap(ctx, unit, p) }})
	}
	if p.Flatpak != "" && a.Stores.HasFlatpak() {
		ways = append(ways, way{"o Flatpak", func() (string, error) { return a.addFlatpak(ctx, unit, p) }})
	}
	if len(ways) == 0 {
		return "", fmt.Errorf("%w: a lista não diz como instalar %s neste Linux", jobs.ErrRefused, p.Name)
	}
	var tried []string
	for _, w := range ways {
		text, err := w.do()
		if !errors.Is(err, errNotOffered) {
			return text, err
		}
		tried = append(tried, w.name+" ("+strings.TrimPrefix(err.Error(), errNotOffered.Error()+": ")+")")
	}
	return "", fmt.Errorf("%s não está em nenhum repositório deste computador: %s", p.Name, strings.Join(tried, "; "))
}

// addApt instala pelo apt.
func (a *ProgramAdder) addApt(ctx context.Context, unit func(...string) ([]byte, error), name string, list []string) (string, error) {
	var stale error
	if _, err := unit(aptGetPath, "update", "-o", "DPkg::Lock::Timeout=300"); err != nil {
		stale = notRefreshed(err) // com as listas de antes ainda dá para achar o programa
	}
	all := splitAll(list)
	out, err := a.Run.Run(ctx, aptCachePath, append([]string{"policy"}, all...)...)
	if err != nil {
		return "", fmt.Errorf("procurar o programa: %w", err)
	}
	offered := aptCandidates(string(out))
	want, missing := choose(list, func(n string) bool { return offered[n] })
	if len(missing) > 0 {
		return "", notOffered(missing, stale)
	}
	if v := a.dpkgInstalled(ctx, want); len(v) == len(want) {
		return fmt.Sprintf("%s já estava instalado (%s)", name, strings.Join(v, ", ")), nil
	}
	options := []string{"-o", "DPkg::Lock::Timeout=300", "-o", "Dpkg::Options::=--force-confdef", "-o", "Dpkg::Options::=--force-confold"}
	sim, err := a.Run.Run(ctx, aptGetPath, append([]string{"-s", "install"}, want...)...)
	if err != nil {
		return "", a.sick.with(ctx, "dpkg", fmt.Errorf("o apt não consegue instalar %s: %w", name, err))
	}
	if out := aptRemovals(sim); len(out) > 0 {
		return "", removalNeeded(name, out)
	}
	extra := strings.Count("\n"+string(sim), "\nInst ")
	// --no-remove: se algo mudou desde a simulação, o apt para em vez de tirar um programa.
	out, err = unit(append(append([]string{aptGetPath, "install", "-y", "--no-remove"}, options...), want...)...)
	if err != nil && strings.Contains(err.Error(), "Could not get lock") {
		return "", fmt.Errorf("%w: outra instalação está em andamento neste computador há mais de 5 minutos", jobs.ErrRetry)
	}
	v := a.dpkgInstalled(ctx, want)
	switch {
	case err != nil && len(v) == len(want): // o programa entrou; o erro é de outro pacote, que já estava pela metade
		text := added(name, "apt", v, extra, stale)
		if a.sick != nil {
			if s := a.sick(ctx, "dpkg"); s != "" {
				text += "; atenção: " + s
			}
		}
		return text, nil
	case err != nil:
		return lastLines(out, 2), a.sick.with(ctx, "dpkg", fmt.Errorf("apt-get: %w", err))
	case len(v) != len(want):
		return lastLines(out, 2), fmt.Errorf("o apt terminou, mas %s não ficou instalado", name)
	}
	return added(name, "apt", v, extra, stale), nil
}

// addDnf instala pelo dnf, que nunca tira um pacote sem --allowerasing.
func (a *ProgramAdder) addDnf(ctx context.Context, unit func(...string) ([]byte, error), name string, list []string) (string, error) {
	out, skip, stale, err := skipDead(func(args ...string) ([]byte, error) { return unit(append([]string{dnfPath}, args...)...) }, "makecache", "--refresh")
	if err != nil {
		return lastLines(out, 2), fmt.Errorf("atualizar as listas do dnf: %w", err)
	}
	// O instalado também conta como oferecido: o repositório dele pode ter saído.
	all := splitAll(list)
	found, err := a.Run.Run(ctx, dnfPath, append(append(slices.Clone(skip), "-q", "repoquery", "--qf", "%{name}\n"), all...)...)
	if err != nil {
		return "", fmt.Errorf("procurar o programa: %w", err)
	}
	offered := map[string]bool{}
	for _, n := range strings.Fields(string(found)) {
		offered[n] = true
	}
	want, missing := choose(list, func(n string) bool { return offered[n] || len(a.rpmInstalled(ctx, []string{n})) > 0 })
	if len(missing) > 0 {
		return "", notOffered(missing, stale)
	}
	if v := a.rpmInstalled(ctx, want); len(v) == len(want) {
		return fmt.Sprintf("%s já estava instalado (%s)", name, strings.Join(v, ", ")), nil
	}
	before := a.rpmCount(ctx)
	out, err = unit(append(append(append([]string{dnfPath}, skip...), "install", "-y"), want...)...)
	if err != nil {
		return lastLines(out, 3), a.sick.with(ctx, "rpm", fmt.Errorf("dnf: %w", err))
	}
	v := a.rpmInstalled(ctx, want)
	if len(v) != len(want) {
		return lastLines(out, 2), fmt.Errorf("o dnf terminou, mas %s não ficou instalado", name)
	}
	return added(name, "dnf", v, a.rpmCount(ctx)-before, stale), nil
}

// addZypper instala pelo zypper. Se for preciso tirar outro programa, ele não escolhe por ninguém: para, e diz qual.
func (a *ProgramAdder) addZypper(ctx context.Context, unit func(...string) ([]byte, error), name string, list []string) (string, error) {
	zypper.AskPackageKit(ctx, a.Run)
	stale, err := zypper.Refresh(unit)
	if err != nil {
		return "", err
	}
	all := splitAll(list)
	found, err := zypper.Query(ctx, a.Run, append([]string{"search", "--match-exact", "--type", "package"}, all...)...)
	if err != nil {
		return "", fmt.Errorf("procurar o programa: %w", err)
	}
	offered := map[string]bool{}
	for _, f := range found.Found {
		offered[f.Name] = true
	}
	want, missing := choose(list, func(n string) bool { return offered[n] || len(a.rpmInstalled(ctx, []string{n})) > 0 })
	if len(missing) > 0 {
		return "", notOffered(missing, stale)
	}
	if v := a.rpmInstalled(ctx, want); len(v) == len(want) {
		return fmt.Sprintf("%s já estava instalado (%s)", name, strings.Join(v, ", ")), nil
	}
	if err := refuseImage(a.image); err != nil {
		return "", err
	}
	before := a.rpmCount(ctx)
	out, err := unit(append([]string{zypper.Env}, zypper.Args(append([]string{"--no-refresh", "install", "--auto-agree-with-licenses"}, want...)...)...)...)
	note, err := zypper.Outcome(string(out), err)
	if err != nil {
		return lastLines(out, 3), a.sick.with(ctx, "zypper", err)
	}
	v := a.rpmInstalled(ctx, want)
	if len(v) != len(want) {
		return lastLines(out, 3), fmt.Errorf("o zypper terminou, mas %s não ficou instalado", name)
	}
	text := added(name, "zypper", v, a.rpmCount(ctx)-before, stale)
	if note != "" {
		text += "; atenção: " + note
	}
	return text, nil
}

// addSnap instala pela loja do Snap.
func (a *ProgramAdder) addSnap(ctx context.Context, unit func(...string) ([]byte, error), p jobs.InstallParams) (string, error) {
	cmd := []string{linuxapps.SnapPath, "install", p.Snap}
	if p.Classic {
		cmd = append(cmd, "--classic")
	}
	out, err := unit(cmd...)
	switch {
	case err != nil && strings.Contains(err.Error(), "\""+p.Snap+"\" not found"):
		return "", fmt.Errorf("%w: sem %s", errNotOffered, p.Snap)
	case err != nil && strings.Contains(err.Error(), "--classic"):
		return "", fmt.Errorf("%w: %s só roda sem o isolamento do Snap; quem cuida da lista precisa marcar a instalação clássica", jobs.ErrRefused, p.Name)
	case err != nil:
		return lastLines(out, 2), fmt.Errorf("a loja do Snap: %w", err)
	}
	return a.confirmStore(ctx, "Snap", p.Snap, p.Name)
}

// addFlatpak instala pelo primeiro repositório do Flatpak que tem o programa.
func (a *ProgramAdder) addFlatpak(ctx context.Context, unit func(...string) ([]byte, error), p jobs.InstallParams) (string, error) {
	out, err := a.Run.Run(ctx, linuxapps.FlatpakPath, "remotes", "--system", "--columns=name")
	if err != nil {
		return "", fmt.Errorf("o Flatpak: %w", err)
	}
	for _, remote := range strings.Fields(string(out)) {
		if !flatpakRemote(remote) {
			continue
		}
		out, err := unit(linuxapps.FlatpakPath, "install", "--system", "-y", "--noninteractive", remote, p.Flatpak)
		switch {
		case err != nil && strings.Contains(err.Error(), "Nothing matches "):
			continue
		case err != nil:
			return lastLines(out, 2), fmt.Errorf("o Flatpak: %w", err)
		}
		return a.confirmStore(ctx, "Flatpak", p.Flatpak, p.Name)
	}
	return "", fmt.Errorf("%w: sem %s", errNotOffered, p.Flatpak)
}

func (a *ProgramAdder) confirmStore(ctx context.Context, store, id, name string) (string, error) {
	apps, errs := a.Stores.Apps(ctx)
	for _, s := range apps {
		if s.Store == store && s.ID == id {
			return fmt.Sprintf("%s %s instalado pelo %s", name, s.Version, store), nil
		}
	}
	return "", errors.Join(append([]error{fmt.Errorf("o %s terminou, mas %s não ficou instalado", store, name)}, errs...)...)
}

// dpkgInstalled: "vlc 3.0.20-3build6" de cada pacote que está instalado por inteiro.
func (a *ProgramAdder) dpkgInstalled(ctx context.Context, names []string) []string {
	var out []string
	for _, n := range names {
		b, err := a.Run.Run(ctx, dpkgQueryPath, "-W", "--showformat="+dpkgRemoveFormat, n)
		if st := dpkgStates(string(b)); err == nil && len(st) > 0 && st[0].Installed() {
			out = append(out, n+" "+st[0].Version)
		}
	}
	return out
}

func (a *ProgramAdder) rpmInstalled(ctx context.Context, names []string) []string {
	var out []string
	for _, n := range names {
		b, err := a.Run.Run(ctx, rpmPath, "-q", "--qf", rpmRemoveFormat, n)
		if v := rpmVersions(string(b)); err == nil && len(v) > 0 {
			out = append(out, n+" "+v[len(v)-1])
		}
	}
	return out
}

// rpmCount: quantos pacotes há. A chave de um repositório, que o rpm guarda como se fosse um pacote na primeira instalação, não conta.
func (a *ProgramAdder) rpmCount(ctx context.Context) int {
	b, _ := a.Run.Run(ctx, rpmPath, "-qa", "--qf", "%{NAME}\n")
	n := 0
	for _, name := range strings.Fields(string(b)) {
		if name != "gpg-pubkey" {
			n++
		}
	}
	return n
}

func notOffered(missing []string, stale error) error {
	if stale != nil {
		return fmt.Errorf("%w: sem %s; %w", errNotOffered, strings.Join(missing, ", "), stale)
	}
	return fmt.Errorf("%w: sem %s", errNotOffered, strings.Join(missing, ", "))
}

func added(name, tool string, versions []string, packages int, stale error) string {
	s := fmt.Sprintf("%s instalado pelo %s: %s", name, tool, strings.Join(versions, ", "))
	if more := packages - len(versions); more > 0 {
		s += fmt.Sprintf(", com mais %d pacote(s) de que ele precisa", more)
	}
	if stale != nil {
		s += "; atenção: " + stale.Error()
	}
	return s
}

func removalNeeded(name string, out []string) error {
	n := len(out)
	if n > 8 {
		out = append(out[:8:8], fmt.Sprintf("e mais %d", n-8))
	}
	return fmt.Errorf("%w: para instalar %s, o apt quer tirar %s; nada foi instalado. Decida com quem usa o computador e, se for isso, instale pelo terminal",
		jobs.ErrRefused, name, strings.Join(out, ", "))
}
