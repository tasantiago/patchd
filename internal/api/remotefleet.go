package api

import (
	"html/template"
	"net/http"

	"github.com/tasantiago/patchd/internal/store"
)

// Inventário › Acesso remoto: a supervisão da Tela remota do patchd (docs/tela-remota.md), as
// sessões abertas agora em todo o parque, para qualquer admin encerrar. (Até 11/12/2026 a
// página mostrava também o RustDesk de cada máquina; o RustDesk saiu do patchd.)

type remoteFleetView struct {
	pageBase
	ScreenOn bool
	Screens  []screenRow
	// As conversas antes do acesso (docs/conversa.md), para o atendimento.
	Talks store.TalkCounts
	Open  []talkOpenRow
}

type talkOpenRow struct {
	talkRow
	MachineID, Name string
}

// remoteTalks preenche as conversas dos últimos 30 dias e as abertas agora.
func (a *api) remoteTalks(r *http.Request, v *remoteFleetView) (err error) {
	s, _ := SessionFrom(r.Context())
	if v.Talks, err = a.store.CountTalks(r.Context(), a.now().Add(-store.TalkRetention)); err != nil {
		return err
	}
	l, err := a.store.Talks(r.Context(), store.TalkFilter{Open: true})
	for _, t := range l {
		if a.idleTalk(t) {
			continue
		}
		row := talkOpenRow{talkRow: a.talkRow(t, s.Username), MachineID: t.MachineID, Name: t.Hostname}
		if row.Name == "" {
			row.Name = short(t.MachineID)
		}
		v.Open = append(v.Open, row)
	}
	return err
}

func (a *api) remoteFleetPage(w http.ResponseWriter, r *http.Request) {
	v := remoteFleetView{pageBase: a.base(r, "Acesso remoto", "inventario")}
	if v.Admin {
		v.ScreenOn, v.Screens = a.screenOn(), a.screenRows(r)
	}
	if v.Support {
		if err := a.remoteTalks(r, &v); err != nil {
			a.internalError(w, r, "ler as conversas", err)
			return
		}
	}
	a.render(w, r, http.StatusOK, "acesso-remoto-frota", v)
}

var _ = template.Must(pages.New("acesso-remoto-frota").Parse(`{{template "topo" .}}
<h1>Inventário <span class="muted">› Acesso remoto</span></h1>
{{template "inventario-abas" "acesso"}}
{{if not .Admin}}<div class="card"><p class="vazio">O acesso remoto é a Tela remota do patchd, na página de cada máquina, com o aceite de quem está nela. As sessões abertas aparecem aqui para os administradores.</p></div>
{{else}}<div class="card" id="tela-sessoes"><div class="card-cab"><h2>Tela remota: sessões abertas agora</h2><span class="muted">supervisão: qualquer admin encerra</span></div>
{{if .Screens}}<div class="tabela"><table><thead><tr><th>Máquina</th><th>Quem</th><th>Modo</th><th>Situação</th><th>Desde</th><th>Até</th><th>Motivo</th><th></th></tr></thead>
<tbody>{{range .Screens}}<tr><td><a href="/painel/maquinas/{{.MachineID}}#tela-remota">{{.Name}}</a></td><td>{{.Admin}}</td><td>{{.Mode}}</td><td>{{.State}}</td><td>{{.Since}}</td><td>{{.Until}}</td><td>{{.Reason}}</td>
<td><form method="post" action="/painel/inventario/acesso-remoto/tela/{{.ID}}/encerrar"><button class="perigo" type="submit">Encerrar</button></form></td></tr>{{end}}</tbody></table></div>
{{else}}<p class="vazio">Nenhuma sessão da Tela remota aberta agora.{{if not .ScreenOn}} A Tela remota está desligada: liga em <a href="/painel/configuracao?aba=parametros">Configuração › Parâmetros › Acesso remoto</a> (docs/tela-remota.md).{{end}}</p>{{end}}
<p class="muted">Cada sessão começa na página da máquina e só abre com o aceite de quem está nela.</p></div>{{end}}
{{if .Support}}<div class="card" id="conversas"><div class="card-cab"><h2>Conversas antes do acesso</h2><span class="muted">{{.Talks.Total}} nos últimos 30 dias</span></div>
{{if .Talks.Total}}<ul class="kpis"><li><div class="kpi"><span class="kpi-rot">Resolvidas sem acessar</span><span class="kpi-val">{{.Talks.Solved}}</span><span class="kpi-sub">só conversando</span></div></li><li><div class="kpi"><span class="kpi-rot">Seguiram para o acesso</span><span class="kpi-val">{{.Talks.Accessed}}</span><span class="kpi-sub">a pessoa autorizou</span></div></li><li><div class="kpi"><span class="kpi-rot">Sem resposta</span><span class="kpi-val">{{.Talks.Silent}}</span><span class="kpi-sub">a pessoa não escreveu</span></div></li></ul>
{{else}}<p class="vazio">Nenhuma conversa ainda. Ela começa na página do computador, em <b>Conversar com a pessoa</b>.</p>{{end}}
{{if .Open}}<h3>Abertas agora</h3><div class="tabela"><table><thead><tr><th>Computador</th><th>Com quem</th><th>Quem abriu</th><th>Desde</th><th></th></tr></thead>
<tbody>{{range .Open}}<tr><td><a href="/painel/maquinas/{{.MachineID}}#conversa">{{.Name}}</a></td><td>{{.Person}}</td><td>{{.By}}</td><td>{{.When}}</td><td><a href="{{.Href}}">{{if .Mine}}Continuar{{else}}Acompanhar{{end}}</a></td></tr>{{end}}</tbody></table></div>{{end}}</div>{{end}}
{{template "fim"}}`))
