package main

import (
	"errors"
	"os"
)

const envPath = "/usr/bin/env"

// startInstaller roda o install da versão nova numa unidade transitória do systemd. Um
// processo filho comum não serviria: ao parar o serviço, o systemd encerra todo o cgroup
// dele, inclusive o instalador que pediu a parada. A unidade transitória também fica fora
// do ProtectSystem=full do serviço, e pode gravar em /usr/local/sbin e /etc/systemd.
// A saída fica no journal: journalctl -u patchd-agent-update.
func startInstaller(bin string, args []string, dataDir string) error {
	systemdRun := ""
	for _, p := range []string{"/usr/bin/systemd-run", "/bin/systemd-run"} {
		if _, err := os.Stat(p); err == nil {
			systemdRun = p
			break
		}
	}
	if systemdRun == "" {
		return errors.New("systemd-run não encontrado")
	}
	return runTool(systemdRun, installerUnit(bin, args)...)
}

// installerUnit: quem abre a versão nova é o env do sistema, e não o próprio systemd. Com o SELinux ligado (RHEL, Rocky, Alma, Fedora), o systemd não pode
// executar um arquivo de /var/lib, onde ela é baixada: a unidade morria com "Permission denied", o systemd-run dizia que tudo ia bem, e o agente ficava
// na versão antiga para sempre.
func installerUnit(bin string, args []string) []string {
	return append([]string{"--unit=" + serviceName + "-update", "--collect", "--quiet", "--", envPath, bin, "install"}, args...)
}
