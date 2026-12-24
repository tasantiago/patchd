package protocol

import (
	"regexp"

	"github.com/tasantiago/patchd/internal/texto"
)

// LinuxState (docs/linux.md) é o que só existe num Linux, no estado de cada check-in: o que a TI precisa saber para cuidar dele de longe.
type LinuxState struct {
	// Base: de que Ubuntu ou Debian esta distribuição é feita, pelo codinome: "ubuntu/noble", "debian/trixie". As correções dela são as dele. Vazio: é o
	// próprio Ubuntu ou Debian, ou não vem de nenhum dos dois.
	Base string `json:"base,omitempty"`
	// SupportEnd: o dia (AAAA-MM-DD) em que a versão da distribuição deixa de receber correções, como o próprio sistema diz. Vazio: ele não
	// diz, e o servidor usa a tabela dele.
	SupportEnd string `json:"support_end,omitempty"`
	// ExtendedEnd: o prazo estendido (o Ubuntu Pro, o LTS do Debian).
	ExtendedEnd string `json:"extended_end,omitempty"`
	// Pro: o Ubuntu Pro está ligado neste computador. null: não é Ubuntu, ou não deu para ler.
	Pro *bool `json:"pro,omitempty"`
	// Desktop: a área de trabalho ("GNOME", "KDE Plasma"). Vazio: não tem (um servidor).
	Desktop string `json:"desktop,omitempty"`
	// Display: LinuxX11 ou LinuxWayland, da sessão que está na tela agora. Vazio: ninguém.
	Display string `json:"display,omitempty"`
	// ScreenBlock: por que a sessão de agora não deixa a TI ver a tela (docs/tela-remota.md): um dos ScreenBlock*. Vazio: deixa, ou ninguém
	// está na tela.
	ScreenBlock string `json:"screen_block,omitempty"`
	// CanTell: o computador tem como mostrar um aviso na tela (o zenity). null: sem área de trabalho.
	CanTell *bool `json:"can_tell,omitempty"`
	// Domain: o domínio em que o computador está ("exemplo.local"), e quem cuida do login: sssd ou winbind.
	Domain   string `json:"domain,omitempty"`
	DomainBy string `json:"domain_by,omitempty"`
	// Packages: o que está quebrado no gerenciador de pacotes, e trava toda instalação e atualização. null: nada, ou não deu para ler.
	Packages *LinuxPackageTrouble `json:"packages,omitempty"`
}

// LinuxPackageTrouble: Broken, os pacotes que ficaram pela metade; Missing, quantas dependências faltam; Problem, o que o gerenciador
// respondeu quando a lista dele nem abre.
type LinuxPackageTrouble struct {
	Broken  []string `json:"broken,omitempty"`
	Missing int      `json:"missing,omitempty"`
	Problem string   `json:"problem,omitempty"`
}

// O que desenha a tela de um Linux.
const (
	LinuxX11     = "x11"
	LinuxWayland = "wayland"
)

// Os motivos do ScreenBlock.
const (
	ScreenBlockWayland = "wayland"   // Wayland de outra área de trabalho: só o do GNOME deixa
	ScreenBlockReader  = "gstreamer" // Wayland do GNOME, e falta quem lê a imagem
)

// MaxLinuxBroken: quantos pacotes pela metade o agente informa.
const MaxLinuxBroken = 10

// linuxBase: "ubuntu/noble", "debian/trixie".
var linuxBase = regexp.MustCompile(`^(ubuntu|debian)/[a-z]{3,20}$`)

var isoDay = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}$`)

// normalize corta o que passa dos limites: o estado vem da máquina.
func (l *LinuxState) normalize() {
	if l == nil {
		return
	}
	for _, d := range []*string{&l.SupportEnd, &l.ExtendedEnd} {
		if !isoDay.MatchString(*d) {
			*d = ""
		}
	}
	if !linuxBase.MatchString(l.Base) {
		l.Base = ""
	}
	if l.Display != LinuxX11 && l.Display != LinuxWayland {
		l.Display = ""
	}
	if l.ScreenBlock != ScreenBlockWayland && l.ScreenBlock != ScreenBlockReader {
		l.ScreenBlock = ""
	}
	l.Desktop, l.Domain, l.DomainBy = texto.Clip(oneLine(l.Desktop), 60), texto.Clip(oneLine(l.Domain), 253), texto.Clip(oneLine(l.DomainBy), 20)
	if p := l.Packages; p != nil {
		p.Broken, p.Missing, p.Problem = clipTexts(p.Broken, MaxLinuxBroken, 200), min(max(p.Missing, 0), 10000), texto.Clip(oneLine(p.Problem), 300)
		if len(p.Broken) == 0 && p.Missing == 0 && p.Problem == "" {
			l.Packages = nil
		}
	}
}
