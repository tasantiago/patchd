package patch

import (
	"context"
	"errors"
	"io/fs"
	"strings"

	"github.com/tasantiago/patchd/internal/inventory"
	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/texto"
)

// Fontes de reinício pendente no Linux.
const (
	rebootRequiredPath     = "/run/reboot-required"
	rebootRequiredPkgsPath = "/run/reboot-required.pkgs"
	bootDir                = "/boot"
	runningKernelPath      = "/proc/sys/kernel/osrelease"
	procStatPath           = "/proc/stat"
	kernelSignalSource     = "kernel em execução × mais novo em /boot"
	dnfSignalSource        = "dnf needs-restarting -r"
	// zypperRebootPath: o arquivo que o "zypper needs-rebooting" confere. Quem o cria é o próprio zypper, quando troca o núcleo ou uma biblioteca
	// central, e ele some no reinício.
	zypperRebootPath = "/run/reboot-needed"
	modulesDir       = "/usr/lib/modules"
)

// Reboot combina o arquivo do Debian/Ubuntu com a comparação de kernels (todas as distribuições).
func (s linuxScanner) Reboot(ctx context.Context) (protocol.RebootStatus, error) {
	st := protocol.RebootStatus{Signals: []protocol.RebootSignal{}}

	// Em container, /boot e /run/reboot-required são os da imagem e o kernel é o do host:
	// nenhum sinal descreve uma máquina. "Não sei" (null) é a resposta honesta (Aula 4.2).
	if s.inContainer != nil {
		if in, why := s.inContainer(); in {
			st.Note = "dentro de container (" + why + "): o reinício pendente seria o do host, que o container não enxerga"
			return st, nil
		}
	}

	// Um arquivo diz isso no Debian, no Ubuntu e no openSUSE: noutras distribuições, a falta dele não diz nada. No RHEL e no Fedora, quem sabe é
	// o dnf.
	switch manager, _, _ := inventory.DetectPackageManager(s.readFile); {
	case manager == "rpm" && s.run != nil:
		st.Signals = append(st.Signals, s.dnfSignal(ctx, &st))
	case manager == "dpkg", manager == "zypper":
		flag := map[string]string{"dpkg": rebootRequiredPath, "zypper": zypperRebootPath}[manager]
		sig := protocol.RebootSignal{Source: flag}
		_, err := s.modTime(flag)
		switch {
		case err == nil:
			sig.Pending = true
			if data, err := s.readFile(rebootRequiredPkgsPath); err == nil && manager == "dpkg" {
				st.Packages = parseRebootRequiredPkgs(data)
			}
		case errors.Is(err, fs.ErrNotExist):
			// Sem o arquivo: nada pediu reinício.
		default:
			sig.Error = err.Error()
		}
		st.Signals = append(st.Signals, sig)
	}

	st.Signals = append(st.Signals, s.kernelSignal(&st))

	if data, err := s.readFile(procStatPath); err == nil {
		if t, err := parseProcStatBtime(data); err == nil {
			st.LastBoot = &t
		}
	}

	st.Pending = rebootDecision(st.Signals)
	return st, nil
}

// dnfSignal pergunta ao dnf se alguma biblioteca ou serviço central (a glibc, o systemd, o dbus) foi trocado depois que o computador ligou.
func (s linuxScanner) dnfSignal(ctx context.Context, st *protocol.RebootStatus) protocol.RebootSignal {
	sig := protocol.RebootSignal{Source: dnfSignalSource}
	args := []string{"-C", "needs-restarting", "-r"}
	if five, err := dnfFive(ctx, s.run); err == nil && five {
		// O 5 abre todos os repositórios, com a lista de arquivos de cada um, que quase nenhum computador tem guardada: com o -C, falharia. O que pede
		// reinício é uma lista dele, e o que está instalado basta para responder.
		args = append([]string{"--disablerepo=*"}, args...)
	}
	out, err := s.run.Run(ctx, dnfPath, args...) // sai com erro quando precisa, e também quando não sabe dizer
	pending, packages, ok := parseNeedsRestarting(string(out))
	switch {
	case ok:
		sig.Pending, st.Packages = pending, packages
	case err != nil:
		sig.Error = texto.Clip(err.Error(), 200) // sem o plugin (dnf-plugins-core), vale o núcleo
	default:
		sig.Error = "o dnf respondeu outra coisa"
	}
	return sig
}

// parseNeedsRestarting lê o "dnf needs-restarting -r", que os dois dnf respondem igual: se é preciso reiniciar, e por causa de quais pacotes. ok
// falso: não é a resposta dele.
func parseNeedsRestarting(text string) (pending bool, packages []string, ok bool) {
	switch {
	case strings.Contains(text, "Reboot should not be necessary"):
		return false, nil, true
	case !strings.Contains(text, "Reboot is required"):
		return false, nil, false
	}
	for _, l := range strings.Split(text, "\n") {
		if name, found := strings.CutPrefix(strings.TrimSpace(l), "* "); found && !strings.Contains(name, " ") {
			packages = append(packages, name)
		}
	}
	return true, packages, true
}

// kernelSignal compara o kernel em execução com o mais novo instalado em /boot.
func (s linuxScanner) kernelSignal(st *protocol.RebootStatus) protocol.RebootSignal {
	sig := protocol.RebootSignal{Source: kernelSignalSource}

	running, err := s.readFile(runningKernelPath)
	if err != nil {
		sig.Error = err.Error()
		return sig
	}
	st.RunningKernel = strings.TrimSpace(string(running))

	names, err := s.listDir(bootDir)
	if err != nil {
		sig.Error = err.Error()
		return sig
	}
	newest, ok := newestKernel(names)
	if !ok { // o systemd-boot guarda o núcleo na partição EFI, e o /boot fica sem nenhum (o Tumbleweed novo)
		dirs, _ := s.listDir(modulesDir)
		var here []string
		for _, d := range dirs {
			if _, err := s.modTime(modulesDir + "/" + d + "/vmlinuz"); err == nil {
				here = append(here, "vmlinuz-"+d)
			}
		}
		newest, ok = newestKernel(here)
	}
	if !ok {
		sig.Error = "nenhum kernel (vmlinuz-*) em /boot"
		return sig
	}
	st.NewestKernel = newest
	sig.Pending = kernelNewer(newest, st.RunningKernel)
	return sig
}
