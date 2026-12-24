package pkgstate

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/version"
)

type resposta struct {
	saida string
	err   error
}

type runnerFalso map[string]resposta

func (r runnerFalso) Run(_ context.Context, name string, args ...string) ([]byte, error) {
	linha := strings.Join(append([]string{name}, args...), " ")
	for k, v := range r {
		if strings.HasPrefix(linha, k) {
			return []byte(v.saida), v.err
		}
	}
	return nil, fmt.Errorf("comando não previsto no teste: %s", linha)
}

func leitor(manager, kernel string, r runnerFalso) *Reader {
	return &Reader{Run: r, Manager: manager, Kernel: kernel, Holder: func(string) *Busy { return nil }, Boot: func() *Space { return nil }}
}

const dpkgLista = "ii \tbash\nii \tlinux-image-6.8.0-31-generic\nii \tlinux-image-6.8.0-45-generic\niF \tlinux-image-6.8.0-51-generic\nii \tlinux-image-generic\nrc \tlinux-image-6.8.0-22-generic\n" +
	"iU \tcups\niHR\tcups-daemon\niW \tman-db\nii \tlinux-image-unsigned-6.8.0-45-generic\nhi \tfirefox\n"

func TestLerDpkg(t *testing.T) {
	r := leitor(Dpkg, "6.8.0-45-generic", runnerFalso{
		"/usr/bin/dpkg-query -W": {saida: dpkgLista},
		"/usr/bin/apt-get check": {saida: "The following packages have unmet dependencies:\n cups : Depends: cups-core (>= 2.4) but it is not going to be installed\n        Recommends: avahi-daemon but it is not installed\n foo : PreDepends: bar but it is not installed\n", err: errors.New("exit status 100")},
	})
	s := r.Read(context.Background())
	if !slices.Equal(s.Broken, []string{"linux-image-6.8.0-51-generic", "cups", "cups-daemon", "man-db"}) {
		t.Errorf("pela metade: %q", s.Broken)
	}
	if !slices.Equal(s.Missing, []string{"cups: Depends: cups-core (>= 2.4) but it is not going to be installed", "foo: PreDepends: bar but it is not installed"}) {
		t.Errorf("dependências: %q", s.Missing)
	}
	if !slices.Equal(s.OldKernels, []string{"6.8.0-31-generic"}) || s.OK() || s.Problem != "" {
		t.Errorf("%+v", s)
	}

	// Em ordem.
	s = leitor(Dpkg, "", runnerFalso{"/usr/bin/dpkg-query -W": {saida: "ii \tbash\n"}, "/usr/bin/apt-get check": {}}).Read(context.Background())
	if !s.OK() || s.OldKernels != nil {
		t.Errorf("em ordem: %+v", s)
	}

	// O banco do dpkg estragado (a energia caiu no meio de uma gravação): nada mais responde.
	s = leitor(Dpkg, "", runnerFalso{"/usr/bin/dpkg-query -W": {err: errors.New("/usr/bin/dpkg-query: exit status 2 (stderr: dpkg-query: error: parsing file '/var/lib/dpkg/status' near line 0:\n newline in field name)")}}).Read(context.Background())
	if s.OK() || s.Problem != "dpkg-query: error: parsing file '/var/lib/dpkg/status' near line 0: newline in field name" {
		t.Errorf("banco estragado: %+v", s)
	}

	// O apt não responde por outro motivo (um arquivo de repositório malescrito).
	s = leitor(Dpkg, "", runnerFalso{"/usr/bin/dpkg-query -W": {saida: "ii \tbash\n"},
		"/usr/bin/apt-get check": {err: errors.New("/usr/bin/apt-get: exit status 100 (stderr: E: Malformed entry 1 in list file /etc/apt/sources.list.d/x.list (Suite))")}}).Read(context.Background())
	if s.Problem != "E: Malformed entry 1 in list file /etc/apt/sources.list.d/x.list (Suite)" {
		t.Errorf("repositório malescrito: %q", s.Problem)
	}
}

