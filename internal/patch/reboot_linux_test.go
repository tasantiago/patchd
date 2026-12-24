package patch

import (
	"context"
	"errors"
	"io/fs"
	"reflect"
	"strings"
	"testing"
	"time"
)

func scannerDeReboot(arquivos map[string]string, boot []string) linuxScanner {
	return linuxScanner{
		readFile: func(p string) ([]byte, error) {
			if c, ok := arquivos[p]; ok {
				return []byte(c), nil
			}
			return nil, fs.ErrNotExist
		},
		listDir: func(p string) ([]string, error) {
			if p == bootDir && boot != nil {
				return boot, nil
			}
			return nil, fs.ErrNotExist
		},
		modTime: func(p string) (time.Time, error) {
			if _, ok := arquivos[p]; ok {
				return time.Now(), nil
			}
			return time.Time{}, fs.ErrNotExist
		},
	}
}

func TestLinuxRebootUbuntuPendente(t *testing.T) {
	// Situação real da VM na Aula 0.3: kernel -14 em execução, -34 instalado, arquivo presente.
	s := scannerDeReboot(map[string]string{
		"/etc/os-release":      "ID=ubuntu\nID_LIKE=debian\n",
		rebootRequiredPath:     "*** System restart required ***\n",
		rebootRequiredPkgsPath: "libc6\nlinux-image-7.0.0-34-generic\n",
		runningKernelPath:      "7.0.0-14-generic\n",
		procStatPath:           "btime 1791065810\n",
	}, []string{"vmlinuz", "vmlinuz-7.0.0-14-generic", "vmlinuz-7.0.0-34-generic"})

	st, err := s.Reboot(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if st.Pending == nil || !*st.Pending {
		t.Fatalf("esperado pendente: %+v", st)
	}
	if len(st.Signals) != 2 || !st.Signals[0].Pending || !st.Signals[1].Pending {
		t.Errorf("os dois sinais deveriam dizer sim: %+v", st.Signals)
	}
	if st.RunningKernel != "7.0.0-14-generic" || st.NewestKernel != "7.0.0-34-generic" {
		t.Errorf("kernels errados: %+v", st)
	}
	if !reflect.DeepEqual(st.Packages, []string{"libc6", "linux-image-7.0.0-34-generic"}) || st.LastBoot == nil {
		t.Errorf("pacotes ou última inicialização errados: %+v", st)
	}
}

func TestLinuxRebootFedoraSemArquivoEmDia(t *testing.T) {
	s := scannerDeReboot(map[string]string{
		"/etc/os-release": "ID=fedora\n",
		runningKernelPath: "6.16.1-100.fc44.x86_64\n",
	}, []string{"vmlinuz-0-rescue-abc", "vmlinuz-6.16.1-100.fc44.x86_64"})

	st, _ := s.Reboot(context.Background())
	if len(st.Signals) != 1 || st.Signals[0].Source != kernelSignalSource {
		t.Errorf("no Fedora, só o sinal do kernel: %+v", st.Signals)
	}
	if st.Pending == nil || *st.Pending {
		t.Errorf("kernel em execução é o mais novo: não pendente: %+v", st)
	}
}

func TestLinuxRebootContainerSemBoot(t *testing.T) {
	s := scannerDeReboot(map[string]string{
		"/etc/os-release": "ID=fedora\n",
		runningKernelPath: "6.6.87.2-microsoft-standard-WSL2\n",
	}, nil)
	st, _ := s.Reboot(context.Background())
	if st.Pending != nil || st.Signals[0].Error == "" {
		t.Errorf("sem /boot (container), o estado é desconhecido: %+v", st)
	}
}

func TestLinuxRebootEmContainerEhDesconhecido(t *testing.T) {
	// A situação da Aula 4.2: Debian em container, sem /run/reboot-required.
	s := scannerDeReboot(map[string]string{
		"/etc/os-release": "ID=debian\n",
		runningKernelPath: "6.6.87.2-microsoft-standard-WSL2\n",
	}, nil)
	s.inContainer = func() (bool, string) { return true, "/.dockerenv" }

	st, err := s.Reboot(context.Background())
	if err != nil || st.Pending != nil || len(st.Signals) != 0 || !strings.Contains(st.Note, "container") {
		t.Errorf("em container, o reinício pendente é desconhecido, com nota: %+v %v", st, err)
	}
}

// No RHEL e no Fedora, a biblioteca trocada também pede reinício, e não só o núcleo. As respostas são as do dnf 4 (Rocky 9) e do 5 (Fedora 43).
func TestLinuxRebootPeloDnf(t *testing.T) {
	const precisa = "Core libraries or services have been updated since boot-up:\n  * dbus-broker\n  * glibc\n  * systemd\n\nReboot is required to fully utilize these updates.\nMore information: https://access.redhat.com/solutions/27943\n"
	const naoPrecisa = "No core libraries or services have been updated since boot-up.\nReboot should not be necessary.\n"
	novo := func(saida string, erro error, boot ...string) linuxScanner {
		s := scannerDeReboot(map[string]string{"/etc/os-release": "ID=rocky\nID_LIKE=\"rhel centos fedora\"\n", runningKernelPath: "5.14.0-611.el9_9.x86_64\n"}, append([]string{"vmlinuz-5.14.0-611.el9_9.x86_64"}, boot...))
		s.run = respostaUnica{saida, erro}
		return s
	}
	for nome, c := range map[string]struct {
		s       linuxScanner
		pede    bool
		pacotes int
		lido    bool
	}{
		"precisa":                  {novo(precisa, errors.New("exit status 1")), true, 3, true},
		"não precisa":              {novo(naoPrecisa, nil), false, 0, true},
		"só o núcleo":              {novo(naoPrecisa, nil, "vmlinuz-5.14.0-620.el9_9.x86_64"), true, 0, true},
		"sem o plugin":             {novo("", errors.New("No such command: needs-restarting")), false, 0, false},
		"sem o plugin e o núcleo":  {novo("", errors.New("No such command: needs-restarting"), "vmlinuz-5.14.0-620.el9_9.x86_64"), true, 0, false},
		"respondeu qualquer coisa": {novo("olá\n", nil), false, 0, false},
	} {
		st, err := c.s.Reboot(t.Context())
		if err != nil || st.Pending == nil || *st.Pending != c.pede || len(st.Packages) != c.pacotes || len(st.Signals) != 2 || (st.Signals[0].Error == "") != c.lido {
			t.Errorf("%s: %+v %v", nome, st, err)
		}
	}
}

// O dnf 5 abre os repositórios com a lista de arquivos, que só o administrador que já o usou tem guardada: sem deixá-los de fora, o Fedora nunca
// pedia reinício.
func TestLinuxRebootNoFedoraSemOsRepositorios(t *testing.T) {
	const precisa = "Core libraries or services have been updated since boot-up:\n  * openssl-libs\n\nReboot is required to fully utilize these updates.\nMore information: https://access.redhat.com/solutions/27943\n"
	semCache := errors.New("/usr/bin/dnf: exit status 1 (stderr: Cache-only enabled but no cache for repository \"fedora\")")
	for versao, comando := range map[string]string{
		"dnf5 version 5.2.17.0\ndnf5 plugin API version 2.0\n": "/usr/bin/dnf --disablerepo=* -C needs-restarting -r",
		"4.14.0\n  Installed: dnf-0:4.14.0-31.el9.noarch\n":    "/usr/bin/dnf -C needs-restarting -r",
	} {
		s := scannerDeReboot(map[string]string{"/etc/os-release": "ID=fedora\n", runningKernelPath: "6.17.4-300.fc43.x86_64\n"}, []string{"vmlinuz-6.17.4-300.fc43.x86_64"})
		run := runnerFalso{"/usr/bin/dnf --version": {saida: versao}, "/usr/bin/dnf -C needs-restarting -r": {err: semCache}}
		run[comando] = struct {
			saida string
			err   error
		}{precisa, errors.New("exit status 1")}
		s.run = run
		if st, err := s.Reboot(t.Context()); err != nil || st.Pending == nil || !*st.Pending || len(st.Packages) != 1 || st.Packages[0] != "openssl-libs" || st.Signals[0].Error != "" {
			t.Errorf("%s: %+v %v", strings.Fields(versao)[0], st, err)
		}
	}
}

type respostaUnica struct {
	saida string
	erro  error
}

func (r respostaUnica) Run(context.Context, string, ...string) ([]byte, error) {
	return []byte(r.saida), r.erro
}
