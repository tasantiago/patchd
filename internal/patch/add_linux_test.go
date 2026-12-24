package patch

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/tasantiago/patchd/internal/jobs"
	"github.com/tasantiago/patchd/internal/linuxapps"
	"github.com/tasantiago/patchd/internal/linuxapps/lojasfalsas"
	"github.com/tasantiago/patchd/internal/pkgstate"
	"github.com/tasantiago/patchd/internal/platform"
)

func instalador(osRelease string, l *loja, lojas linuxapps.Stores) *ProgramAdder {
	lojas.Run = l
	return &ProgramAdder{Run: l, Stores: lojas, ReadFile: func(p string) ([]byte, error) {
		if p == "/etc/os-release" {
			return []byte(osRelease), nil
		}
		return nil, fs.ErrNotExist
	}}
}

func programa(nome string, l jobs.LinuxPackages) jobs.InstallParams {
	return jobs.InstallParams{Name: nome, LinuxPackages: l}
}

const (
	noUbuntu   = "ID=ubuntu\nID_LIKE=debian\n"
	renovaApt  = "/usr/bin/apt-get update -o DPkg::Lock::Timeout=300"
	opcoesApt  = " -o DPkg::Lock::Timeout=300 -o Dpkg::Options::=--force-confdef -o Dpkg::Options::=--force-confold "
	estadoDpkg = "/usr/bin/dpkg-query -W --showformat=${db:Status-Abbrev}|${Essential}|${Priority}|${Version}\n "
)

func rodou(l *loja, parte string) bool {
	return slices.ContainsFunc(l.fez, func(s string) bool { return strings.Contains(s, parte) })
}

// No Ubuntu, com a alternativa que ele tem (firefox, e não o firefox-esr do Debian) e o idioma junto.
func TestInstalarPeloApt(t *testing.T) {
	const instala = "/usr/bin/apt-get install -y --no-remove" + opcoesApt + "firefox firefox-locale-pt"
	l := &loja{resp: map[string]string{
		"/usr/bin/apt-cache policy firefox-esr firefox firefox-locale-pt": "firefox-esr:\n  Installed: (none)\n  Candidate: (none)\n  Version table:\nfirefox:\n  Installed: (none)\n  Candidate: 147.0\n  Version table:\n     147.0 500\nfirefox-locale-pt:\n  Installed: (none)\n  Candidate: 147.0\n",
		"/usr/bin/apt-get -s install firefox firefox-locale-pt":           "Reading package lists...\nInst libx (1)\nInst firefox (147.0)\nInst firefox-locale-pt (147.0)\nConf firefox (147.0)\n",
	}, erro: map[string]error{estadoDpkg + "firefox": errors.New("no packages found"), estadoDpkg + "firefox-locale-pt": errors.New("no packages found")}}
	l.faz = map[string]func(){instala: func() {
		l.erro = nil
		l.resp[estadoDpkg+"firefox"], l.resp[estadoDpkg+"firefox-locale-pt"] = "ii |no|optional|147.0\n", "ii |no|optional|147.0-1\n"
	}}
	a := instalador(noUbuntu, l, linuxapps.Stores{})
	p := programa("Firefox", jobs.LinuxPackages{Apt: []string{"firefox-esr|firefox", "firefox-locale-pt"}})
	d, err := a.Add(t.Context(), 7, p)
	if err != nil || d != "Firefox instalado pelo apt: firefox 147.0, firefox-locale-pt 147.0-1, com mais 1 pacote(s) de que ele precisa" {
		t.Fatalf("%q %v\n%q", d, err, l.fez)
	}
	if l.fez[0] != renovaApt {
		t.Errorf("as listas se renovam antes: %q", l.fez)
	}
	// De novo: já estava, e nada roda.
	l.fez = nil
	if d, err := a.Add(t.Context(), 8, p); err != nil || d != "Firefox já estava instalado (firefox 147.0, firefox-locale-pt 147.0-1)" || rodou(l, "install") {
		t.Errorf("%q %v %q", d, err, l.fez)
	}
}

