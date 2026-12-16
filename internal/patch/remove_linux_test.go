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
	dpkgRemoverVlc = "/usr/bin/systemd-run --unit=patchd-job-9-remover --wait --pipe --collect --quiet --setenv=LC_ALL=C " +
		"--setenv=DEBIAN_FRONTEND=noninteractive -- /usr/bin/dpkg --remove vlc"
	dpkgVlc = "/usr/bin/dpkg-query -W --showformat=${db:Status-Abbrev}|${Essential}|${Priority}|${Version}\n vlc"
	rpmGimp = "/usr/bin/rpm -q --qf %{EPOCH}|%{VERSION}-%{RELEASE}|%{ARCH}\n gimp"
)

func pacote(nome, origem string) jobs.UninstallParams {
	return jobs.UninstallParams{ReplaceEntry: jobs.ReplaceEntry{Name: nome, Version: "3.0.21-1", Key: origem, Method: protocol.UninstallPackage}}
}

// No Ubuntu: só sai o pacote pedido, pelo dpkg --remove; o que levaria outro junto, o
// essencial, o de prioridade required, o retido, o pela metade, o de duas arquiteturas, o de
// versão trocada e o que não está instalado são recusados, sem rodar a remoção.
func TestRemoverPacoteNoUbuntu(t *testing.T) {
	ctx := context.Background()
	ubuntu := "ID=ubuntu\nID_LIKE=debian\n"
	r, g := removedor(ubuntu, runnerFalso{
		dpkgVlc:                          {saida: "ii |no|optional|3.0.21-1\n"},
		"/usr/bin/apt-get -s remove vlc": {saida: "Reading package lists...\nRemv vlc [3.0.21-1]\n"},
		dpkgRemoverVlc:                   {saida: "Removing vlc (3.0.21-1) ...\n"},
	})
	det, err := r.Remove(ctx, 9, pacote("vlc", protocol.SourceDpkg))
	if err != nil || det != "dpkg: vlc removido (a configuração fica)" || g.rodou[len(g.rodou)-1] != dpkgRemoverVlc {
		t.Fatalf("remover: %q %v %q", det, err, g.rodou)
	}
	if slices.ContainsFunc(g.rodou, func(l string) bool { return strings.Contains(l, "apt-get remove") }) {
		t.Fatalf("o apt-get remove de verdade levaria junto o que dependesse: %q", g.rodou)
	}
	for nome, c := range map[string]struct {
		dpkg, sim, quer string
	}{
		"leva outro junto":      {dpkg: "ii |no|optional|3.0.21-1\n", sim: "Remv vlc [3]\nRemv vlc-plugin-base:amd64 [3]\nRemv kubuntu-desktop [1]\n", quer: "levaria junto vlc-plugin-base, kubuntu-desktop"},
		"essencial":             {dpkg: "ii |yes|required|3.0.21-1\n", quer: "é essencial"},
		"prioridade":            {dpkg: "ii |no|important|3.0.21-1\n", quer: "prioridade important"},
		"não instalado":         {dpkg: "un |no|optional|\n", quer: "não está instalado"},
		"só a configuração":     {dpkg: "rc |no|optional|3.0.21-1\n", quer: "não está instalado"},
		"retido":                {dpkg: "hi |no|optional|3.0.21-1\n", quer: "retido (apt-mark hold)"},
		"pela metade":           {dpkg: "iU |no|optional|3.0.21-1\n", quer: "pela metade no dpkg (estado U)"},
		"duas arquiteturas":     {dpkg: "ii |no|optional|3.0.21-1\nii |no|optional|3.0.21-1\n", quer: "mais de uma arquitetura"},
		"versão trocada":        {dpkg: "ii |no|optional|3.0.22-1\n", quer: "a versão instalada de vlc é 3.0.22-1, não a 3.0.21-1 do pedido"},
		"apt não removeria":     {dpkg: "ii |no|optional|3.0.21-1\n", sim: "Reading package lists...\n", quer: "o apt não removeria"},
		"saída fora do formato": {dpkg: "ii |no|optional\n", quer: "não está instalado"},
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

// No Fedora: a versão e o multilib conferidos, rpm -e --test antes; com dependente, recusa.
func TestRemoverPacoteNoFedora(t *testing.T) {
	ctx := context.Background()
	fedora := "ID=fedora\n"
	rpmRemover := "/usr/bin/systemd-run --unit=patchd-job-4-remover --wait --pipe --collect --quiet --setenv=LC_ALL=C " +
		"--setenv=DEBIAN_FRONTEND=noninteractive -- /usr/bin/rpm -e gimp"
	gimp := func(v string) jobs.UninstallParams {
		p := pacote("gimp", protocol.SourceRPM)
		p.Version = v
		return p
	}
	r, _ := removedor(fedora, runnerFalso{rpmGimp: {saida: "2|3.0.4-1.fc44|x86_64\n"}, "/usr/bin/rpm -e --test gimp": {}, rpmRemover: {}})
	if det, err := r.Remove(ctx, 4, gimp("2:3.0.4-1.fc44")); err != nil || det != "rpm: gimp removido" {
		t.Fatalf("remover: %q %v", det, err)
	}
	for nome, c := range map[string]struct {
		q, versao, quer string
		qErr, testErr   bool
	}{
		"dependente":     {q: "(none)|3.0.4-1.fc44|x86_64\n", versao: "3.0.4-1.fc44", testErr: true, quer: "outro pacote depende de gimp"},
		"não instalado":  {q: "package gimp is not installed\n", qErr: true, quer: "não está instalado"},
		"multilib":       {q: "(none)|3.0.4-1.fc44|x86_64\n(none)|3.0.4-1.fc44|i686\n", versao: "3.0.4-1.fc44", quer: "mais de uma arquitetura"},
		"versão trocada": {q: "(none)|3.0.5-1.fc44|x86_64\n", versao: "3.0.4-1.fc44", quer: "é 3.0.5-1.fc44, não a 3.0.4-1.fc44"},
	} {
		f := runnerFalso{rpmGimp: {saida: c.q}, "/usr/bin/rpm -e --test gimp": {}}
		if c.qErr {
			f[rpmGimp] = struct {
				saida string
				err   error
			}{saida: c.q, err: errors.New("exit status 1")}
		}
		if c.testErr {
			f["/usr/bin/rpm -e --test gimp"] = struct {
				saida string
				err   error
			}{saida: "error: Failed dependencies:\n\tgimp is needed by (installed) gimp-help-3.0-1.noarch\n", err: errors.New("exit status 1")}
		}
		r, g := removedor(fedora, f)
		_, err := r.Remove(ctx, 4, gimp(c.versao))
		if !errors.Is(err, jobs.ErrRefused) || !strings.Contains(err.Error(), c.quer) {
			t.Errorf("%s: %v", nome, err)
		}
		if slices.ContainsFunc(g.rodou, func(l string) bool { return strings.Contains(l, "systemd-run") }) {
			t.Errorf("%s: a remoção rodou: %q", nome, g.rodou)
		}
	}
}
