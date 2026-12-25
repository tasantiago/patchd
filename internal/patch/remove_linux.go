package patch

import (
	"context"
	"fmt"
	"os"
	"slices"
	"strings"

	"github.com/tasantiago/patchd/internal/inventory"
	"github.com/tasantiago/patchd/internal/jobs"
	"github.com/tasantiago/patchd/internal/linuxapps"
	"github.com/tasantiago/patchd/internal/platform"
	"github.com/tasantiago/patchd/internal/protocol"
)

const (
	dpkgQueryPath = "/usr/bin/dpkg-query"
	dpkgPath      = "/usr/bin/dpkg"
	rpmPath       = "/usr/bin/rpm"
)

// PackageRemover remove um pacote do Linux (o job desinstalar com o método pacote,
// Inventário › Programas instalados). Só sai o pacote pedido: o agente simula antes e recusa
// se a remoção levaria qualquer outro pacote junto (apt-get -s remove; rpm -e --test), se o
// pacote é essencial, de prioridade required/important ou retido no dpkg, se está em mais de
// uma arquitetura, se a versão instalada não é a do pedido, ou se é parte protegida do
// sistema (jobs.ProtectedLinuxPackage). A remoção é a do dpkg ou do rpm, que se recusam se
// algum pacote instalado depender deste. Sem apagar a configuração (remove, não purge).
// O comando roda numa unidade transitória do systemd, como a instalação (install_linux.go): o
// serviço do agente não escreve em /usr, e o dpkg não fica pela metade se o agente parar.
type PackageRemover struct {
	Run      platform.Runner
	ReadFile func(string) ([]byte, error)
	Stores   linuxapps.Stores // o Snap e o Flatpak (remove_stores_linux.go)
	image    func() string    // imageOnly; nil: não confere (testes)
}

// NewPackageRemover: o removedor com os caminhos de verdade.
func NewPackageRemover(run platform.Runner) *PackageRemover {
	return &PackageRemover{Run: run, ReadFile: os.ReadFile, Stores: linuxapps.Here(run), image: imageOnly}
}

