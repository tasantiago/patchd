package api

import (
	"html/template"
	"net/http"
)

// Inventário › Acesso remoto: a supervisão da Tela remota do patchd (docs/tela-remota.md), as
// sessões abertas agora em todo o parque, para qualquer admin encerrar. (Até 11/12/2026 a
// página mostrava também o RustDesk de cada máquina; o RustDesk saiu do patchd.)

type remoteFleetView struct {
	pageBase
	ScreenOn bool
	Screens  []screenRow
}

func (a *api) remoteFleetPage(w http.ResponseWriter, r *http.Request) {
	v := remoteFleetView{pageBase: a.base(r, "Acesso remoto", "inventario")}
	if v.Admin {
		v.ScreenOn, v.Screens = a.screenOn(), a.screenRows(r)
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
{{template "fim"}}`))
