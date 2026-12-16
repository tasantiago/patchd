package patch

import (
	"context"
	"fmt"
	"os"
	"slices"
	"strings"

	"github.com/tasantiago/patchd/internal/inventory"
	"github.com/tasantiago/patchd/internal/jobs"
	"github.com/tasantiago/patchd/internal/platform"
	"github.com/tasantiago/patchd/internal/protocol"
)

const (
	dpkgQueryPath = "/usr/bin/dpkg-query"
	rpmPath       = "/usr/bin/rpm"
)

// PackageRemover remove um pacote do Linux (o job desinstalar com o método pacote,
// Inventário › Programas instalados). Só sai o pacote pedido: o agente simula antes e recusa
// se a remoção levaria qualquer outro pacote junto (apt-get -s remove; rpm -e --test), se o
// pacote é essencial ou de prioridade required/important no dpkg, ou se é parte protegida do
// sistema (jobs.ProtectedLinuxPackage). Remove sem apagar a configuração (remove, não purge).
// O comando roda numa unidade transitória do systemd, como a instalação (install_linux.go): o
// serviço do agente não escreve em /usr, e o dpkg não fica pela metade se o agente parar.
type PackageRemover struct {
	Run      platform.Runner
	ReadFile func(string) ([]byte, error)
}

// NewPackageRemover: o removedor com os caminhos de verdade.
func NewPackageRemover(run platform.Runner) *PackageRemover {
	return &PackageRemover{Run: run, ReadFile: os.ReadFile}
}

// Remove remove o pacote do job. Erro com jobs.ErrRefused: nada foi removido. O nome passou
// por jobs (nunca começa com "-"): vai sem "--", que nem toda versão do apt aceita.
func (r *PackageRemover) Remove(ctx context.Context, jobID int64, p jobs.UninstallParams) (string, error) {
	if p.Method != protocol.UninstallPackage {
		return "", fmt.Errorf("%w: no Linux o patchd remove só pacotes (método %q)", jobs.ErrRefused, p.Method)
	}
	if err := p.Validate(); err != nil {
		return "", fmt.Errorf("%w: %w", jobs.ErrRefused, err)
	}
	manager, _, err := inventory.DetectPackageManager(r.ReadFile)
	if err != nil {
		return "", err
	}
	unit := func(cmd ...string) ([]byte, error) {
		args := append([]string{"--unit=patchd-job-" + fmt.Sprint(jobID) + "-remover", "--wait", "--pipe", "--collect", "--quiet",
			"--setenv=LC_ALL=C", "--setenv=DEBIAN_FRONTEND=noninteractive", "--"}, cmd...)
		return r.Run.Run(ctx, systemdRunPath, args...)
	}
	switch {
	case manager == "dpkg" && p.Key == protocol.SourceDpkg:
		out, err := r.Run.Run(ctx, dpkgQueryPath, "-W", "--showformat=${db:Status-Abbrev}|${Essential}|${Priority}", p.Name)
		installed, essential, priority := dpkgRemoveCheck(string(out))
		switch {
		case err != nil || !installed:
			return "", fmt.Errorf("%w: %s não está instalado (já saiu?)", jobs.ErrRefused, p.Name)
		case essential:
			return "", fmt.Errorf("%w: %s é essencial para o sistema (Essential: yes)", jobs.ErrRefused, p.Name)
		case priority == "required" || priority == "important":
			return "", fmt.Errorf("%w: %s tem prioridade %s no sistema", jobs.ErrRefused, p.Name, priority)
		}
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
		out, err = unit(aptGetPath, "remove", "-y", "-o", "DPkg::Lock::Timeout=300", p.Name)
		if err != nil {
			return lastLines(out, 2), fmt.Errorf("apt-get remove: %w", err)
		}
		return fmt.Sprintf("apt-get: %s removido (a configuração fica)", p.Name), nil
	case manager == "rpm" && p.Key == protocol.SourceRPM:
		if _, err := r.Run.Run(ctx, rpmPath, "-q", p.Name); err != nil {
			return "", fmt.Errorf("%w: %s não está instalado (já saiu?)", jobs.ErrRefused, p.Name)
		}
		if out, err := r.Run.Run(ctx, rpmPath, "-e", "--test", p.Name); err != nil {
			return lastLines(out, 3), fmt.Errorf("%w: outro pacote depende de %s (rpm -e --test: %w); nada foi removido", jobs.ErrRefused, p.Name, err)
		}
		out, err := unit(rpmPath, "-e", p.Name)
		if err != nil {
			return lastLines(out, 2), fmt.Errorf("rpm -e: %w", err)
		}
		return fmt.Sprintf("rpm: %s removido", p.Name), nil
	}
	return "", fmt.Errorf("%w: o pacote veio de %s, e esta máquina usa %q", jobs.ErrRefused, p.Key, manager)
}