func TestLerRPM(t *testing.T) {
	r := leitor(RPM, "5.14.0-503.11.1.el9_5.x86_64", runnerFalso{
		"/usr/bin/rpm -qa": {saida: "bash\t5.1.8-9.el9\tx86_64\nkernel-core\t5.14.0-427.13.1.el9_4\tx86_64\nkernel-core\t5.14.0-503.11.1.el9_5\tx86_64\nkernel-core\t5.14.0-570.12.1.el9_6\tx86_64\n" +
			"kernel\t5.14.0-427.13.1.el9_4\tx86_64\nkernel\t5.14.0-503.11.1.el9_5\tx86_64\ngpg-pubkey\t1-1\t(none)\ngpg-pubkey\t2-2\t(none)\nglibc\t2.34-125.el9\tx86_64\nglibc\t2.34-125.el9\ti686\nopenssl\t3.2.2-6.el9\tx86_64\nopenssl\t3.0.7-24.el9\tx86_64\n"},
		"/usr/bin/rpm -Va": {saida: "Unsatisfied dependencies for exemplo-1.0-1.x86_64:\n\tlibfoo.so.2()(64bit) is needed by (installed) exemplo-1.0-1.x86_64\n", err: errors.New("exit status 1")},
	})
	s := r.Read(context.Background())
	if !slices.Equal(s.Broken, []string{"openssl"}) || !slices.Equal(s.Missing, []string{"exemplo-1.0-1.x86_64: falta libfoo.so.2()(64bit)"}) ||
		!slices.Equal(s.OldKernels, []string{"5.14.0-427.13.1.el9_4.x86_64"}) {
		t.Errorf("%+v", s)
	}
}

// O openSUSE guarda os módulos do núcleo (kmp) em mais de uma versão, e o pacote do núcleo não tem o nome dele: vale o que está no /boot.
func TestLerZypper(t *testing.T) {
	r := leitor(Zypper, "6.4.0-150600.23.100-default", runnerFalso{
		"/usr/bin/rpm -qa": {saida: "bash\t4.4-150400.27.3.2\tx86_64\nkernel-default\t6.4.0-150600.23.92.1\tx86_64\nkernel-default\t6.4.0-150600.23.100.1\tx86_64\nkernel-default\t6.4.0-150600.23.103.1\tx86_64\n" +
			"drbd-kmp-default\t9.1_k6.4-1.1\tx86_64\ndrbd-kmp-default\t9.1_k6.4-2.1\tx86_64\nless\t643-150600.3.3.1\tx86_64\nless\t590-150400.3.9.1\tx86_64\ngpg-pubkey\t1-1\t(none)\ngpg-pubkey\t2-2\t(none)\n"},
		"/usr/bin/rpm -Va": {saida: "Unsatisfied dependencies for tmux-3.5a-160000.2.2.x86_64:\n\tlibevent_core-2.1.so.7()(64bit) is needed by (installed) tmux-3.5a-160000.2.2.x86_64\n", err: errors.New("exit status 1")},
	})
	r.Kernels = func() []string {
		return kernelNames([]string{"initrd-6.4.0-150600.23.92-default", "vmlinuz", "vmlinuz-6.4.0-150600.23.92-default", "vmlinuz-6.4.0-150600.23.100-default", "vmlinuz-6.4.0-150600.23.103-default", "vmlinuz-0-rescue-abc", ".vmlinuz.hmac", "grub2"})
	}
	s := r.Read(context.Background())
	if !slices.Equal(s.Broken, []string{"less"}) || !slices.Equal(s.Missing, []string{"tmux-3.5a-160000.2.2.x86_64: falta libevent_core-2.1.so.7()(64bit)"}) ||
		!slices.Equal(s.OldKernels, []string{"6.4.0-150600.23.92-default"}) {
		t.Errorf("%+v", s)
	}
	for m, quer := range map[string]string{Dpkg: "apt", RPM: "dnf", Zypper: "zypper", "": ""} {
		if got := Tool(m); got != quer {
			t.Errorf("%q: %q", m, got)
		}
	}
}

