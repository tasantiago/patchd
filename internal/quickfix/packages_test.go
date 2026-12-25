package quickfix

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/jobs"
	"github.com/tasantiago/patchd/internal/pkgstate"
)

// pacotes: um leitor do estado dos pacotes que pergunta aos comandos de mentira.
func pacotes(c *comandos, manager string, ocupado func() *pkgstate.Busy, boot func() *pkgstate.Space) func() *pkgstate.Reader {
	if ocupado == nil {
		ocupado = func() *pkgstate.Busy { return nil }
	}
	if boot == nil {
		boot = func() *pkgstate.Space { return nil }
	}
	return func() *pkgstate.Reader {
		return &pkgstate.Reader{Run: c, Manager: manager, Kernel: "6.8.0-45-generic", Holder: func(string) *pkgstate.Busy { return ocupado() }, Boot: boot}
	}
}

const (
	lista     = "/usr/bin/dpkg-query -W -f ${db:Status-Abbrev}\t${Package}\n"
	confere   = "/usr/bin/apt-get check -qq -o Debug::NoLocking=true"
	configura = "/usr/bin/env DEBIAN_FRONTEND=noninteractive /usr/bin/dpkg --force-confdef --force-confold --configure -a"
	simula    = "/usr/bin/apt-get -s -f install"
	acerta    = "/usr/bin/env DEBIAN_FRONTEND=noninteractive /usr/bin/apt-get -y -f install -o DPkg::Lock::Timeout=300 -o Dpkg::Options::=--force-confdef -o Dpkg::Options::=--force-confold"
	renova    = "/usr/bin/apt-get update -qq -o DPkg::Lock::Timeout=60"
)

func repara(t *testing.T, f *Fixer) (string, error) {
	t.Helper()
	f.sys, f.Exists = linuxSystem{}, tudoExiste
	return f.Fix(t.Context(), jobs.QuickFixParams{Fix: jobs.QuickFixPackages})
}

// O computador que desligou no meio de uma instalação.
func TestRepararInstalacaoPelaMetade(t *testing.T) {
	c := &comandos{resp: map[string]string{lista: "ii \tbash\niU \tcups\niF \tcups-daemon\n", simula: "Inst cups-core (2.4.7 Ubuntu:24.04/noble [amd64])\nConf cups-core (2.4.7 Ubuntu:24.04/noble [amd64])\n"},
		erro: map[string]error{confere: errors.New("exit status 100")}, depois: map[string]func(*comandos){
			acerta: func(c *comandos) { c.resp[lista] = "ii \tbash\nii \tcups\nii \tcups-daemon\n"; delete(c.erro, confere) },
		}}
	d, err := repara(t, &Fixer{Run: c, Outside: c, Packages: pacotes(c, pkgstate.Dpkg, nil, nil)})
	if err != nil || !strings.Contains(d, "em ordem") || !strings.Contains(d, "instalação terminada: cups, cups-daemon") || !strings.Contains(d, "1 pacote que faltava instalado") || !strings.Contains(d, "repositórios respondem") {
		t.Errorf("%q %v", d, err)
	}
	if i, j := slices.Index(c.fez, configura), slices.Index(c.fez, acerta); i < 0 || j < i {
		t.Errorf("ordem: %q", c.fez)
	}
}

func TestRepararNadaQuebrado(t *testing.T) {
	c := &comandos{resp: map[string]string{lista: "ii \tbash\n"}, erro: map[string]error{
		renova: errors.New("/usr/bin/apt-get: exit status 100 (stderr: W: GPG error: https://pacotes.exemplo.local estavel InRelease: The following signatures couldn't be verified because the public key is not available: NO_PUBKEY 0123456789ABCDEF\nE: The repository 'https://pacotes.exemplo.local estavel InRelease' is not signed.)")}}
	d, err := repara(t, &Fixer{Run: c, Outside: c, Packages: pacotes(c, pkgstate.Dpkg, nil, nil)})
	if err != nil || !strings.Contains(d, "nada estava quebrado") || !strings.Contains(d, "GPG error: https://pacotes.exemplo.local estavel") || c.rodou("--configure") || c.rodou("-f install") {
		t.Errorf("%q %v\n%q", d, err, c.fez)
	}
}

