// Package linuxmedia monta os arquivos do pen drive de instalação do Linux (docs/provisionamento.md): a resposta que cada instalador documenta
// (autoinstall no Ubuntu, kickstart no Fedora e no RHEL, preseed no Debian), a conferência do computador e o agente. O sistema em si vem da mídia
// oficial da distribuição: daqui saem só os arquivos que se põem ao lado dela.
package linuxmedia

import (
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
)

// Family é o instalador que vai ler a resposta.
type Family string

const (
	Ubuntu    Family = "ubuntu"
	Kickstart Family = "kickstart"
	Debian    Family = "debian"
)

// Answer é o que se responde ao instalador. O que fica vazio, ele pergunta.
type Answer struct {
	Family       Family
	Computer     string // o nome na rede
	Language     string // "pt_BR"
	Keyboard     string // "br", "br:thinkpad": o arranjo do X, com a variante
	TimeZone     string // "America/Porto_Velho"
	Mirror       string // de onde vêm os pacotes (mirror.go); vazio: os da mídia, ou da distribuição
	Environment  string // kickstart: o grupo de programas ("workstation-product-environment")
	Account      string // a conta de administrador (sudo); vazio: o instalador pergunta
	PasswordHash string
	// WipeOnlyDisk apaga o disco interno inteiro, sem perguntar; com mais de um, a instalação para. Falso: a pessoa escolhe na tela.
	WipeOnlyDisk bool
	// many: a resposta comum de um pen drive para vários computadores (bench.go).
	many bool
}

// keyboards: o teclado que a tela oferece, com o nome que o Windows lhe dá, para o do Linux.
var keyboards = map[string]string{"0416:00010416": "br", "0416:00000416": "br", "0409:00020409": "us:intl", "0409:00000409": "us"}

// FromScreen traduz o idioma ("pt-BR") e o teclado ("0416:00010416") escolhidos na imagem para os do Linux. Vazio: os do Brasil.
func FromScreen(language, keyboard string) (lang, layout string) {
	lang, layout = strings.ReplaceAll(language, "-", "_"), keyboards[keyboard]
	if lang == "" {
		lang = "pt_BR"
	}
	if layout == "" {
		layout = "br"
	}
	return lang, layout
}

// DefaultEnvironment: a área de trabalho, como o Fedora e o RHEL a chamam.
const DefaultEnvironment = "workstation-product-environment"