// Remove remove o pacote do job. Erro com jobs.ErrRefused: nada foi removido. O nome passou
// por jobs (nunca começa com "-"): vai sem "--", que nem toda versão do apt aceita.
func (r *PackageRemover) Remove(ctx context.Context, jobID int64, p jobs.UninstallParams) (string, error) {
	store := p.Method == protocol.UninstallSnap || p.Method == protocol.UninstallFlatpak
	if p.Method != protocol.UninstallPackage && !store {
		return "", fmt.Errorf("%w: no Linux o patchd remove pacotes e programas do Snap e do Flatpak (método %q)", jobs.ErrRefused, p.Method)
	}
	if err := p.Validate(); err != nil {
		return "", fmt.Errorf("%w: %w", jobs.ErrRefused, err)
	}
	unit := func(cmd ...string) ([]byte, error) {
		run, args := platform.SystemdRun(append([]string{"--unit=patchd-job-" + fmt.Sprint(jobID) + "-remover", "--wait", "--pipe", "--collect", "--quiet",
			"--setenv=LC_ALL=C", "--setenv=DEBIAN_FRONTEND=noninteractive", "--"}, cmd...)...)
		return r.Run.Run(ctx, run, args...)
	}
	if store {
		return r.removeFromStore(ctx, unit, p)
	}
	manager, _, err := inventory.DetectPackageManager(r.ReadFile)
	if err != nil {
		return "", err
	}
	switch {
	case manager == "dpkg" && p.Key == protocol.SourceDpkg:
		out, err := r.Run.Run(ctx, dpkgQueryPath, "-W", "--showformat="+dpkgRemoveFormat, p.Name)
		states := dpkgStates(string(out))
		if err != nil || len(states) == 0 || len(states) == 1 && states[0].Absent() {
			return "", fmt.Errorf("%w: %s não está instalado (já saiu?)", jobs.ErrRefused, p.Name)
		}
		st := states[0]
		switch {
		case len(states) > 1:
			return "", fmt.Errorf("%w: %s está instalado em mais de uma arquitetura; remova pelo apt, na máquina, a que não serve", jobs.ErrRefused, p.Name)
		case !st.Installed():
			return "", fmt.Errorf("%w: %s está pela metade no dpkg (estado %c): conserte com o apt antes; nada foi removido", jobs.ErrRefused, p.Name, st.Status)
		case st.Want == 'h':
			return "", fmt.Errorf("%w: %s está retido (apt-mark hold): libere antes, se a remoção é para valer", jobs.ErrRefused, p.Name)
		case st.Essential:
			return "", fmt.Errorf("%w: %s é essencial para o sistema (Essential: yes)", jobs.ErrRefused, p.Name)
		case st.Priority == "required" || st.Priority == "important":
			return "", fmt.Errorf("%w: %s tem prioridade %s no sistema", jobs.ErrRefused, p.Name, st.Priority)
		case p.Version != "" && st.Version != p.Version:
			return "", fmt.Errorf("%w: a versão instalada de %s é %s, não a %s do pedido; nada foi removido", jobs.ErrRefused, p.Name, st.Version, p.Version)
		}
		// A simulação diz o que sairia junto, para a mensagem; a remoção de verdade é a do
		// dpkg, que também se recusa se algum pacote instalado depender deste (mesmo que algo
		// tenha sido instalado depois da simulação), em vez do apt-get remove, que levaria junto.
		sim, err := r.Run.Run(ctx, aptGetPath, "-s", "remove", p.Name)
		if err != nil {
			return lastLines(sim, 2), fmt.Errorf("%w: simular a remoção: %w", jobs.ErrRefused, err)
		}
		removes := aptRemovals(sim)
		others := slices.DeleteFunc(slices.Clone(removes), func(n string) bool { return sameName(p.Name, n) })
		switch {
		case len(others) > 0:
			if len(others) > 10 {
				others = append(others[:10], fmt.Sprintf("e mais %d", len(others)-10))
			}
			return "", fmt.Errorf("%w: a remoção levaria junto %s (dependem de %s); nada foi removido", jobs.ErrRefused, strings.Join(others, ", "), p.Name)
		case len(removes) == 0:
			return "", fmt.Errorf("%w: o apt não removeria %s; nada foi removido", jobs.ErrRefused, p.Name)
		}
		out, err = unit(dpkgPath, "--remove", p.Name)
		if err != nil {
			return lastLines(out, 3), fmt.Errorf("dpkg --remove (se o dpkg estava ocupado com outra instalação, peça de novo mais tarde): %w", err)
		}
		return fmt.Sprintf("dpkg: %s removido (a configuração fica)", p.Name), nil
	case (manager == "rpm" || manager == "zypper") && p.Key == protocol.SourceRPM:
		if err := refuseImage(r.image); err != nil {
			return "", err
		}
		out, err := r.Run.Run(ctx, rpmPath, "-q", "--qf", rpmRemoveFormat, p.Name)
		versions := rpmVersions(string(out))
		switch {
		case err != nil || len(versions) == 0:
			return "", fmt.Errorf("%w: %s não está instalado (já saiu?)", jobs.ErrRefused, p.Name)
		case len(versions) > 1:
			return "", fmt.Errorf("%w: %s está instalado em mais de uma arquitetura (%s); remova pelo %s, na máquina, a que não serve", jobs.ErrRefused, p.Name, strings.Join(versions, ", "), map[string]string{"rpm": "dnf", "zypper": "zypper"}[manager])
		case p.Version != "" && versions[0] != p.Version:
			return "", fmt.Errorf("%w: a versão instalada de %s é %s, não a %s do pedido; nada foi removido", jobs.ErrRefused, p.Name, versions[0], p.Version)
		}
		if out, err := r.Run.Run(ctx, rpmPath, "-e", "--test", p.Name); err != nil {
			return lastLines(out, 3), fmt.Errorf("%w: outro pacote depende de %s (rpm -e --test: %w); nada foi removido", jobs.ErrRefused, p.Name, err)
		}
		// O rpm -e também confere as dependências: se algo passou a depender, ele recusa.
		out, err = unit(rpmPath, "-e", p.Name)
		if err != nil {
			return lastLines(out, 2), fmt.Errorf("rpm -e: %w", err)
		}
		return fmt.Sprintf("rpm: %s removido", p.Name), nil
	}
	return "", fmt.Errorf("%w: o pacote veio de %s, e esta máquina usa %q", jobs.ErrRefused, p.Key, manager)
}
