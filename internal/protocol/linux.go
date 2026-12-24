package protocol

import (
	"regexp"

	"github.com/tasantiago/patchd/internal/texto"
)

// LinuxState (docs/linux.md) é o que só existe num Linux, no estado de cada check-in: o que a TI precisa saber para cuidar dele de longe.
type LinuxState struct {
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

// MaxLinuxBroken: quantos pacotes pela metade o agente informa.
const MaxLinuxBroken = 10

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
	if l.Display != LinuxX11 && l.Display != LinuxWayland {
		l.Display = ""
	}
	l.Desktop, l.Domain, l.DomainBy = texto.Clip(oneLine(l.Desktop), 60), texto.Clip(oneLine(l.Domain), 253), texto.Clip(oneLine(l.DomainBy), 20)
	if p := l.Packages; p != nil {
		p.Broken, p.Missing, p.Problem = clipTexts(p.Broken, MaxLinuxBroken, 200), min(max(p.Missing, 0), 10000), texto.Clip(oneLine(p.Problem), 300)
		if len(p.Broken) == 0 && p.Missing == 0 && p.Problem == "" {
			l.Packages = nil
		}
	}
}
