package api

import (
	"context"
	"html/template"
	"slices"

	"github.com/tasantiago/patchd/internal/jobs"
	"github.com/tasantiago/patchd/internal/protocol"
)

// linuxPiece é o programa que falta num computador com Linux para o painel fazer alguma coisa nele, e o botão que o instala.
type linuxPiece struct {
	MachineID string
	Name      string // o programa
	Why       string // para que ele serve ali
	App       string // o da lista da TI, ou
	Package   string // o pacote, se a TI o tirou da lista,
	Source    string // por aqui: apt ou dnf
	Job       int64  // a instalação já pedida
}

// linuxReader: a sessão Wayland do GNOME oferece a imagem da tela, e quem a lê é outro programa.
var linuxReader = linuxPiece{Name: "leitor da tela do GNOME", Why: "o programa que lê a imagem que o GNOME oferece no Wayland", App: "leitor-da-tela"}

// linuxPieces: a capacidade que o agente só anuncia com o programa, e o programa.
var linuxPieces = map[string]linuxPiece{
	protocol.CapabilityScreen:    {Name: "zenity", Why: "o programa que mostra a pergunta na tela", App: "zenity", Package: "zenity"},
	protocol.CapabilityIsolate:   {Name: "nftables", Why: "o programa que corta a rede no Linux", Package: "nftables"},
	protocol.CapabilityTempAdmin: {Name: "sudo", Why: "o programa que dá a permissão no Linux", Package: "sudo"},
}

// linuxLack: o que falta neste computador para a capacidade. nil: não falta nada, não é um Linux, ou o agente é anterior e não diria.
func (a *api) linuxLack(ctx context.Context, id string, caps []string, capability string) (*linuxPiece, error) {
	p, ok := linuxPieces[capability]
	if !ok || a.jobKey == nil || slices.Contains(caps, capability) || !slices.Contains(caps, protocol.CapabilityLinuxInstall) {
		return nil, nil
	}
	return a.linuxPiece(ctx, id, p)
}

// linuxPiece completa a peça para este computador.
func (a *api) linuxPiece(ctx context.Context, id string, p linuxPiece) (*linuxPiece, error) {
	p.MachineID = id
	if _, ok := a.linuxAppByID(p.App); !ok {
		p.App = ""
	}
	name := p.App
	if p.App == "" && p.Package != "" {
		inv, _, err := a.store.LatestInventory(ctx, id)
		if err != nil {
			return nil, err
		}
		p.Source = map[string]string{"dpkg": "apt", "rpm": "dnf"}[jobs.SourcesOf(inv.Software).Manager]
		if q, err := typedInstall(p.Source, p.Package); err == nil {
			name = installName(q)
		}
	}
	open, err := a.openInstalls(ctx, id)
	if err != nil {
		return nil, err
	}
	p.Job = open[name]
	return &p, nil
}

func init() {
	template.Must(pages.New("peca-linux").Parse(`{{define "peca-linux"}}{{with .}}<p class="muted">Indisponível: falta o {{.Name}}, {{.Why}}.{{if .Job}} A instalação já foi pedida: <a href="/painel/maquinas/{{.MachineID}}?aba=tarefas">job {{.Job}}</a>.{{end}}</p>
{{if and (not .Job) (or .App .Source)}}<form class="acao" method="post" action="/painel/maquinas/{{.MachineID}}/software/instalar">{{if .App}}<input type="hidden" name="app" value="{{.App}}">{{else}}<input type="hidden" name="origem" value="{{.Source}}"><input type="hidden" name="pacote" value="{{.Package}}">{{end}}<button type="submit">Instalar o {{.Name}}</button></form>{{end}}{{end}}{{end}}`))
}