// O apt que só se acerta tirando um programa: quem decide é quem atende.
func TestRepararNaoTiraPrograma(t *testing.T) {
	c := &comandos{resp: map[string]string{lista: "ii \tbash\n", confere: " libreoffice-calc : Depends: libreoffice-core (= 1:24) but 1:23 is installed\n", simula: "Remv libreoffice-calc [1:23]\nRemv libreoffice [1:23]\n"},
		erro: map[string]error{confere: errors.New("exit status 100")}}
	_, err := repara(t, &Fixer{Run: c, Outside: c, Packages: pacotes(c, pkgstate.Dpkg, nil, nil)})
	if err == nil || !strings.Contains(err.Error(), "o apt quer tirar: libreoffice-calc, libreoffice") || c.rodou("-y -f install") {
		t.Errorf("%v\n%q", err, c.fez)
	}
}

// O pacote cujo instalador falha sempre: a correção diz qual, e o que ele respondeu.
func TestRepararPacoteQueNaoTermina(t *testing.T) {
	c := &comandos{resp: map[string]string{lista: "iF \tdriver-exemplo\n", configura: "Setting up driver-exemplo (1.0) ...\ndpkg: error processing package driver-exemplo (--configure):\n installed driver-exemplo package post-installation script subprocess returned error exit status 1\n"},
		erro: map[string]error{configura: errors.New("exit status 1")}}
	_, err := repara(t, &Fixer{Run: c, Outside: c, Packages: pacotes(c, pkgstate.Dpkg, nil, nil)})
	if err == nil || !strings.Contains(err.Error(), "não terminam de instalar: driver-exemplo") || !strings.Contains(err.Error(), "post-installation script subprocess returned error exit status 1") {
		t.Errorf("%v", err)
	}
}

func TestRepararComAlguemInstalando(t *testing.T) {
	busyWait, busyLook = 60*time.Millisecond, 10*time.Millisecond
	t.Cleanup(func() { busyWait, busyLook = 4*time.Minute, 5*time.Second })
	c := &comandos{resp: map[string]string{lista: "ii \tbash\n"}}
	sempre := func() *pkgstate.Busy { return &pkgstate.Busy{Name: "apt-get", PID: 4321, For: 5 * time.Hour} }
	if _, err := repara(t, &Fixer{Run: c, Outside: c, Packages: pacotes(c, pkgstate.Dpkg, sempre, nil)}); err == nil || !strings.Contains(err.Error(), "apt-get (processo 4321), há 5 horas") || !strings.Contains(err.Error(), "kill 4321") || len(c.fez) != 0 {
		t.Errorf("%v %q", err, c.fez)
	}
	n := 0
	porPouco := func() *pkgstate.Busy {
		if n++; n < 3 {
			return &pkgstate.Busy{Name: "unattended-upgrade", PID: 1}
		}
		return nil
	}
	if d, err := repara(t, &Fixer{Run: c, Outside: c, Packages: pacotes(c, pkgstate.Dpkg, porPouco, nil)}); err != nil || !strings.Contains(d, "nada estava quebrado") {
		t.Errorf("terminou enquanto se esperava: %q %v", d, err)
	}
}

