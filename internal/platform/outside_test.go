package platform

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestOutside(t *testing.T) {
	c := outside(Unit{Dir: "/var/lib/patchd/job-7", Env: []string{"HOME=/root"}, Timeout: 90*time.Second + time.Millisecond}, "patchd-fora-1-2", "",
		"/bin/bash", []string{"-c", `for f in *; do echo "${f}" $HOME 100%; done`})
	if c.Name != "/usr/bin/systemd-run" || c.unit != "patchd-fora-1-2" {
		t.Fatalf("%+v", c)
	}
	i := slices.Index(c.Args, "--")
	if i < 0 || !slices.Equal(c.Args[i+1:], []string{"/bin/bash", "-c", `for f in *; do echo "$${f}" $$HOME 100%; done`}) {
		t.Errorf("o comando, com o cifrão protegido: %q", c.Args)
	}
	for _, quer := range []string{"--wait", "--pipe", "--collect", "--quiet", "--unit=patchd-fora-1-2", "--property=WorkingDirectory=/var/lib/patchd/job-7",
		"--property=RuntimeMaxSec=91", "--setenv=HOME=/root"} {
		if !slices.Contains(c.Args[:i], quer) {
			t.Errorf("faltou %q em %q", quer, c.Args[:i])
		}
	}
	if s := strings.Join(outside(Unit{}, "u", "", "/bin/true", nil).Args, " "); strings.Contains(s, "RuntimeMaxSec") || strings.Contains(s, "WorkingDirectory") || !strings.HasSuffix(s, "-- /bin/true") {
		t.Errorf("sem pasta e sem prazo: %s", s)
	}
}

// Fora do serviço (um terminal, o Windows, o macOS), é o próprio programa.
func TestOutsideSemServico(t *testing.T) {
	t.Setenv("PATCHD_SERVICE_MANAGER", "")
	c := Outside(Unit{Dir: "/x"}, "/bin/echo", "$HOME")
	if c.Name != "/bin/echo" || !slices.Equal(c.Args, []string{"$HOME"}) || c.Stop() {
		t.Errorf("%+v", c)
	}
	t.Setenv("PATCHD_SERVICE_MANAGER", "launchd")
	if c := Outside(Unit{}, "/bin/echo"); c.Name != "/bin/echo" {
		t.Errorf("no macOS: %+v", c)
	}
	if _, err := (OutsideRunner{}).Run(context.Background(), "echo"); err == nil || !strings.Contains(err.Error(), "caminho absoluto") {
		t.Errorf("nome relativo: %v", err)
	}
}
