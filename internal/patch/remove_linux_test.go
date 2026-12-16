package patch

import (
	"context"
	"errors"
	"io/fs"
	"slices"
	"strings"
	"testing"

	"github.com/tasantiago/patchd/internal/jobs"
	"github.com/tasantiago/patchd/internal/protocol"
)

// gravador: o runnerFalso que guarda o que rodou.
type gravador struct {
	r     runnerFalso
	rodou []string
}

func (g *gravador) Run(ctx context.Context, name string, args ...string) ([]byte, error) {
	g.rodou = append(g.rodou, strings.Join(append([]string{name}, args...), " "))
	return g.r.Run(ctx, name, args...)
}

func removedor(osRelease string, r runnerFalso) (*PackageRemover, *gravador) {
	g := &gravador{r: r}
	return &PackageRemover{Run: g, ReadFile: func(p string) ([]byte, error) {
		if p == "/etc/os-release" {
			return []byte(osRelease), nil
		}
		return nil, fs.ErrNotExist
	}}, g
}

const (
	aptRemoverVlc = "/usr/bin/systemd-run --unit=patchd-job-9-remover --wait --pipe --collect --quiet --setenv=LC_ALL=C " +
		"--setenv=DEBIAN_FRONTEND=noninteractive -- /usr/bin/apt-get remove -y -o DPkg::Lock::Timeout=300 vlc"
	dpkgVlc = "/usr/bin/dpkg-query -W --showformat=${db:Status-Abbrev}|${Essential}|${Priority} vlc"
)

func pacote(nome, origem string) jobs.UninstallParams {
	return jobs.UninstallParams{ReplaceEntry: jobs.ReplaceEntry{Name: nome, Version: "1.0", Key: origem, Method: protocol.UninstallPackage}}
}

// No Ubuntu: só sai o pacote pedido; o que levaria outro junto, o essencial, o de prioridade
// required e o que não está instalado são recusados, sem rodar a remoção.
func TestRemoverPacoteNoUbuntu(t *testing.T) {
	ctx := context.Background()
	ubuntu := "ID=ubuntu\nID_LIKE=debian\n"
	r, g := removedor(ubuntu, runnerFalso{
		dpkgVlc:                          {saida: "ii |no|optional"},
		"/usr/bin/apt-get -s remove vlc": {saida: "Reading package lists...\nRemv vlc [3.0.21-1]\n"},
		aptRemoverVlc:                    {saida: "Removing vlc (3.0.21-1) ...\n"},
	})
	det, err := r.Remove(ctx, 9, pacote("vlc", protocol.SourceDpkg))
	if err != nil || det != "apt-get: vlc removido (a configuração fica)" || g.rodou[len(g.rodou)-1] != aptRemoverVlc {
		t.Fatalf("remover: %q %v %q", det, err, g.rodou)
	}
	for nome, c := range map[string]struct {
		dpkg, sim, quer string
	}{
		"leva outro junto":  {dpkg: "ii |no|optional", sim: "Remv vlc [3]\nRemv vlc-plugin-base:amd64 [3]\nRemv kubuntu-desktop [1]\n", quer: "levaria junto vlc-plugin-base, kubuntu-desktop"},
		"essencial":         {dpkg: "ii |yes|required", quer: "é essencial"},
		"prioridade":        {dpkg: "ii |no|important", quer: "prioridade important"},
		"não instalado":     {dpkg: "un |no|optional", quer: "não está instalado"},
		"apt não removeria": {dpkg: "ii |no|optional", sim: "Reading package lists...\n", quer: "o apt não removeria"},
	} {
		r, g := removedor(ubuntu, runnerFalso{dpkgVlc: {saida: c.dpkg}, "/usr/bin/apt-get -s remove vlc": {saida: c.sim}})
		_, err := r.Remove(ctx, 9, pacote("vlc", protocol.SourceDpkg))
		if !errors.Is(err, jobs.ErrRefused) || !strings.Contains(err.Error(), c.quer) {
			t.Errorf("%s: %v", nome, err)
		}
		if slices.ContainsFunc(g.rodou, func(l string) bool { return strings.Contains(l, "systemd-run") }) {
			t.Errorf("%s: a remoção rodou: %q", nome, g.rodou)
		}
	}
	// Protegido, método do Windows e origem do rpm numa máquina com dpkg: recusa sem rodar nada.
	for nome, p := range map[string]jobs.UninstallParams{
		"kernel":        pacote("linux-image-6.8.0-31-generic", protocol.SourceDpkg),
		"sudo":          pacote("sudo", protocol.SourceDpkg),
		"msi":           {ReplaceEntry: jobs.ReplaceEntry{Name: "vlc", Key: protocol.SourceDpkg, Method: "msi"}},
		"origem do rpm": pacote("vlc", protocol.SourceRPM),
	} {
		r, g := removedor(ubuntu, runnerFalso{})
		if _, err := r.Remove(ctx, 9, p); !errors.Is(err, jobs.ErrRefused) || len(g.rodou) != 0 {
			t.Errorf("%s: %v %q", nome, err, g.rodou)
		}
	}
}

// No Fedora: rpm -e --test antes; com dependente, recusa.
func TestRemoverPacoteNoFedora(t *testing.T) {
	ctx := context.Background()
	fedora := "ID=fedora\n"
	rpmRemover := "/usr/bin/systemd-run --unit=patchd-job-4-remover --wait --pipe --collect --quiet --setenv=LC_ALL=C " +
		"--setenv=DEBIAN_FRONTEND=noninteractive -- /usr/bin/rpm -e gimp"
	r, _ := removedor(fedora, runnerFalso{"/usr/bin/rpm -q gimp": {saida: "gimp-3.0.4-1.fc44.x86_64\n"}, "/usr/bin/rpm -e --test gimp": {}, rpmRemover: {}})
	if det, err := r.Remove(ctx, 4, pacote("gimp", protocol.SourceRPM)); err != nil || det != "rpm: gimp removido" {
		t.Fatalf("remover: %q %v", det, err)
	}
	r, g := removedor(fedora, runnerFalso{"/usr/bin/rpm -q gimp": {}, "/usr/bin/rpm -e --test gimp": {
		saida: "error: Failed dependencies:\n\tgimp is needed by (installed) gimp-help-3.0-1.noarch\n", err: errors.New("exit status 1")}})
	if _, err := r.Remove(ctx, 4, pacote("gimp", protocol.SourceRPM)); !errors.Is(err, jobs.ErrRefused) || !strings.Contains(err.Error(), "outro pacote depende de gimp") ||
		slices.ContainsFunc(g.rodou, func(l string) bool { return strings.Contains(l, "systemd-run") }) {
		t.Errorf("dependente: %v %q", err, g.rodou)
	}
	r, _ = removedor(fedora, runnerFalso{"/usr/bin/rpm -q gimp": {saida: "package gimp is not installed\n", err: errors.New("exit status 1")}})
	if _, err := r.Remove(ctx, 4, pacote("gimp", protocol.SourceRPM)); !errors.Is(err, jobs.ErrRefused) || !strings.Contains(err.Error(), "não está instalado") {
		t.Errorf("não instalado: %v", err)
	}
}