// O /boot cheio: a instalação do kernel novo parou no meio, e o apt se recusa a tirar os antigos.
func TestRepararBootCheio(t *testing.T) {
	const nomes = "/usr/bin/dpkg-query -W -f ${db:Status-Abbrev}\t${Package}\n linux-*6.8.0-31-generic*"
	const tira = "/usr/bin/env DEBIAN_FRONTEND=noninteractive /usr/bin/dpkg --purge linux-image-6.8.0-31-generic linux-modules-6.8.0-31-generic linux-headers-6.8.0-31-generic"
	const antes = "ii \tlinux-image-6.8.0-31-generic\nii \tlinux-image-6.8.0-45-generic\niF \tlinux-image-6.8.0-51-generic\n"
	livre := uint64(40 << 20)
	c := &comandos{resp: map[string]string{lista: antes,
		nomes: "ii \tlinux-image-6.8.0-31-generic\nii \tlinux-modules-6.8.0-31-generic\nii \tlinux-headers-6.8.0-31-generic\nun \tlinux-tools-6.8.0-31-generic\nii \tlinux-image-unsigned-6.8.0-31-generic-dbgsym\n"},
		depois: map[string]func(*comandos){
			tira: func(*comandos) { livre = 180 << 20 },
			configura: func(c *comandos) {
				c.resp[lista] = "ii \tlinux-image-6.8.0-45-generic\nii \tlinux-image-6.8.0-51-generic\n"
			},
		}}
	d, err := repara(t, &Fixer{Run: c, Outside: c, Packages: pacotes(c, pkgstate.Dpkg, nil, func() *pkgstate.Space { return &pkgstate.Space{Free: livre, Total: 512 << 20} })})
	if err != nil || !strings.Contains(d, "1 kernel antigo removido do /boot (livre: 40 MB → 180 MB)") || !strings.Contains(d, "instalação terminada: linux-image-6.8.0-51-generic") {
		t.Errorf("%q %v\n%q", d, err, c.fez)
	}
	if i, j := slices.Index(c.fez, tira), slices.Index(c.fez, configura); i < 0 || j < i {
		t.Errorf("primeiro o espaço, depois a instalação: %q", c.fez)
	}

	// Com espaço, nenhum kernel sai.
	c = &comandos{resp: map[string]string{lista: antes}}
	_, _ = repara(t, &Fixer{Run: c, Outside: c, Packages: pacotes(c, pkgstate.Dpkg, nil, func() *pkgstate.Space { return &pkgstate.Space{Free: 900 << 20, Total: 1700 << 20} })})
	if c.rodou("--purge") {
		t.Errorf("tirou kernel sem precisar: %q", c.fez)
	}
}

func TestRepararDiscoCheio(t *testing.T) {
	c := &comandos{resp: map[string]string{lista: "iU \tcups\n"}}
	f := &Fixer{Run: c, Outside: c, Packages: pacotes(c, pkgstate.Dpkg, nil, nil), Full: func() bool { return true }}
	if _, err := repara(t, f); err == nil || !strings.Contains(err.Error(), "o disco do sistema está cheio") || c.rodou("--configure") || !c.rodou("apt-get clean") {
		t.Errorf("%v %q", err, c.fez)
	}
}