func TestInstalarPeloAptRecusaTirarOutroPrograma(t *testing.T) {
	l := &loja{resp: map[string]string{
		"/usr/bin/apt-cache policy exim4":     "exim4:\n  Candidate: 4.97\n",
		"/usr/bin/apt-get -s install exim4":   "Remv postfix [3.8]\nRemv mailutils [3.1]\nInst exim4 (4.97)\n",
		"/usr/bin/apt-cache policy so-listas": "so-listas:\n  Candidate: 1\n",
	}, erro: map[string]error{estadoDpkg + "exim4": errors.New("x"), estadoDpkg + "so-listas": errors.New("x"),
		"/usr/bin/apt-get -s install so-listas": errors.New("E: Unmet dependencies. Try 'apt --fix-broken install'")}}
	a := instalador(noUbuntu, l, linuxapps.Stores{})
	_, err := a.Add(t.Context(), 7, programa("Exim", jobs.LinuxPackages{Apt: []string{"exim4"}}))
	if !errors.Is(err, jobs.ErrRefused) || !strings.Contains(err.Error(), "o apt quer tirar postfix, mailutils") || rodou(l, "install -y") {
		t.Errorf("%v %q", err, l.fez)
	}
	if _, err := a.Add(t.Context(), 7, programa("X", jobs.LinuxPackages{Apt: []string{"so-listas"}})); err == nil || !strings.Contains(err.Error(), "fix-broken") || rodou(l, "install -y") {
		t.Errorf("dependência quebrada: %v %q", err, l.fez)
	}
}

// Outro apt trabalhando não é falha: o pedido fica para depois.
func TestInstalarComOutroAptEmAndamento(t *testing.T) {
	const instala = "/usr/bin/apt-get install -y --no-remove" + opcoesApt + "vlc"
	l := &loja{resp: map[string]string{"/usr/bin/apt-cache policy vlc": "vlc:\n  Candidate: 3\n", "/usr/bin/apt-get -s install vlc": "Inst vlc (3)\n"},
		erro: map[string]error{estadoDpkg + "vlc": errors.New("x"), instala: errors.New("exit status 100 (stderr: E: Could not get lock /var/lib/dpkg/lock-frontend. It is held by process 812 (unattended-upgr))")}}
	if _, err := instalador(noUbuntu, l, linuxapps.Stores{}).Add(t.Context(), 7, programa("VLC", jobs.LinuxPackages{Apt: []string{"vlc"}})); !errors.Is(err, jobs.ErrRetry) {
		t.Errorf("%v", err)
	}
}

func TestInstalarPeloDnf(t *testing.T) {
	const instala = "/usr/bin/dnf --disablerepo=velho install -y vlc"
	morto := errors.New(`exit status 1 (stderr: Error: Failed to download metadata for repo 'velho': Cannot download repomd.xml)`)
	l := &loja{resp: map[string]string{
		"/usr/bin/dnf --disablerepo=velho -q repoquery --qf %{name}\n vlc": "vlc\nvlc\n",
		"/usr/bin/rpm -qa --qf %{NAME}\n":                                  "bash\nglibc\n",
	}, erro: map[string]error{"/usr/bin/dnf makecache --refresh": morto, rpmVlc: errors.New("not installed")}}
	l.faz = map[string]func(){instala: func() {
		delete(l.erro, rpmVlc)
		l.resp[rpmVlc], l.resp["/usr/bin/rpm -qa --qf %{NAME}\n"] = "1|3.0.21-1.el9|x86_64\n", "bash\nglibc\nvlc\nvlc-core\ngpg-pubkey\ngpg-pubkey\n"
	}}
	a := instalador("ID=rocky\nID_LIKE=\"rhel centos fedora\"\n", l, linuxapps.Stores{})
	d, err := a.Add(t.Context(), 7, programa("VLC", jobs.LinuxPackages{Apt: []string{"vlc"}, Dnf: []string{"vlc"}}))
	if err != nil || !strings.HasPrefix(d, "VLC instalado pelo dnf: vlc 1:3.0.21-1.el9, com mais 1 pacote(s)") || !strings.Contains(d, "repo 'velho'") {
		t.Fatalf("%q %v\n%q", d, err, l.fez)
	}
}

const rpmVlc = "/usr/bin/rpm -q --qf %{EPOCH}|%{VERSION}-%{RELEASE}|%{ARCH}\n vlc"

