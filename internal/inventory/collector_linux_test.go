package inventory

import (
	"context"
	"io/fs"
	"reflect"
	"testing"
)

// arquivosFalsos simula o sistema de arquivos com um mapa caminho -> conteúdo.
func arquivosFalsos(arquivos map[string]string) func(string) ([]byte, error) {
	return func(p string) ([]byte, error) {
		if c, ok := arquivos[p]; ok {
			return []byte(c), nil
		}
		return nil, fs.ErrNotExist
	}
}

func coletorFalso(arquivos map[string]string) *linuxCollector {
	return &linuxCollector{
		readFile: arquivosFalsos(arquivos),
		hostname: func() (string, error) { return "srv-teste", nil },
	}
}

func TestLinuxOSUbuntu(t *testing.T) {
	c := coletorFalso(map[string]string{
		"/etc/os-release":            "NAME=\"Ubuntu\"\nID=ubuntu\nVERSION_ID=\"26.04\"\nVERSION_CODENAME=resolute\n",
		"/proc/sys/kernel/osrelease": "7.0.0-14-generic\n",
	})
	got, err := c.OS(context.Background())
	if err != nil {
		t.Fatalf("erro inesperado: %v", err)
	}
	if got.ID != "ubuntu" || got.Name != "Ubuntu" || got.Version != "26.04" || got.Codename != "resolute" {
		t.Errorf("identificação errada: %+v", got)
	}
	if got.Kernel != "7.0.0-14-generic" || got.Hostname != "srv-teste" || got.Family != "linux" {
		t.Errorf("kernel, hostname ou família errados: %+v", got)
	}
	quer := []string{"/etc/os-release", "/proc/sys/kernel/osrelease"}
	if !reflect.DeepEqual(got.Sources, quer) {
		t.Errorf("fontes = %v, esperado %v", got.Sources, quer)
	}
}

func TestLinuxOSUsaAlternativaDoOSRelease(t *testing.T) {
	c := coletorFalso(map[string]string{
		"/usr/lib/os-release": "NAME=\"Fedora Linux\"\nID=fedora\nVERSION_ID=44\n",
	})
	got, err := c.OS(context.Background())
	if err != nil {
		t.Fatalf("erro inesperado: %v", err)
	}
	if got.ID != "fedora" || got.Version != "44" || got.Sources[0] != "/usr/lib/os-release" {
		t.Errorf("esperado Fedora 44 vindo de /usr/lib/os-release, veio %+v", got)
	}
	if got.Kernel != "" {
		t.Errorf("sem o arquivo do kernel, o campo deveria ficar vazio: %q", got.Kernel)
	}
}

func TestLinuxOSSemOSRelease(t *testing.T) {
	c := coletorFalso(map[string]string{})
	if _, err := c.OS(context.Background()); err == nil {
		t.Error("esperado erro sem nenhum os-release")
	}
}

// O Deepin não diz de quem é parente. Vale o dpkg que se instalou por si; no openSUSE com o dpkg à mão, a lista dele está vazia, e vale o zypper.
func TestGerenciadorDeUmaDistribuicaoQueNaoDizDeQuemEhParente(t *testing.T) {
	const comum = "Package: dpkg\nEssential: yes\nStatus: install ok installed\nVersion: 1.22.6deepin2\n"
	for nome, c := range map[string]struct {
		arquivos map[string]string
		quer     string
	}{
		"Deepin":                         {map[string]string{"/etc/os-release": "NAME=\"Deepin\"\nID=deepin\n", "/var/lib/dpkg/status": "Package: adduser\nStatus: install ok installed\n\n" + comum}, "dpkg"},
		"só o dpkg":                      {map[string]string{"/etc/os-release": "ID=uos\n", "/var/lib/dpkg/status": comum}, "dpkg"},
		"openSUSE com o dpkg à mão":      {map[string]string{"/etc/os-release": "ID=opensuse-leap\nID_LIKE=\"suse opensuse\"\n", "/var/lib/dpkg/status": ""}, "zypper"},
		"Arch com um .deb posto à força": {map[string]string{"/etc/os-release": "ID=arch\n", "/var/lib/dpkg/status": "Package: programa\nDepends: dpkg\nStatus: install ok installed\n"}, ""},
		"sem nada":                       {map[string]string{"/etc/os-release": "ID=arch\n"}, ""},
		"Fedora com o dpkg":              {map[string]string{"/etc/os-release": "ID=fedora\n", "/var/lib/dpkg/status": comum}, "rpm"},
	} {
		m, _, err := DetectPackageManager(arquivosFalsos(c.arquivos))
		if err != nil || m != c.quer {
			t.Errorf("%s: %q %v; quero %q", nome, m, err, c.quer)
		}
	}
}