func TestComAlguemInstalando(t *testing.T) {
	r := leitor(Dpkg, "", runnerFalso{})
	r.Holder = func(m string) *Busy { return &Busy{Name: "unattended-upgrade", PID: 812, For: 12 * time.Minute} }
	if s := r.Read(context.Background()); s.Busy == nil || !s.OK() || s.Busy.String() != "unattended-upgrade (processo 812), há 12 min" {
		t.Errorf("%+v", s)
	}
	for b, quer := range map[Busy]string{{"apt-get", 9, 20 * time.Second}: "apt-get (processo 9)", {"dnf", 9, 5*time.Hour + 20*time.Minute}: "dnf (processo 9), há 5 horas"} {
		if b.String() != quer {
			t.Errorf("%q, esperado %q", b.String(), quer)
		}
	}
}

func TestOldKernels(t *testing.T) {
	for _, c := range []struct {
		lista   []string
		rodando string
		esquema version.Scheme
		quer    []string
	}{
		{[]string{"6.8.0-9-generic", "6.8.0-45-generic", "6.8.0-31-generic"}, "6.8.0-45-generic", version.Dpkg, []string{"6.8.0-9-generic", "6.8.0-31-generic"}},
		{[]string{"6.1.0-28-amd64", "6.1.0-31-amd64"}, "6.1.0-28-amd64", version.Dpkg, nil},                               // o que roda e o novo
		{[]string{"6.1.0-9-amd64", "6.1.0-28-amd64", "6.1.0-31-amd64"}, "outro", version.Dpkg, []string{"6.1.0-9-amd64"}}, // não se sabe o que roda
		{[]string{"6.1.0-28-amd64", "6.1.0-31-amd64"}, "", version.Dpkg, nil},
		{[]string{"5.14.0-70.el9.x86_64", "5.14.0-503.el9.x86_64"}, "5.14.0-503.el9.x86_64", version.RPM, []string{"5.14.0-70.el9.x86_64"}},
		{nil, "x", version.RPM, nil},
	} {
		if got := OldKernels(c.lista, c.rodando, c.esquema); !slices.Equal(got, c.quer) {
			t.Errorf("%v rodando %q: %v, esperado %v", c.lista, c.rodando, got, c.quer)
		}
	}
}

func TestQuemEstaComATrava(t *testing.T) {
	for _, c := range []struct {
		argv []string
		quer string
	}{
		{[]string{"/usr/bin/python3", "/usr/bin/unattended-upgrade", "--download-only"}, "unattended-upgrade"},
		{[]string{"/usr/bin/python3.12", "-u", "/usr/lib/apt/x.py"}, "x.py"},
		{[]string{"apt-get", "install", "senha-secreta"}, "apt-get"},
		{[]string{"/bin/bash"}, "bash"},
		{[]string{""}, ""},
	} {
		if got := programName(c.argv); got != c.quer {
			t.Errorf("%q: %q, esperado %q", c.argv, got, c.quer)
		}
	}
	stat := "812 (un attended) x) S 1 812 812 0 -1 4194304 1 0 0 0 5 1 0 0 20 0 1 0 360000 1 1"
	if d := processAge(stat, "4320.55 8000.00\n"); d.Round(time.Second) != 721*time.Second {
		t.Errorf("idade: %v", d)
	}
	if processAge("ruim", "1 1") != 0 || processAge(stat, "10 10") != 0 {
		t.Error("idade do que não se lê")
	}
}

func TestEspacoDoBoot(t *testing.T) {
	for _, c := range []struct {
		livre, total uint64
		quer         bool
	}{{90 << 20, 512 << 20, true}, {240 << 20, 512 << 20, false}, {200 << 20, 1700 << 20, true}, {900 << 20, 1700 << 20, false}} {
		if got := (Space{c.livre << 0, c.total}).Tight(); got != c.quer {
			t.Errorf("%d de %d MB: %v", c.livre>>20, c.total>>20, got)
		}
	}
}