var (
	hostName    = regexp.MustCompile(`^[A-Za-z0-9]([A-Za-z0-9-]{0,61}[A-Za-z0-9])?$`)
	languageID  = regexp.MustCompile(`^[a-z]{2,3}_[A-Z]{2}$`)
	keyboardID  = regexp.MustCompile(`^[a-z]{2,3}(:[a-z0-9_-]{1,20})?$`)
	timeZoneID  = regexp.MustCompile(`^[A-Za-z]+(/[A-Za-z_+-]+[0-9]*){0,2}$`)
	environment = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{1,60}$`)
	accountName = regexp.MustCompile(`^[a-z_][a-z0-9_-]{0,30}$`)
	passwordSum = regexp.MustCompile(`^\$6\$[./0-9A-Za-z]{1,16}\$[./0-9A-Za-z]{86}$`)
	// reserved: contas e grupos que todas já têm.
	reserved = []string{"root", "daemon", "bin", "sys", "sync", "mail", "nobody", "adm", "admin", "sudo", "wheel", "disk", "tty", "users", "staff", "backup", "operator", "ftp", "games", "www-data", "sshd"}
)

// CheckAccount confere o nome da conta. Vazio serve: o instalador pergunta.
func CheckAccount(name string) error {
	switch {
	case name == "":
		return nil
	case !accountName.MatchString(name):
		return errors.New("a conta do Linux tem até 31 letras minúsculas sem acento, números, hífen ou sublinhado, e começa por letra")
	case slices.Contains(reserved, name):
		return fmt.Errorf("o Linux já usa o nome %q: escolha outro", name)
	}
	return nil
}

// CheckEnvironment confere o grupo de programas do kickstart. Vazio serve: é a área de trabalho.
func CheckEnvironment(name string) error {
	if name != "" && !environment.MatchString(name) {
		return errors.New(`a edição, no Fedora e no RHEL, é o nome do grupo de programas (por exemplo "workstation-product-environment")`)
	}
	return nil
}

// Validate confere o que vai no arquivo: um engano aqui só apareceria no meio da instalação.
func (a Answer) Validate() error {
	switch {
	case !slices.Contains([]Family{Ubuntu, Kickstart, Debian}, a.Family):
		return errors.New("instalador desconhecido")
	case !hostName.MatchString(a.Computer):
		return errors.New("o nome do computador não serve para o Linux")
	case !languageID.MatchString(a.Language):
		return errors.New("idioma inválido")
	case !keyboardID.MatchString(a.Keyboard):
		return errors.New("teclado inválido")
	case a.TimeZone != "" && !timeZoneID.MatchString(a.TimeZone):
		return errors.New("fuso inválido")
	case (a.Account != "") != (a.PasswordHash != "") || a.PasswordHash != "" && !passwordSum.MatchString(a.PasswordHash):
		return errors.New("a conta precisa do resumo de uma senha")
	}
	return errors.Join(CheckAccount(a.Account), CheckEnvironment(a.Environment), CheckMirror(a.Family, a.Mirror))
}

func (a Answer) keyboard() (layout, variant string) {
	layout, variant, _ = strings.Cut(a.Keyboard, ":")
	return layout, variant
}

// quoted: um texto do YAML entre aspas, com o escape do JSON, que o YAML aceita.
func quoted(s string) string {
	var b strings.Builder
	e := json.NewEncoder(&b)
	e.SetEscapeHTML(false) // um "&&" continua legível para quem abre o arquivo
	_ = e.Encode(s)
	return strings.TrimSuffix(b.String(), "\n")
}

// Onde cada peça fica durante a instalação.
const (
	mounted = "/run/patchd" // o pen drive com a pasta patchd
	diskTag = "PATCHD_DISCO"
	onlyArg = "um-disco"
)

// find monta o pen drive em /run/patchd: ou é o próprio pen drive da instalação, ou um segundo, com o rótulo que o instalador procura.
func find(medium, label string) string {
	return fmt.Sprintf(`mkdir -p %[1]s; if [ -d %[2]s/%[3]s ]; then mount --bind %[2]s %[1]s; else mount -o ro /dev/disk/by-label/%[4]s %[1]s; fi`, mounted, medium, folder, label)
}

// Num pen drive para vários computadores a resposta é uma só: o que é de cada um entra depois que o escolhe.sh acha a ficha pela série.
const (
	benchHost = "patchd-novo"
	benchHash = "PATCHD_SENHA"
	benchSed  = "/tmp/patchd-ficha.sed"
	benchKS   = "/tmp/patchd-ficha.ks"
	benchName = "/tmp/patchd-nome"
	benchSum  = "/tmp/patchd-resumo" // o resumo da senha da conta
)

// choose monta o pen drive e, no de vários, põe a pasta da ficha deste computador no lugar dele: dali em diante os passos são os mesmos.
func (a Answer) choose(medium, label string) string {
	s := find(medium, label)
	if a.many {
		s += "; sh " + mounted + "/" + folder + "/escolhe.sh"
	}
	return s
}

func (a Answer) hash() string {
	if a.many {
		return benchHash
	}
	return a.PasswordHash
}

// last é o passo do agente, com o sistema novo no disco.
func (a Answer) last(target string) string {
	name := shellWord(a.Computer)
	if a.many {
		name = `"$(cat ` + benchName + `)"`
	}
	return "sh " + mounted + "/" + folder + "/agente.sh " + target + " " + name
}

// failed: o que roda quando o instalador para com erro.
func (a Answer) failed() string { return "sh " + mounted + "/" + folder + "/falhou.sh" }

// kickstartOwn: as linhas do ks.cfg que são de um computador só.
func (a Answer) kickstartOwn() string {
	s := fmt.Sprintf("network --hostname=%s\n", a.Computer)
	if a.Account != "" {
		s += fmt.Sprintf("user --name=%s --gecos=\"Equipe de TI\" --groups=wheel --iscrypted --password=%s\n", a.Account, a.PasswordHash)
	}
	return s
}

func (a Answer) check() string {
	s := "sh " + mounted + "/" + folder + "/" + wholeScript + " && sh " + mounted + "/" + folder + "/confere.sh"
	if a.WipeOnlyDisk {
		s += " " + onlyArg
	}
	return s
}

// ubuntu é o autoinstall do Subiquity (canonical-subiquity.readthedocs-hosted.com, "Autoinstall configuration reference").
func (a Answer) ubuntu() string {
	var b strings.Builder
	p := func(format string, args ...any) { fmt.Fprintf(&b, format+"\n", args...) }
	layout, variant := a.keyboard()
	p("#cloud-config")
	p("# Feito pelo patchd: as respostas do instalador do Ubuntu para o computador %s.", a.Computer)
	p("autoinstall:")
	p("  version: 1")
	p("  locale: %s", quoted(a.Language+".UTF-8"))
	p("  keyboard:")
	p("    layout: %s", quoted(layout))
	if variant != "" {
		p("    variant: %s", quoted(variant))
	}
	if a.TimeZone != "" {
		p("  timezone: %s", quoted(a.TimeZone))
	}
	var ask []string
	if a.Account != "" {
		p("  identity:")
		p("    hostname: %s", quoted(a.Computer))
		p("    realname: %s", quoted("Equipe de TI"))
		p("    username: %s", quoted(a.Account))
		p("    password: %s", quoted(a.hash()))
	} else {
		ask = append(ask, "identity")
	}
	if a.WipeOnlyDisk {
		p("  storage:")
		p("    layout:")
		p("      name: direct")
		p("      match:")
		p("        path: %s", quoted(diskTag))
	} else {
		ask = append(ask, "storage")
	}
	if len(ask) > 0 {
		p("  interactive-sections:")
		for _, s := range ask {
			p("    - %s", s)
		}
	}
	a.autoinstallMirror(p)
	p("  early-commands:")
	p("    - %s", quoted(a.choose("/cdrom", "CIDATA")))
	p("    - %s", quoted(a.check()))
	if a.many {
		p("    - %s", quoted("sed -i -f "+benchSed+" /autoinstall.yaml"))
	}
	if a.WipeOnlyDisk {
		p("    - %s", quoted(`sed -i "s|`+diskTag+`|$(cat /tmp/patchd-disco)|" /autoinstall.yaml`))
	}
	p("  late-commands:")
	p("    - %s", quoted(a.last("/target")))
	p("  error-commands:")
	p("    - %s", quoted(a.failed()))
	return b.String()
}

// kickstart é o ks.cfg do Anaconda (pykickstart.readthedocs.io).
func (a Answer) kickstart() string {
	var b strings.Builder
	p := func(format string, args ...any) { fmt.Fprintf(&b, format+"\n", args...) }
	layout, variant := a.keyboard()
	x := layout
	if variant != "" {
		x += " (" + variant + ")"
	}
	env := a.Environment
	if env == "" {
		env = DefaultEnvironment
	}
	p("# Feito pelo patchd: as respostas do instalador para o computador %s.", a.Computer)
	p("lang %s.UTF-8", a.Language)
	p("keyboard --xlayouts='%s'", x)
	if a.TimeZone != "" {
		p("timezone %s --utc", a.TimeZone)
	}
	p("rootpw --lock")
	if a.many {
		p("%%include %s", benchKS)
	} else {
		b.WriteString(a.kickstartOwn())
	}
	if a.Mirror != "" {
		p("%s", a.kickstartMirror())
	}
	p("eula --agreed")
	p("firstboot --disable")
	p("reboot")
	if a.WipeOnlyDisk {
		p("%%include /tmp/patchd-disco.ks")
	}
	p("")
	p("%%packages --ignoremissing")
	p("@^%s", env)
	p("%%end")
	p("")
	p("%%pre --erroronfail")
	p("%s", a.choose("/run/install/repo", "OEMDRV"))
	if a.Mirror != "" {
		p("sh %s/%s/espelho.sh || exit 1", mounted, folder)
	}
	p("%s || exit 1", a.check())
	if a.WipeOnlyDisk {
		p(`D=$(cat /tmp/patchd-disco)`)
		p(`printf 'ignoredisk --only-use=%%s\nclearpart --all --initlabel --drives=%%s\nautopart\n' "${D#/dev/}" "${D#/dev/}" > /tmp/patchd-disco.ks`)
	}
	p("%%end")
	p("")
	p("%%post --nochroot")
	p("%s", a.choose("/run/install/repo", "OEMDRV"))
	p("%s", a.last("/mnt/sysroot"))
	p("%%end")
	p("")
	p("%%onerror")
	p("%s", a.failed())
	p("%%end")
	return b.String()
}

// debian é o preseed do debian-installer (debian.org, "Automatizando a instalação usando pré-configuração").
func (a Answer) debian() string {
	var b strings.Builder
	p := func(format string, args ...any) { fmt.Fprintf(&b, format+"\n", args...) }
	layout, variant := a.keyboard()
	p("# Feito pelo patchd: as respostas do instalador do Debian para o computador %s.", a.Computer)
	p("d-i debian-installer/locale string %s.UTF-8", a.Language)
	p("d-i keyboard-configuration/xkb-keymap select %s", layout)
	if variant != "" {
		p("d-i keyboard-configuration/variantcode string %s", variant)
	}
	p("d-i netcfg/get_hostname string %s", strings.ToLower(a.Computer))
	p("d-i netcfg/hostname string %s", strings.ToLower(a.Computer))
	p("d-i netcfg/get_domain string")
	a.preseedMirror(p)
	p("d-i clock-setup/utc boolean true")
	if a.TimeZone != "" {
		p("d-i time/zone string %s", a.TimeZone)
	}
	p("d-i passwd/root-login boolean false")
	if a.Account != "" {
		p("d-i passwd/user-fullname string Equipe de TI")
		p("d-i passwd/username string %s", a.Account)
		p("d-i passwd/user-password-crypted password %s", a.hash())
	}
	// Logo antes do particionamento, e não na partida: aí a rede já está de pé, e o pen drive consegue perguntar se a autorização vale.
	early := a.choose("/cdrom", "PATCHD") + "; " + a.check()
	late := a.last("/target")
	if a.many {
		if a.Account != "" {
			early += `; debconf-set passwd/user-password-crypted "$(cat ` + benchSum + `)"`
		}
		// O instalador já deu o nome comum: o da ficha entra no sistema novo, antes da primeira partida.
		late = `N=$(cat ` + benchName + ` | tr A-Z a-z); echo $N > /target/etc/hostname; sed -i "s/` + benchHost + `/$N/g" /target/etc/hosts; ` + late
	}
	if a.WipeOnlyDisk {
		early += `; debconf-set partman-auto/disk "$(cat /tmp/patchd-disco)"; debconf-set grub-installer/bootdev "$(cat /tmp/patchd-disco)"`
	}
	// Só depois da conferência, e solto de tudo: o debconf conversa pela entrada e pela saída, e quem as segura trava o instalador.
	early += "; sh " + mounted + "/" + folder + "/vigia.sh </dev/null >/dev/null 2>&1 3>&- &"
	p("d-i partman/early_command string %s", early)
	if a.WipeOnlyDisk {
		p("d-i partman-auto/method string regular")
		p("d-i partman-auto/choose_recipe select atomic")
		p("d-i partman-partitioning/confirm_write_new_label boolean true")
		p("d-i partman/choose_partition select finish")
		p("d-i partman/confirm boolean true")
		p("d-i partman/confirm_nooverwrite boolean true")
		p("d-i partman-efi/non_efi_system boolean true")
	}
	p("d-i apt-setup/cdrom/set-first boolean false")
	p("popularity-contest popularity-contest/participate boolean false")
	p("tasksel tasksel/first multiselect standard, desktop, gnome-desktop")
	p("d-i grub-installer/only_debian boolean true")
	p("d-i finish-install/reboot_in_progress note")
	p("d-i preseed/late_command string %s", late)
	return b.String()
}

// debianMenu é o menu do pen drive do Debian: uma linha, que já diz ao instalador onde está a resposta.
func (a Answer) debianMenu(arch string) string {
	dir := "/install.amd"
	if arch == "arm64" {
		dir = "/install.a64"
	}
	return fmt.Sprintf(`# Feito pelo patchd: o menu do pen drive do computador %[1]s.
set default=0
set timeout=10
menuentry "Instalar o Debian: %[1]s" {
	linux %[2]s/vmlinuz auto=true priority=critical file=/cdrom/preseed.cfg ---
	initrd %[2]s/initrd.gz
}
`, a.Computer, dir)
}

// shellWord: um texto para o sh. O que chega aqui já passou pelo Validate.
func shellWord(s string) string { return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'" }