// O Rocky não tem o VLC nos repositórios dele; o Flatpak do computador tem, no segundo repositório.
func TestInstalarPelaLojaQuandoODnfNaoTem(t *testing.T) {
	bin := filepath.Join(t.TempDir(), "flatpak")
	if err := os.WriteFile(bin, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	const lista = "/usr/bin/flatpak list --system --app --columns=application,name,version,branch,arch,origin"
	const doInterno, doFlathub = "/usr/bin/flatpak install --system -y --noninteractive interno org.videolan.VLC", "/usr/bin/flatpak install --system -y --noninteractive flathub org.videolan.VLC"
	l := &loja{resp: map[string]string{"/usr/bin/flatpak remotes --system --columns=name": "interno\nflathub\n--from\n"},
		erro: map[string]error{doInterno: errors.New("exit status 1 (stderr: error: Nothing matches org.videolan.VLC in remote interno)"), rpmVlc: errors.New("x")}}
	l.faz = map[string]func(){doFlathub: func() { l.resp[lista] = "org.videolan.VLC\tVLC\t3.0.21\tstable\tx86_64\tflathub\n" }}
	a := instalador("ID=rocky\nID_LIKE=\"rhel centos fedora\"\n", l, linuxapps.Stores{Flatpak: bin})
	p := programa("VLC", jobs.LinuxPackages{Dnf: []string{"vlc"}, Flatpak: "org.videolan.VLC"})
	if d, err := a.Add(t.Context(), 7, p); err != nil || d != "VLC 3.0.21 instalado pelo Flatpak" {
		t.Fatalf("%q %v\n%q", d, err, l.fez)
	}
	l.fez = nil
	if d, err := a.Add(t.Context(), 8, p); err != nil || d != "VLC já estava instalado, pelo Flatpak (3.0.21)" || len(l.fez) != 1 {
		t.Errorf("de novo: %q %v %q", d, err, l.fez)
	}
	// Em lugar nenhum: a mensagem conta onde procurou.
	l.resp[lista] = ""
	l.erro[doFlathub] = errors.New("error: Nothing matches org.videolan.VLC in remote flathub")
	_, err := a.Add(t.Context(), 9, p)
	if err == nil || err.Error() != "VLC não está em nenhum repositório deste computador: os repositórios do dnf (sem vlc); o Flatpak (sem org.videolan.VLC)" {
		t.Errorf("em lugar nenhum: %v", err)
	}
}

func TestInstalarPeloSnap(t *testing.T) {
	s := lojasfalsas.Novo(t, lojasfalsas.Programa("firefox", "Firefox", "147.0"))
	l := &loja{resp: map[string]string{"/usr/bin/apt-cache policy code": ""}}
	l.faz = map[string]func(){"/usr/bin/snap install code --classic": func() { s.Poe(lojasfalsas.Programa("code", "Code", "1.107")) }}
	a := instalador(noUbuntu, l, linuxapps.Stores{Snapd: linuxapps.Snapd{Socket: s.Socket}})
	p := programa("VS Code", jobs.LinuxPackages{Apt: []string{"code"}, Snap: "code", Classic: true})
	if d, err := a.Add(t.Context(), 7, p); err != nil || d != "VS Code 1.107 instalado pelo Snap" {
		t.Errorf("%q %v %q", d, err, l.fez)
	}
	l.erro = map[string]error{"/usr/bin/snap install x-clara": errors.New("exit status 1 (stderr: error: This revision of snap \"x-clara\" was published using classic confinement ... including --classic.)"),
		"/usr/bin/snap install nao-ha": errors.New(`exit status 1 (stderr: error: snap "nao-ha" not found)`)}
	if _, err := a.Add(t.Context(), 7, programa("X", jobs.LinuxPackages{Snap: "x-clara"})); !errors.Is(err, jobs.ErrRefused) || !strings.Contains(err.Error(), "instalação clássica") {
		t.Errorf("clássico: %v", err)
	}
	if _, err := a.Add(t.Context(), 7, programa("Y", jobs.LinuxPackages{Snap: "nao-ha"})); err == nil || !strings.Contains(err.Error(), "a loja do Snap (sem nao-ha)") {
		t.Errorf("não há: %v", err)
	}
}

func TestInstalarRecusaOQueNaoServeAEsteLinux(t *testing.T) {
	l := &loja{}
	a := instalador(noUbuntu, l, linuxapps.Stores{})
	for nome, p := range map[string]jobs.InstallParams{
		"só do dnf":    programa("X", jobs.LinuxPackages{Dnf: []string{"x"}}),
		"opção":        programa("X", jobs.LinuxPackages{Apt: []string{"-o"}}),
		"sem nome":     programa("", jobs.LinuxPackages{Apt: []string{"x"}}),
		"sem pacote":   programa("X", jobs.LinuxPackages{}),
		"com espaço":   programa("X", jobs.LinuxPackages{Apt: []string{"x y"}}),
		"alternativa ": programa("X", jobs.LinuxPackages{Apt: []string{"x|"}}),
	} {
		if _, err := a.Add(t.Context(), 7, p); !errors.Is(err, jobs.ErrRefused) || len(l.fez) != 0 {
			t.Errorf("%s: %v %q", nome, err, l.fez)
		}
	}
}

// Outro pacote pela metade: se o programa entrou, é sucesso com aviso; se não entrou, o motivo diz a correção que resolve.
func TestInstalarComOutroPacoteQuebrado(t *testing.T) {
	const instala = "/usr/bin/apt-get install -y --no-remove" + opcoesApt + "git"
	defeito := errors.New("E: Sub-process /usr/bin/dpkg returned an error code (1)")
	novo := func(entrou bool) (*loja, *ProgramAdder) {
		l := &loja{resp: map[string]string{"/usr/bin/apt-cache policy git": "git:\n  Candidate: 2.43\n", "/usr/bin/apt-get -s install git": "Inst git (2.43)\n"},
			erro: map[string]error{estadoDpkg + "git": errors.New("x")}}
		l.faz = map[string]func(){instala: func() {
			if entrou {
				delete(l.erro, estadoDpkg+"git")
				l.resp[estadoDpkg+"git"] = "ii |no|optional|1:2.43.0\n"
			}
		}}
		a := instalador(noUbuntu, l, linuxapps.Stores{})
		a.Run = comErro{l, " install -y --no-remove", defeito}
		a.sick = func(context.Context, string) string {
			return sickText(pkgstate.State{Broken: []string{"antigo"}})
		}
		return l, a
	}
	const aviso = `há programa instalado pela metade neste computador (antigo); use a correção "Reparar o gerenciador de pacotes", na aba Diagnóstico`
	_, a := novo(true)
	if d, err := a.Add(t.Context(), 7, programa("Git", jobs.LinuxPackages{Apt: []string{"git"}})); err != nil || d != "Git instalado pelo apt: git 1:2.43.0; atenção: "+aviso {
		t.Errorf("entrou: %q %v", d, err)
	}
	_, a = novo(false)
	if _, err := a.Add(t.Context(), 7, programa("Git", jobs.LinuxPackages{Apt: []string{"git"}})); !errors.Is(err, defeito) || !strings.HasPrefix(err.Error(), aviso+" (apt-get: ") {
		t.Errorf("não entrou: %v", err)
	}
	a.sick = func(context.Context, string) string { return "" }
	if _, err := a.Add(t.Context(), 7, programa("Git", jobs.LinuxPackages{Apt: []string{"git"}})); !strings.HasPrefix(err.Error(), "apt-get: ") {
		t.Errorf("sem outro defeito: %v", err)
	}
	for s, quer := range map[*pkgstate.State]string{
		{}: "", {Problem: "x"}: "a lista de pacotes instalados deste computador está com defeito;", {Missing: []string{"x"}}: "faltam dependências de outros programas neste computador;",
		{Broken: strings.Fields("a b c d e f g")}: "há 7 programas instalados pela metade neste computador (a, b, c, d, e...);",
	} {
		if got := sickText(*s); !strings.HasPrefix(got, quer) || (quer == "") != (got == "") {
			t.Errorf("%+v: %q", *s, got)
		}
	}
}

// comErro roda o comando e devolve o erro dado nos que têm a parte.
type comErro struct {
	platform.Runner
	parte string
	err   error
}

func (c comErro) Run(ctx context.Context, name string, args ...string) ([]byte, error) {
	out, err := c.Runner.Run(ctx, name, args...)
	if strings.Contains(strings.Join(args, " "), c.parte) {
		return out, c.err
	}
	return out, err
}
