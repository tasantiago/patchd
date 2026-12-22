package userapp

import (
	"strings"

	"github.com/tasantiago/patchd/internal/protocol"
)

// O sistema de chamados da instituição (docs/itsm.md). A Central não recebe nada: leva a pessoa ao lugar
// que ela já conhece, com os dados do computador prontos para copiar.
type deskPage struct{ Name, URL, Text string }

func deskOf(d *protocol.ServiceDesk) *deskPage {
	if d == nil || !strings.HasPrefix(d.URL, "https://") && !strings.HasPrefix(d.URL, "http://") {
		return nil
	}
	p := &deskPage{Name: clip(d.Name, 60), URL: d.URL}
	for _, f := range d.Facts {
		p.Text += f.Label + ": " + f.Value + "\n"
	}
	return p
}

const deskTmpl = `{{define "chamado"}}{{with .Desk}}<section><h1>Precisa de ajuda?</h1>
<p>O atendimento da equipe de TI é pelo <b>{{.Name}}</b>.</p>
<p class="botoes"><a class="btn" href="{{.URL}}" target="_blank" rel="noopener noreferrer">Abrir o {{.Name}}</a></p>
{{if .Text}}<h2>Se pedirem os dados do computador</h2><p class="nota">Um clique seleciona tudo; Ctrl+C copia (⌘C no Mac).</p><pre class="copiar">{{.Text}}</pre>{{end}}</section>{{end}}{{end}}`