// A lista do dpkg estragada pela queda de energia volta da cópia que o próprio dpkg guarda.
func TestRepararListaEstragada(t *testing.T) {
	raiz := t.TempDir()
	pasta := filepath.Join(raiz, "var/lib/dpkg")
	if err := os.MkdirAll(pasta, 0o755); err != nil {
		t.Fatal(err)
	}
	boa := strings.Repeat("Package: x\nStatus: install ok installed\n\n", 60)
	for n, s := range map[string]string{"status": "\x00\x00\x00", "status-old": boa} {
		if err := os.WriteFile(filepath.Join(pasta, n), []byte(s), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	c := &comandos{}
	f := &Fixer{Run: c, Outside: c, Root: raiz, Packages: func() *pkgstate.Reader {
		r := pacotes(c, pkgstate.Dpkg, nil, nil)()
		r.Run = dpkgDeVerdade{c, filepath.Join(pasta, "status"), boa}
		return r
	}}
	d, err := repara(t, f)
	if b, _ := os.ReadFile(filepath.Join(pasta, "status")); string(b) != boa || err != nil || !strings.Contains(d, "voltou da cópia /var/lib/dpkg/status-old") {
		t.Fatalf("a lista não voltou: %q %v", d, err)
	}
	if guardada, _ := filepath.Glob(filepath.Join(pasta, "status.estragado-*")); len(guardada) != 1 {
		t.Errorf("a estragada não foi guardada: %v", guardada)
	}

	// Sem cópia que se leia, nada é trocado.
	for n, v := range map[string]string{"status": "\x00", "status-old": "curta"} {
		if err := os.WriteFile(filepath.Join(pasta, n), []byte(v), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := repara(t, f); err == nil || !strings.Contains(err.Error(), "nenhuma cópia dela se lê") {
		t.Errorf("sem cópia: %v", err)
	}
	if b, _ := os.ReadFile(filepath.Join(pasta, "status")); string(b) != "\x00" {
		t.Error("mexeu na lista sem ter o que pôr no lugar")
	}
}

// dpkgDeVerdade: o dpkg-query lê a lista do disco, e falha com a estragada.
type dpkgDeVerdade struct {
	*comandos
	arquivo, boa string
}

func (d dpkgDeVerdade) Run(ctx context.Context, name string, args ...string) ([]byte, error) {
	if b, _ := os.ReadFile(d.arquivo); name == dpkgQuery && string(b) != d.boa {
		return nil, errors.New("/usr/bin/dpkg-query: exit status 2 (stderr: dpkg-query: error: parsing file '/var/lib/dpkg/status' near line 0:\n newline in field name)")
	}
	return d.comandos.Run(ctx, name, args...)
}

func TestRepararNoRPM(t *testing.T) {
	const todos, deps = "/usr/bin/rpm -qa --qf %{NAME}\t%{VERSION}-%{RELEASE}\t%{ARCH}\n", "/usr/bin/rpm -Va --nofiles --nodigest --nosignature"
	c := &comandos{resp: map[string]string{todos: ""}, erro: map[string]error{todos: errors.New("/usr/bin/rpm: exit status 1 (stderr: error: rpmdb: BDB0113 Thread/process 77/1 failed)")},
		depois: map[string]func(*comandos){"/usr/bin/rpmdb --rebuilddb": func(c *comandos) { delete(c.erro, todos) }}}
	d, err := repara(t, &Fixer{Run: c, Outside: c, Packages: pacotes(c, pkgstate.RPM, nil, nil)})
	if err != nil || !strings.Contains(d, "banco de pacotes refeito") {
		t.Errorf("%q %v", d, err)
	}

	// O /boot cheio, com o kernel do Oracle.
	const uek = "5.15.0-1.el9uek.x86_64"
	c = &comandos{resp: map[string]string{todos: "kernel-uek-core\t5.15.0-1.el9uek\tx86_64\nkernel-uek-core\t5.15.0-2.el9uek\tx86_64\nkernel-core\t5.14.0-503.el9\tx86_64\n",
		"/usr/bin/rpm -qa kernel-uek-core kernel-rt-core kernel-64k-core": "kernel-uek-core-" + uek + "\nkernel-uek-core-5.15.0-2.el9uek.x86_64\n"}}
	f := &Fixer{Run: c, Outside: c, Packages: pacotes(c, pkgstate.RPM, nil, func() *pkgstate.Space { return &pkgstate.Space{Free: 50 << 20, Total: 1 << 30} })}
	if _, err := repara(t, f); err != nil || !c.rodou("/usr/bin/dnf -y remove kernel-core-5.14.0-503.el9.x86_64") || c.rodou("remove kernel-uek-core-") {
		t.Errorf("%v %q", err, c.fez) // o que roda não está na lista: ficam os dois mais novos
	}

	// A atualização interrompida deixou o pacote em duas versões: a correção conta, e não adivinha.
	c = &comandos{resp: map[string]string{todos: "openssl\t3.2.2-6.el9\tx86_64\nopenssl\t3.0.7-24.el9\tx86_64\n", deps: ""}}
	if _, err := repara(t, &Fixer{Run: c, Outside: c, Packages: pacotes(c, pkgstate.RPM, nil, nil)}); err == nil || !strings.Contains(err.Error(), "dnf remove --duplicates): openssl") {
		t.Errorf("%v", err)
	}
}

// saiu: o comando terminou com este código.
type saiu int

func (s saiu) Error() string { return "exit status" }
func (s saiu) ExitCode() int { return int(s) }

func TestRepararNoOpenSUSE(t *testing.T) {
	const (
		todos   = "/usr/bin/rpm -qa --qf %{NAME}\t%{VERSION}-%{RELEASE}\t%{ARCH}\n"
		deps    = "/usr/bin/rpm -Va --nofiles --nodigest --nosignature"
		zyp     = "/usr/bin/env ZYPP_LOCK_TIMEOUT=330 /usr/bin/zypper --non-interactive "
		simula  = zyp + "--quiet --xmlout verify --dry-run"
		acerta  = zyp + "verify"
		renova  = zyp + "--quiet --xmlout refresh"
		falta   = "Unsatisfied dependencies for tmux-3.5a-160000.2.2.x86_64:\n\tlibevent_core-2.1.so.7()(64bit) is needed by (installed) tmux-3.5a-160000.2.2.x86_64\n"
		instala = "<?xml version='1.0'?>\n<stream>\n<install-summary packages-to-change=\"1\">\n<to-install>\n<solvable type=\"package\" name=\"libevent-2_1-7\"/>\n</to-install>\n</install-summary>\n<prompt id=\"0\">\n<text>Continue?</text></prompt></stream>"
	)
	novo := func() (*comandos, *Fixer) {
		c := &comandos{resp: map[string]string{todos: "bash\t4.4-1\tx86_64\n", deps: falta, simula: instala}, erro: map[string]error{deps: errors.New("exit status 1")}, depois: map[string]func(*comandos){
			acerta: func(c *comandos) { delete(c.resp, deps); delete(c.erro, deps) },
		}}
		return c, &Fixer{Run: c, Outside: c, Packages: pacotes(c, pkgstate.Zypper, nil, nil)}
	}

	// A dependência que falta vem dos repositórios.
	c, f := novo()
	d, err := repara(t, f)
	if err != nil || d != "gerenciador de pacotes em ordem: dependências acertadas; os repositórios respondem" || !c.rodou(acerta) {
		t.Errorf("%q %v %q", d, err, c.fez)
	}

	// Se o acerto pedir para tirar um programa, por escolha dele ou por falta de outra saída, nada muda.
	c, f = novo()
	c.resp[simula] = strings.Replace(instala, "<install-summary packages-to-change=\"1\">", "<install-summary packages-to-change=\"2\">\n<to-remove><solvable type=\"package\" name=\"tmux\"/></to-remove>", 1)
	if _, err := repara(t, f); err == nil || !strings.Contains(err.Error(), "o zypper quer tirar: tmux.") || slices.Contains(c.fez, acerta) {
		t.Errorf("%v %q", err, c.fez)
	}
	c, f = novo()
	c.resp[simula], c.erro[simula] = "<stream>\n<prompt id=\"1\">\n<description>Problem: 1: Detailed information: \n- the installed tmux-3.5a-160000.2.2.x86_64 requires &apos;libevent_core-2.1.so.7()(64bit)&apos;, but this requirement cannot be provided\n\n Solution 1: deinstallation of tmux-3.5a-160000.2.2.x86_64\n Solution 2: break tmux-3.5a-160000.2.2.x86_64 by ignoring some of its dependencies\n</description></prompt></stream>", saiu(4)
	if _, err := repara(t, f); !errors.Is(err, jobs.ErrRefused) || !strings.Contains(err.Error(), "teria de tirar tmux, e nada foi mudado (the installed tmux-3.5a") || slices.Contains(c.fez, acerta) {
		t.Errorf("%v %q", err, c.fez)
	}

	// O repositório de fora que não responde não é defeito do gerenciador, e aparece.
	c, f = novo()
	c.resp[renova], c.erro[renova] = "<stream><message type=\"error\">Repository &apos;x&apos; is invalid.\n[programa|https://pacotes.exemplo.local/rpm] Valid metadata not found at specified URL\n</message></stream>", saiu(4)
	if d, err := repara(t, f); err != nil || !strings.Contains(d, "um repositório não responde") || !strings.Contains(d, "programa: Valid metadata not found") {
		t.Errorf("%q %v", d, err)
	}

	// A atualização interrompida deixou o pacote em duas versões: a nova entra de novo, e a velha sai. O que faltava à velha deixa de faltar.
	const (
		versoes = "/usr/bin/rpm -q --qf %{VERSION}-%{RELEASE}\n less"
		plano   = zyp + "--quiet --xmlout install --dry-run --force less=643-150600.3.3.1"
		termina = zyp + "install --force less=643-150600.3.3.1"
	)
	dobrado := func(sai string) (*comandos, *Fixer) {
		c, f := novo()
		c.resp[todos], c.resp[versoes] = "less\t643-150600.3.3.1\tx86_64\nless\t590-1\tx86_64\n", "590-1\n643-150600.3.3.1\n"
		c.resp[plano] = "<stream><install-summary><to-reinstall><solvable name=\"less\" edition=\"643-150600.3.3.1\"/></to-reinstall><to-remove><solvable name=\"" + sai + "\" edition=\"590-1\"/></to-remove></install-summary></stream>"
		c.depois[termina] = func(c *comandos) {
			delete(c.resp, deps)
			delete(c.erro, deps)
			c.resp[todos] = "less\t643-150600.3.3.1\tx86_64\n"
		}
		return c, f
	}
	c, f = dobrado("less")
	if d, err := repara(t, f); err != nil || !strings.Contains(d, "instalação terminada: less; ") || !c.rodou(termina) || slices.Contains(c.fez, acerta) {
		t.Errorf("%q %v %q", d, err, c.fez)
	}
	// Se outro programa sairia, ou se a versão não está mais nos repositórios, nada muda, e o resultado conta como se faz no terminal.
	c, f = dobrado("tmux")
	if _, err := repara(t, f); err == nil || !strings.Contains(err.Error(), "zypper install --force e o nome dele): less") || !strings.Contains(err.Error(), "o zypper quer tirar tmux") || slices.Contains(c.fez, termina) {
		t.Errorf("%v %q", err, c.fez)
	}
	// O zypper não reclama da versão que não acha: só não faz nada. A velha não sai às cegas pelo acerto das dependências.
	c, f = dobrado("less")
	delete(c.depois, termina)
	c.resp[plano] = "<stream><install-summary></install-summary></stream>"
	if _, err := repara(t, f); err == nil || !strings.Contains(err.Error(), "zypper install --force e o nome dele): less") || slices.Contains(c.fez, simula) || slices.Contains(c.fez, acerta) {
		t.Errorf("%v %q", err, c.fez)
	}
	c, f = dobrado("less")
	c.resp[plano], c.erro[plano] = "<stream><message type=\"error\">No provider of &apos;less=643-150600.3.3.1&apos; found.</message></stream>", saiu(104)
	if _, err := repara(t, f); err == nil || !strings.Contains(err.Error(), "zypper install --force e o nome dele): less") || slices.Contains(c.fez, termina) {
		t.Errorf("%v %q", err, c.fez)
	}

	// O /boot cheio: sai o núcleo que não está em uso nem é o mais novo, pelo pacote que é dono dele.
	const dono = "/usr/bin/rpm -qf --qf %{NAME}=%{VERSION}-%{RELEASE}\n /usr/lib/modules/6.4.0-150600.23.92-default/vmlinuz /boot/vmlinuz-6.4.0-150600.23.92-default"
	c = &comandos{resp: map[string]string{todos: "bash\t4.4-1\tx86_64\n", dono: "error: file /usr/lib/modules/6.4.0-150600.23.92-default/vmlinuz: No such file or directory\nkernel-default=6.4.0-150600.23.92.1\n"}, erro: map[string]error{dono: errors.New("exit status 1")}}
	f = &Fixer{Run: c, Outside: c, Packages: func() *pkgstate.Reader {
		return &pkgstate.Reader{Run: c, Manager: pkgstate.Zypper, Kernel: "6.4.0-150600.23.100-default", Holder: func(string) *pkgstate.Busy { return nil },
			Boot: func() *pkgstate.Space { return &pkgstate.Space{Free: 50 << 20, Total: 1 << 30} },
			Kernels: func() []string {
				return []string{"6.4.0-150600.23.92-default", "6.4.0-150600.23.100-default", "6.4.0-150600.23.103-default"}
			}}
	}}
	if d, err := repara(t, f); err != nil || !strings.Contains(d, "1 kernel antigo removido do /boot") || !c.rodou(zyp+"remove kernel-default=6.4.0-150600.23.92.1") || c.rodou("23.100.1") || c.rodou("23.103.1") {
		t.Errorf("%q %v %q", d, err, c.fez)
	}
}

func TestQualRepositorioFalhou(t *testing.T) {
	for stderr, quer := range map[string]string{
		"E: The repository 'http://ppa.exemplo.local/x noble Release' does not have a Release file.": "The repository 'http://ppa.exemplo.local/x noble Release' does not have a Release file.",
		"Error: Failed to download metadata for repo 'exemplo': Cannot download repomd.xml":          "Failed to download metadata for repo 'exemplo': Cannot download repomd.xml",
		"E: Could not get lock /var/lib/apt/lists/lock. It is held by process 99":                    "/usr/bin/apt-get: exit status 100 (stderr: E: Could not get lock /var/lib/apt/lists/lock. It is held by process 99)",
	} {
		c := &comandos{erro: map[string]error{renova: errors.New("/usr/bin/apt-get: exit status 100 (stderr: " + stderr + ")")}}
		if got := (&Fixer{Run: c}).checkRepos(t.Context(), pkgstate.Dpkg); got != quer {
			t.Errorf("%q: %q, esperado %q", stderr, got, quer)
		}
	}
}
