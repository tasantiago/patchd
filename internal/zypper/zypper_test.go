package zypper

import (
	"context"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/tasantiago/patchd/internal/jobs"
)

// As respostas são as de um openSUSE Leap 15.6 e de um 16.0 de verdade (24/12/2026).

func arquivo(t *testing.T, nome string) string {
	t.Helper()
	b, err := os.ReadFile("testdata/" + nome)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// saiu: um comando que terminou com este código, como o erro do os/exec.
type saiu int

func (s saiu) Error() string { return fmt.Sprintf("exit status %d", int(s)) }
func (s saiu) ExitCode() int { return int(s) }

type comando struct {
	saida string
	err   error
	fez   []string
}

func (c *comando) Run(_ context.Context, name string, args ...string) ([]byte, error) {
	c.fez = append(c.fez, strings.Join(append([]string{name}, args...), " "))
	return []byte(c.saida), c.err
}

func TestConsulta(t *testing.T) {
	c := &comando{saida: arquivo(t, "busca.xml")}
	r, err := Query(t.Context(), c, "search", "curl")
	if err != nil || len(r.Found) == 0 || r.Found[0].Name != "curl" {
		t.Fatalf("%+v %v", r.Found, err)
	}
	if c.fez[0] != "/usr/bin/env ZYPP_LOCK_TIMEOUT=330 /usr/bin/zypper --non-interactive --quiet --xmlout --no-refresh search curl" {
		t.Errorf("comando: %q", c.fez)
	}
	const nada = "<?xml version='1.0'?>\n<stream>\n<message type=\"info\">No matching items found.</message>\n</stream>\n"
	if r, err := Query(t.Context(), &comando{saida: nada, err: saiu(NotFound)}, "search", "x"); err != nil || len(r.Found) != 0 {
		t.Errorf("não achar não é falha: %+v %v", r, err)
	}

	morto := arquivo(t, "repositorio-morto.xml")
	if _, err := Query(t.Context(), &comando{saida: morto, err: saiu(RepoSkipped)}, "list-updates"); err != nil {
		t.Errorf("um repositório de fora que não respondeu não estraga a lista dos outros: %v", err)
	}
	daCasa := strings.ReplaceAll(morto, "morto|http://repo.exemplo.invalid/programa", "repo-sle-update|http://espelho.exemplo.local/leap/15.6/sle/")
	if _, err := Query(t.Context(), &comando{saida: daCasa, err: saiu(RepoSkipped)}, "list-updates"); err == nil || !strings.Contains(err.Error(), "repo-sle-update: Could not resolve host: repo.exemplo.invalid") {
		t.Errorf("sem o repositório da distribuição, \"nada falta\" seria mentira: %v", err)
	}

	const travado = "<?xml version='1.0'?>\n<stream>\n<message type=\"error\">System management is locked by the application with pid 4255 (packagekitd).\nClose this application before trying again.</message>\n</stream>\n"
	if _, err := Query(t.Context(), &comando{saida: travado, err: saiu(Locked)}, "list-updates"); !errors.Is(err, jobs.ErrRetry) || !strings.Contains(err.Error(), "packagekitd (processo 4255)") {
		t.Errorf("travado: %v", err)
	}
	for nome, c := range map[string]*comando{
		"não abriu":      {err: errors.New("no such file")},
		"não respondeu":  {},
		"cortado":        {saida: "<?xml version='1.0'?>\n<stream>\n<update-status>"},
		"erro do zypper": {saida: "<stream><message type=\"error\">Target initialization failed:\nRPM failed</message></stream>", err: saiu(4)},
		"erro sem texto": {saida: "<stream></stream>", err: saiu(4)},
	} {
		if _, err := Query(t.Context(), c, "list-updates"); err == nil {
			t.Errorf("%s: passou", nome)
		} else if nome == "erro do zypper" && err.Error() != "Target initialization failed: RPM failed" {
			t.Errorf("%s: %q", nome, err)
		}
	}
}

func TestRepositorioDaDistribuicao(t *testing.T) {
	for _, c := range []struct {
		r    Repo
		quer bool
	}{
		{Repo{"repo-oss", "http://download.opensuse.org/distribution/leap/15.6/repo/oss/"}, true},
		{Repo{"repo-sle-update", "http://espelho.exemplo.local/sle/"}, true},
		{Repo{"openSUSE:repo-oss", "http://cdn.opensuse.org/distribution/leap/16.0/repo/oss/x86_64"}, true},
		{Repo{"correcoes", "http://download.opensuse.org/update/leap/15.6/oss/"}, true},
		{Repo{"SUSE_Linux_Enterprise_Server_x86_64:SLE-Module-Basesystem15-SP6-Updates", "https://updates.suse.com/SUSE/Updates/x"}, true},
		{Repo{"repo-openh264", "http://codecs.opensuse.org/openh264/openSUSE_Leap/"}, false},
		{Repo{"repo-oss-debug", "http://download.opensuse.org/debug/distribution/leap/15.6/repo/oss/"}, true}, // na dúvida, conta
		{Repo{"packman", "https://ftp.gwdg.de/pub/linux/misc/packman/suse/openSUSE_Leap_15.6/"}, false},
		{Repo{"home_fulano", "http://download.opensuse.org/repositories/home:/fulano/15.6/"}, false},
		{Repo{"google-chrome", "https://dl.google.com/linux/chrome/rpm/stable/x86_64"}, false},
	} {
		if got := c.r.Distro(); got != c.quer {
			t.Errorf("%+v: %v", c.r, got)
		}
	}
}

func TestRenovarAsListas(t *testing.T) {
	c := &comando{saida: "<stream></stream>"}
	run := func(cmd ...string) ([]byte, error) { return c.Run(t.Context(), cmd[0], cmd[1:]...) }
	if dead, err := Refresh(run); dead != nil || err != nil || c.fez[0] != "/usr/bin/env ZYPP_LOCK_TIMEOUT=330 /usr/bin/zypper --non-interactive --quiet --xmlout refresh" {
		t.Errorf("%v %v %q", dead, err, c.fez)
	}
	c = &comando{saida: arquivo(t, "repositorio-morto.xml"), err: saiu(4)}
	dead, err := Refresh(run)
	if err != nil || dead == nil || !strings.HasSuffix(dead.Error(), "o que saiu agora: morto: Could not resolve host: repo.exemplo.invalid") {
		t.Errorf("%v %v", dead, err)
	}
	// A assinatura que não confere não traz o "Error message" do download.
	c = &comando{saida: "<stream><message type=\"error\">Repository &apos;programa&apos; is invalid.\n[programa|https://pacotes.exemplo.local/rpm] Valid metadata not found at specified URL\nHistory:\n - Signature verification failed for repomd.xml\n\nPlease check if the URIs defined for this repository are pointing to a valid repository.\n</message></stream>", err: saiu(4)}
	if dead, _ := Refresh(run); dead == nil || !strings.HasSuffix(dead.Error(), "programa: Signature verification failed for repomd.xml") {
		t.Errorf("%v", dead)
	}
	c = &comando{err: errors.New("/usr/bin/env: exit status 127 (stderr: env: '/usr/bin/zypper': No such file or directory)")}
	if dead, err := Refresh(run); err != nil || dead == nil || !strings.Contains(dead.Error(), "No such file") {
		t.Errorf("%v %v", dead, err)
	}
	c = &comando{saida: "<stream></stream>", err: saiu(NoRepos)}
	if dead, err := Refresh(run); err != nil || dead == nil || !strings.Contains(dead.Error(), "nenhum repositório está ligado neste computador") || strings.Contains(dead.Error(), "exit status") {
		t.Errorf("%v %v", dead, err)
	}
	c = &comando{err: saiu(Locked)}
	if _, err := Refresh(run); !errors.Is(err, jobs.ErrRetry) {
		t.Errorf("travado: %v", err)
	}
}

const (
	conflito156 = `Loading repository data...
Reading installed packages...
Resolving package dependencies...

Problem: 1: the installed postfix-3.8.4-150600.3.3.1.x86_64 conflicts with 'exim' provided by the to be installed exim-4.98.2-bp156.5.1.x86_64
 Solution 1: deinstallation of postfix-3.8.4-150600.3.3.1.x86_64
 Solution 2: do not install exim-4.98.2-bp156.5.1.x86_64

Choose from above solutions by number or cancel [1/2/c/d/?] (c): c
`
	conflito160 = `Problem: 1: Detailed information: 
- the installed postfix-3.11.7-160000.1.1.x86_64 conflicts with 'exim' provided by the to be installed exim-4.98.2-bp160.2.1.x86_64
- the to be installed postfix-3.11.7-160000.1.1.x86_64 conflicts with 'exim' provided by the to be installed exim-4.98.2-bp160.2.1.x86_64
 Solution 1: deinstallation of postfix-3.11.7-160000.1.1.x86_64
 Solution 2: do not install exim-4.98.2-bp160.2.1.x86_64
`
	trancado = `Problem: 1: conflicting requests
 Solution 1: Following actions will be done:
  remove lock to allow installation of curl-8.14.1-150600.4.40.1.x86_64[repo-sle-update]
  remove lock to allow removal of curl-8.6.0-150600.2.2.x86_64
 Solution 2: do not ask to install a solvable providing curl.x86_64 = 8.14.1-150600.4.40.1
`
	varios = `Problem: 1: nothing provides 'libx' needed by the to be installed a-1-1.noarch
 Solution 1: Following actions will be done:
  deinstallation of um-programa-1.0-1.1.x86_64
  deinstallation of outro-2.0-3.4.noarch
 Solution 2: deinstallation of terceiro-1-1.x86_64
Problem: 2: outra coisa
`
)

func TestPorQueNaoDeu(t *testing.T) {
	for _, c := range []struct {
		out, porque string
		sai         []string
	}{
		{conflito156, "the installed postfix-3.8.4-150600.3.3.1.x86_64 conflicts with 'exim' provided by the to be installed exim-4.98.2-bp156.5.1.x86_64", []string{"postfix"}},
		{conflito160, "the installed postfix-3.11.7-160000.1.1.x86_64 conflicts with 'exim' provided by the to be installed exim-4.98.2-bp160.2.1.x86_64", []string{"postfix"}},
		{trancado, "conflicting requests", nil},
		{varios, "nothing provides 'libx' needed by the to be installed a-1-1.noarch", []string{"um-programa", "outro"}},
		{"Nothing to do.\n", "", nil},
	} {
		if porque, sai := Problem(c.out); porque != c.porque || !slices.Equal(sai, c.sai) {
			t.Errorf("%q\n%q", porque, sai)
		}
	}
}

func TestComoTerminou(t *testing.T) {
	for codigo, quer := range map[int]string{0: "", Reboot: "", Restart: "", RepoSkipped: "", ScriptFailed: "o script de instalação de um dos pacotes deu erro (veja /var/log/zypp/history)"} {
		var err error
		if codigo > 0 {
			err = saiu(codigo)
		}
		if nota, falhou := Outcome("", err); falhou != nil || nota != quer {
			t.Errorf("%d: %q %v", codigo, nota, falhou)
		}
	}
	if _, err := Outcome(conflito156, saiu(4)); !errors.Is(err, jobs.ErrRefused) || !strings.Contains(err.Error(), "teria de tirar postfix, e nada foi mudado (the installed postfix") {
		t.Errorf("%v", err)
	}
	if _, err := Outcome(trancado, saiu(4)); err == nil || errors.Is(err, jobs.ErrRefused) || err.Error() != "o zypper não achou como fazer: conflicting requests" {
		t.Errorf("%v", err)
	}
	if _, err := Outcome("", saiu(8)); err == nil || err.Error() != "zypper: exit status 8" {
		t.Errorf("%v", err)
	}
	if _, err := Outcome("System management is locked by the application with pid 9 (zypper).", saiu(Locked)); !errors.Is(err, jobs.ErrRetry) || !strings.Contains(err.Error(), "zypper (processo 9)") {
		t.Errorf("%v", err)
	}
	if Code(nil) != 0 || Code(errors.New("x")) != -1 || Code(fmt.Errorf("zypper: %w", saiu(8))) != 8 {
		t.Error("código de saída")
	}
}

func TestResumo(t *testing.T) {
	for out, quer := range map[string]string{
		"The following 2 packages are going to be upgraded:\n  curl libcurl4\n\n2 packages to upgrade.\n\nPackage download size:     1.1 MiB\n": "2 packages to upgrade.",
		"1 new package to install.\n":                  "1 new package to install.",
		"8 packages to upgrade, 2 new, 1 to remove.\n": "8 packages to upgrade, 2 new, 1 to remove.",
		"Loading repository data...\nNothing to do.\n": "Nothing to do.",
		"outra coisa": "",
	} {
		if got := Done(out); got != quer {
			t.Errorf("%q: %q", out, got)
		}
	}
}
