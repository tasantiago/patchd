package api

import (
	"cmp"
	"html/template"
	"net/http"
	"net/url"
	"slices"
	"strings"

	"github.com/tasantiago/patchd/internal/protocol"
)

// Inventário › Acesso remoto (docs/acesso-remoto.md, seção 8): o RustDesk de todas as
// máquinas numa página — as prontas, as sem RustDesk, as com erro e as com senha temporária
// aberta —, para achar o que falta sem abrir máquina por máquina.

// As situações da frota (a mesma ordem dos indicadores).
const (
	remoteOpen    = "senha"  // senha temporária valendo
	remoteReadyS  = "pronto" // pronto, com aceite na tela
	remoteMissing = "sem-rustdesk"
	remoteError   = "erro"
	remoteWaiting = "aguardando" // agente novo, ainda sem conferir
	remoteOldAgnt = "agente"     // Windows com agente anterior
)

var remoteSituations = []struct{ Key, Label string }{
	{remoteOpen, "Senha temporária aberta"}, {remoteReadyS, "Prontas"}, {remoteMissing, "Sem RustDesk"},
	{remoteError, "Com erro"}, {remoteWaiting, "Aguardando o agente"}, {remoteOldAgnt, "Agente anterior"},
}

type remoteFleetRow struct {
	MachineID, Name, OS, Situation, Label string
	IDText, Detail, Checked               string
	ViaRelay                              bool
}

type remoteFleetView struct {
	pageBase
	On     bool
	Counts []remoteFleetCount
	Rows   []remoteFleetRow
	Filter string
	Q      string
	More   int
	Relay  bool // o servidor pelo relé está configurado
	Total  int
	// A Tela remota (screen.go): as sessões abertas agora, para os admins (supervisão).
	ScreenOn bool
	Screens  []screenRow
}

type remoteFleetCount struct {
	Key, Label, Href string
	N                int
	Active           bool
}

// remoteFleetMax: as linhas da página (o resto, pelo filtro e pela busca).
const remoteFleetMax = 500

func (a *api) remoteFleetPage(w http.ResponseWriter, r *http.Request) {
	v := remoteFleetView{pageBase: a.base(r, "Acesso remoto", "inventario")}
	q := r.URL.Query()
	v.Filter, v.Q = q.Get("situacao"), strings.TrimSpace(q.Get("q"))
	if v.Admin {
		v.ScreenOn, v.Screens = a.screenOn(), a.screenRows(r)
	}
	cfg := a.remoteAccess()
	if cfg == nil || a.compliance == nil {
		a.render(w, r, http.StatusOK, "acesso-remoto-frota", v)
		return
	}
	v.On, v.Relay = true, cfg.Relay != ""
	ctx := r.Context()
	fleet, err := a.compliance.Fleet(ctx)
	if err != nil {
		a.internalError(w, r, "avaliar o parque", err)
		return
	}
	states, err := a.store.RemoteAccessStates(ctx)
	if err != nil {
		a.internalError(w, r, "ler o acesso remoto das máquinas", err)
		return
	}
	capable, err := a.store.MachinesWithCapability(ctx, protocol.CapabilityRemoteAccess)
	if err != nil {
		a.internalError(w, r, "ler as capacidades", err)
		return
	}
	counts := map[string]int{}
	var rows []remoteFleetRow
	now := a.now()
	for _, m := range fleet.Machines {
		st, has := states[m.MachineID]
		_, isCapable := slices.BinarySearch(capable, m.MachineID)
		if !has && !strings.HasPrefix(m.OS, "Windows") {
			continue // só o agente do Windows configura o RustDesk
		}
		row := remoteFleetRow{MachineID: m.MachineID, Name: dash(m.Hostname), OS: dash(m.OS)}
		switch {
		case !has && isCapable:
			row.Situation, row.Detail = remoteWaiting, "o agente confere no próximo check-in"
		case !has:
			row.Situation, row.Detail = remoteOldAgnt, "atualize o agente"
		case st.UnattendedUntil != nil && st.UnattendedUntil.After(now) && remoteReady(&st, *cfg):
			row.Situation, row.Detail = remoteOpen, "até "+a.stamp(*st.UnattendedUntil)+": conexão sem aceite na tela"
		case remoteReady(&st, *cfg):
			row.Situation = remoteReadyS
		case !st.Installed && st.Error == "":
			row.Situation, row.Detail = remoteMissing, "instale pela Central, campanha ou padronização"
		default:
			row.Situation, row.Detail = remoteError, st.Error
			if row.Detail == "" {
				row.Detail = "o RustDesk ainda está com outro servidor"
			}
		}
		if has {
			row.IDText, row.ViaRelay = rustDeskIDText(st.ID), st.ViaRelay
			if !st.CheckedAt.IsZero() {
				row.Checked = a.stamp(st.CheckedAt)
			}
		}
		counts[row.Situation]++
		if v.Filter != "" && row.Situation != v.Filter {
			continue
		}
		if v.Q != "" && !strings.Contains(strings.ToLower(row.Name+" "+row.IDText+" "+row.MachineID), strings.ToLower(v.Q)) {
			continue
		}
		rows = append(rows, row)
	}
	for _, s := range remoteSituations {
		c := remoteFleetCount{Key: s.Key, Label: s.Label, N: counts[s.Key], Active: v.Filter == s.Key}
		qv := url.Values{"situacao": {s.Key}}
		if v.Q != "" {
			qv.Set("q", v.Q)
		}
		c.Href = "/painel/inventario/acesso-remoto?" + qv.Encode()
		v.Counts = append(v.Counts, c)
		v.Total += c.N
	}
	order := map[string]int{}
	for i, s := range remoteSituations {
		order[s.Key] = i
	}
	slices.SortFunc(rows, func(x, y remoteFleetRow) int {
		return cmp.Or(cmp.Compare(order[x.Situation], order[y.Situation]), cmp.Compare(strings.ToLower(x.Name), strings.ToLower(y.Name)))
	})
	for i := range rows {
		rows[i].Label = remoteSituations[order[rows[i].Situation]].Label
	}
	if len(rows) > remoteFleetMax {
		v.More, rows = len(rows)-remoteFleetMax, rows[:remoteFleetMax]
	}
	v.Rows = rows
	a.render(w, r, http.StatusOK, "acesso-remoto-frota", v)
}

