package main

import (
	"os/exec"
	"slices"
	"strings"
	"testing"
)

// Com o SELinux ligado, o systemd não executa um arquivo de /var/lib: quem abre a versão nova é um programa do sistema.
func TestInstaladorDaVersaoNovaPassaPorUmProgramaDoSistema(t *testing.T) {
	a := installerUnit("/var/lib/patchd/update/v1.2.3-patchd-agent-linux-amd64", []string{"-server", "https://patchd.exemplo.local", "-data-dir", "/var/lib/patchd"})
	i := slices.Index(a, "--")
	if i < 0 || !strings.HasPrefix(a[i+1], "/usr/bin/") {
		t.Fatalf("o systemd abriria o arquivo de /var/lib: %q", a)
	}
	if !slices.Equal(a[i+2:], []string{"/var/lib/patchd/update/v1.2.3-patchd-agent-linux-amd64", "install", "-server", "https://patchd.exemplo.local", "-data-dir", "/var/lib/patchd"}) {
		t.Errorf("%q", a[i+2:])
	}
	// O programa do sistema passa adiante o que recebeu.
	if out, err := exec.Command(a[i+1], append([]string{"/bin/echo"}, a[i+3:]...)...).Output(); err != nil || string(out) != "install -server https://patchd.exemplo.local -data-dir /var/lib/patchd\n" { // #nosec G204 -- argumentos deste teste
		t.Errorf("%q %v", out, err)
	}
}
