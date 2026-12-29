package api

import (
	"cmp"
	"io"
	"time"

	"github.com/tasantiago/patchd/internal/linuxmedia"
	"github.com/tasantiago/patchd/internal/provision"
	"github.com/tasantiago/patchd/internal/winmedia"
)

// installer é o contrato de um instalador: o que ele sabe fazer, como se confere uma imagem dele e como se monta o pen drive. O resto do módulo (fichas,
// autorização, páginas, sinais) não sabe qual é qual: um instalador novo é uma linha aqui e uma em provision.Kinds. Os quatro passam pelos mesmos testes
// (provisioninstaller_internal_test.go).
type installer struct {
	goos   string // o agente que vai junto
	format string // e o pacote dele: msi, deb ou rpm
	where  string // para onde vão os arquivos
	domain bool   // o pen drive põe no domínio
	check  func(i provision.Image) error
	kit    func(d kitRequest) (kit mediaKit, problem string)
	bench  func(kits []mediaKit, at time.Time) mediaBench
}

// mediaKit é o pen drive de um computador.
type mediaKit interface {
	Put(agent []byte)
	Write(w io.Writer) error
	// Preview: os arquivos do pacote, em texto, sem o agente.
	Preview() ([][2]string, error)
}

// mediaBench é um pen drive para vários.
type mediaBench interface {
	Check() error
	Write(w io.Writer, agent func(i int) ([]byte, error)) error
}

// kitRequest é tudo o que um instalador precisa para montar o pen drive de uma ficha.
type kitRequest struct {
	order           provision.Order
	image           provision.Image
	wipe            bool
	join            []byte
	password, token string
	until           string    // o prazo da autorização, por extenso
	limit           time.Time // e na hora local
	now             time.Time
	zone            string // "America/Porto_Velho"
	signal, format  string // o endereço dos sinais; o pacote do agente
	ca              []byte
}

var installers = map[string]installer{
	provision.KindWindows: {goos: "windows", format: "msi", where: "Copie-os para a raiz do pen drive oficial do Windows.", domain: true, check: checkWindowsImage, kit: windowsKit, bench: windowsBench},
	provision.KindUbuntu: {goos: "linux", format: "deb", where: "Copie-os para um segundo pen drive em FAT32, com o rótulo CIDATA, que fica ao lado do de instalação.",
		check: checkLinuxImage, kit: linuxKit, bench: linuxBench},
	provision.KindKickstart: {goos: "linux", format: "rpm", where: "Copie-os para um segundo pen drive em FAT32, com o rótulo OEMDRV, que fica ao lado do de instalação.",
		check: func(i provision.Image) error {
			return cmp.Or(checkLinuxImage(i), linuxmedia.CheckEnvironment(i.Edition))
		}, kit: linuxKit, bench: linuxBench},
	provision.KindDebian: {goos: "linux", format: "deb", where: "Copie-os para a raiz do pen drive do Debian, gravado em FAT32.", check: checkLinuxImage, kit: linuxKit, bench: linuxBench},
}

func checkWindowsImage(i provision.Image) error {
	if i.Answer.KMS {
		if _, ok := winmedia.KMSKey(i.Edition); !ok {
			return errNoVolumeKey(i.Edition)
		}
	}
	return cmp.Or(winmedia.CheckDomain(i.Answer.Domain, i.Answer.Unit), winmedia.CheckAccount(i.Answer.Account))
}

func checkLinuxImage(i provision.Image) error {
	return cmp.Or(linuxmedia.CheckAccount(i.Answer.Account), linuxmedia.CheckMirror(linuxmedia.Family(i.Kind), i.Answer.Mirror))
}

// windowsKit: o que se responde ao instalador da Microsoft.
func windowsKit(d kitRequest) (mediaKit, string) {
	o, i := d.order, d.image
	answer := winmedia.Answer{Arch: i.Arch, Computer: o.Hostname, Language: cmp.Or(i.Answer.Language, "pt-BR"), Region: "pt-BR", Keyboard: cmp.Or(i.Answer.Keyboard, winmedia.Keyboards[0].ID),
		TimeZone: winmedia.TimeZone(d.zone), Edition: i.Edition, Account: i.Answer.Account, Password: d.password, WipeDisk0: d.wipe}
	if i.Answer.Own {
		answer.Index = i.Answer.Index // no .wim da casa, o nome é o que quem capturou escreveu; o número, quase sempre 1
	}
	if i.Answer.KMS {
		if answer.Key, _ = winmedia.KMSKey(i.Edition); answer.Key == "" {
			return nil, "a imagem pede a ativação por volume, e a edição dela não tem uma chave conhecida"
		}
	}
	return &winmedia.Kit{Answer: answer, Order: o.ID, Tombo: o.Tombo, Serial: o.Serial, Image: i.Name, Source: i.Source, SHA256: i.SHA256, Own: i.Answer.Own, Expiry: d.until, Until: d.limit, At: d.now, Disks: diskModels(o.Disks),
		Signal: d.signal, Token: d.token, CA: d.ca, Join: d.join, Domain: i.Answer.Domain}, ""
}

func linuxKit(d kitRequest) (mediaKit, string) {
	o, i := d.order, d.image
	answer := linuxmedia.Answer{Family: linuxmedia.Family(i.Kind), Computer: o.Hostname, TimeZone: cmp.Or(d.zone, "Etc/UTC"), Account: i.Answer.Account, Mirror: i.Answer.Mirror, WipeOnlyDisk: d.wipe}
	if answer.Language, answer.Keyboard = linuxmedia.FromScreen(i.Answer.Language, i.Answer.Keyboard); i.Kind == provision.KindKickstart {
		answer.Environment = i.Edition
	}
	if d.password != "" {
		answer.PasswordHash = linuxmedia.HashPassword(d.password)
	}
	return &linuxmedia.Kit{Answer: answer, Password: d.password, Order: o.ID, Tombo: o.Tombo, Serial: o.Serial, Image: i.Name, Source: i.Source, SHA256: i.SHA256, Expiry: d.until, Until: d.limit,
		Format: d.format, Arch: i.Arch, At: d.now, Signal: d.signal, Token: d.token, CA: d.ca}, ""
}

func windowsBench(kits []mediaKit, at time.Time) mediaBench {
	b := winmedia.Bench{At: at}
	for _, k := range kits {
		b.Kits = append(b.Kits, *k.(*winmedia.Kit))
	}
	return b
}

func linuxBench(kits []mediaKit, at time.Time) mediaBench {
	b := linuxmedia.Bench{At: at}
	for _, k := range kits {
		b.Kits = append(b.Kits, *k.(*linuxmedia.Kit))
	}
	return b
}