var _ = template.Must(pages.New("acesso-remoto-frota").Parse(`{{template "topo" .}}
<h1>Inventário <span class="muted">› Acesso remoto</span></h1>
{{template "inventario-abas" "acesso"}}
{{if or .Screens .ScreenOn}}<div class="card" id="tela-sessoes"><div class="card-cab"><h2>Tela remota: sessões abertas agora</h2><span class="muted">supervisão: qualquer admin encerra</span></div>
{{if .Screens}}<div class="tabela"><table><thead><tr><th>Máquina</th><th>Quem</th><th>Modo</th><th>Situação</th><th>Desde</th><th>Até</th><th>Motivo</th><th></th></tr></thead>
<tbody>{{range .Screens}}<tr><td><a href="/painel/maquinas/{{.MachineID}}#tela-remota">{{.Name}}</a></td><td>{{.Admin}}</td><td>{{.Mode}}</td><td>{{.State}}</td><td>{{.Since}}</td><td>{{.Until}}</td><td>{{.Reason}}</td>
<td><form method="post" action="/painel/inventario/acesso-remoto/tela/{{.ID}}/encerrar"><button class="perigo" type="submit">Encerrar</button></form></td></tr>{{end}}</tbody></table></div>
{{else}}<p class="vazio">Nenhuma sessão da Tela remota aberta agora.</p>{{end}}</div>{{end}}
{{if not .On}}<div class="card"><p class="vazio">O acesso remoto pelo RustDesk está desligado. {{if .Admin}}Preencha o servidor e a chave em <a href="/painel/configuracao?aba=parametros">Configuração › Parâmetros › Acesso remoto</a> (docs/acesso-remoto.md).{{else}}Um administrador liga em Configuração › Parâmetros.{{end}}</p></div>
{{else}}<ul class="kpis">{{range .Counts}}<li><a class="kpi{{if .Active}} ativa{{end}}" href="{{.Href}}"><span class="kpi-rot">{{.Label}}</span><span class="kpi-val">{{.N}}</span></a></li>{{end}}</ul>
<div class="card"><div class="card-cab"><h2>Máquinas</h2><span class="muted">{{.Total}} máquina(s) Windows{{if .Relay}} · fora da rede pelo relé{{end}}</span></div>
<form class="busca" method="get" action="/painel/inventario/acesso-remoto">{{if .Filter}}<input type="hidden" name="situacao" value="{{.Filter}}">{{end}}
<input type="search" name="q" value="{{.Q}}" maxlength="100" placeholder="Nome ou ID do RustDesk" aria-label="buscar máquina"><button type="submit">Buscar</button>{{if or .Q .Filter}} <a href="/painel/inventario/acesso-remoto">Limpar</a>{{end}}</form>
{{if .Rows}}<div class="tabela"><table><thead><tr><th>Máquina</th><th>Situação</th><th>ID do RustDesk</th><th>Rede</th><th>Detalhe</th><th>Conferido</th></tr></thead>
<tbody>{{range .Rows}}<tr><td><a href="/painel/maquinas/{{.MachineID}}#acesso-remoto">{{.Name}}</a></td><td>{{.Label}}</td><td>{{if .IDText}}<code>{{.IDText}}</code>{{else}}—{{end}}</td>
<td>{{if .ViaRelay}}fora (pelo relé){{else if .IDText}}dentro{{else}}—{{end}}</td><td>{{.Detail}}</td><td>{{if .Checked}}{{.Checked}}{{else}}—{{end}}</td></tr>{{end}}</tbody></table></div>
{{if .More}}<p class="muted">E mais {{.More}}: use o filtro ou a busca.</p>{{end}}
{{else}}<p class="vazio">Nenhuma máquina{{if .Filter}} nesta situação{{end}}{{if .Q}} com “{{.Q}}”{{end}}.</p>{{end}}
<p class="muted">Só as máquinas Windows (o agente do Windows configura o RustDesk). "Senha temporária aberta": alguém com a senha entra sem o aceite na tela até o fim do prazo; encerre na página da máquina se não for mais preciso.</p></div>{{end}}
{{template "fim"}}`))
