package userapp

import (
	"html/template"

	"github.com/tasantiago/patchd/internal/protocol"
)

// Atualizações do sistema pela Central do Linux: os pacotes que a TI já aprovou e a busca deste computador mostra pendentes. O botão só pede;
// quem decide o que instalar é o servidor, na hora. O computador não reinicia sozinho.

type osView struct {
	Updates []protocol.SelfServiceOSUpdate
	Total   int
	More    int // as que não couberam na lista
	Waiting int
	JobID   int64
	Problem string
	ScanAt  string
	Exploit int // quantas, das da lista, corrigem falha com exploração conhecida
}

func (a *App) osView(st *protocol.SelfServiceOSState) *osView {
	if st == nil {
		return nil
	}
	v := &osView{Updates: st.Updates, Total: st.Total, More: max(st.Total-len(st.Updates), 0), Waiting: st.Waiting, JobID: st.JobID, Problem: st.Problem}
	if st.ScanAt != nil {
		v.ScanAt = st.ScanAt.In(a.loc()).Format("02/01 15:04")
	}
	for _, u := range st.Updates {
		if u.Exploited {
			v.Exploit++
		}
	}
	return v
}

// ready: há o que instalar agora.
func osReady(st *protocol.SelfServiceOSState) bool {
	return st != nil && st.Total > 0 && st.JobID == 0 && st.Problem == ""
}

var _ = template.Must(pageTmpl.New("sistema").Parse(`{{with .OS}}<section id="sistema" class="windows"><div class="cab"><h2>Sistema</h2>
{{if and .Total (not .JobID) (not .Problem)}}<form method="post" action="{{$.Base}}pedir"><input type="hidden" name="action" value="sistema"><button type="submit">Instalar atualizações do sistema ({{.Total}})</button></form>{{end}}</div>
{{if .JobID}}<p class="aviso andamento" role="status"><span class="gira" aria-hidden="true"></span>As atualizações do sistema estão sendo instaladas neste computador (pedido nº {{.JobID}}). Você pode continuar trabalhando. Esta página se atualiza sozinha.</p>
{{else if .Problem}}<p class="vazio">O instalador de programas deste computador precisa de um conserto da equipe de TI. Até lá, nada se atualiza por aqui.</p>
{{else if .Total}}<p>{{if eq .Total 1}}Uma atualização aprovada{{else}}{{.Total}} atualizações aprovadas{{end}} pela TI.{{if .Exploit}} <b>{{if eq .Exploit 1}}Uma corrige{{else}}{{.Exploit}} corrigem{{end}} falha com exploração conhecida: instale assim que puder.</b>{{end}}</p>
<details class="responder"><summary>Ver a lista</summary><ul class="lista">{{range .Updates}}<li><div><strong>{{.Name}}</strong><span class="ver">{{with .Installed}}{{.}} → {{end}}<b>{{.Target}}</b></span></div>{{if .Exploited}}<span class="selo atencao">corrige falha já explorada</span>{{end}}</li>{{end}}</ul>{{if .More}}<p class="nota">E mais {{.More}}.</p>{{end}}</details>
<p class="nota">A instalação roda em segundo plano e leva alguns minutos. O computador não reinicia sozinho: se precisar, a aba Reinício deixa você escolher a hora.</p>
{{else if .Waiting}}<p class="vazio">{{if eq .Waiting 1}}Uma atualização do sistema aguarda{{else}}{{.Waiting}} atualizações do sistema aguardam{{end}} a liberação da equipe de TI.</p>
{{else}}<p class="vazio">✓ O sistema está em dia{{if .ScanAt}} (busca de {{.ScanAt}}){{end}}.</p>{{end}}
</section>{{end}}`))
