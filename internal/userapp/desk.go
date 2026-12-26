package userapp

import (
	"strings"

	"github.com/tasantiago/patchd/internal/protocol"
)

// O sistema de chamados da instituição (docs/itsm.md). A Central não recebe nada: leva a pessoa ao lugar
// que ela já conhece, com os dados do computador prontos para copiar.
type deskPage struct {
	Name, URL, Text string
	Found           bool // o texto conta o que foi conferido em Resolver um problema
	Filled          bool // e o endereço já o leva
}

func web(address string) bool {
	return strings.HasPrefix(address, "https://") || strings.HasPrefix(address, "http://")
}

func (a *App) deskOf(d *protocol.ServiceDesk) *deskPage {
	if d == nil || !web(d.URL) {
		return nil
	}
	p := &deskPage{Name: clip(d.Name, 60), URL: d.URL}
	if p.Text, _ = a.solveText(); p.Text != "" {
		p.Found, p.Text = true, p.Text+"\n"
	}
	for _, f := range d.Facts {
		p.Text += f.Label + ": " + f.Value + "\n"
	}
	if web(d.Fill) && p.Text != "" { // é a Central que põe o texto: ele não passa pelo servidor
		p.URL, p.Filled = protocol.DeskFill(d.Fill, p.Text), p.Found
	}
	return p
}

const deskTmpl = `{{define "chamado"}}{{with .Desk}}<section><h1>Precisa de ajuda?</h1>
<p>O atendimento da equipe de TI é pelo <b>{{.Name}}</b>.</p>
<p class="botoes"><a class="btn" href="{{.URL}}" target="_blank" rel="noopener noreferrer">Abrir o {{.Name}}</a></p>
{{if .Found}}<h2>O que já foi conferido, para a descrição</h2>{{else if .Text}}<h2>Se pedirem os dados do computador</h2>{{end}}{{template "copiar" .}}</section>{{end}}{{end}}
{{define "copiar"}}{{if .Text}}<p class="nota">Clique no texto para selecionar tudo. Copie com <kbd>Ctrl+C</kbd> ou <kbd>⌘C</kbd> no Mac.</p><pre class="copiar">{{.Text}}</pre>{{end}}{{end}}`
