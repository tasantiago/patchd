package api

import "html/template"

func init() {
	// Nos formulários de aprovar: a entrega já vem marcada; sem ela, a aprovação espera uma campanha ou um pedido.
	template.Must(pages.New("entrega-pergunta").Parse(`{{define "entrega-pergunta"}}{{with .}}<input type="hidden" name="entrega" value="perguntou"><label class="opcao"><input type="checkbox" name="entregar" value="1" checked><span>Entregar sozinho a cada computador que precisa <small class="muted">{{.Text}}. Desmarque para só aprovar e levar por campanha, com piloto</small></span></label>{{end}}{{end}}`))
	template.Must(pages.New("entrega-cartao").Parse(`{{define "entrega-cartao"}}{{with .Delivery}}<div class="card" id="entrega"><div class="card-cab"><h2>Entrega</h2>{{if .On}}<span class="muted">desde {{.Since}}</span>{{end}}</div>
{{if .Held}}<p class="aviso erro" role="alert"><strong>Parada:</strong> {{.Held}}. Veja o motivo nos computadores abaixo antes de retomar.</p>{{end}}
{{if .On}}<p>{{if .Off}}A entrega automática está desligada em <a href="/painel/configuracao?aba=parametros">Parâmetros</a>: a correção só vai quando alguém pede.{{else}}Vai sozinha a cada computador que precisa: {{.Text}}.{{end}}</p>
<ul class="kpis"><li><span class="kpi"><span class="kpi-rot">Instalada</span><span class="kpi-val {{cor "v-verde" .Done}}">{{.Done}}</span></span></li><li><span class="kpi"><span class="kpi-rot">Com o computador agora</span><span class="kpi-val">{{.Running}}</span></span></li><li><span class="kpi"><span class="kpi-rot">Esperando</span><span class="kpi-val">{{.Waiting}}</span></span></li><li><span class="kpi"><span class="kpi-rot">Não deu certo</span><span class="kpi-val {{cor "v-vermelho" .Failed}}">{{.Failed}}</span></span></li></ul>
{{else}}<p class="muted">Só vai quando alguém pede: na página de um computador, na Central ou numa <a href="/painel/campanhas">campanha</a>.</p>{{end}}
{{if or .CanStart .CanStop .CanResume}}<form class="acao" method="post" action="/painel/patch/entrega"><input type="hidden" name="id" value="{{$.Item.ID}}"><input type="hidden" name="fix" value="{{$.Item.FixedIn}}">
{{if .CanResume}}<button type="submit" name="acao" value="retomar">Retomar a entrega</button> {{end}}{{if .CanStart}}<button type="submit" name="acao" value="ligar">Entregar sozinha</button> <span class="muted">{{.Text}}</span>{{end}}{{if .CanStop}}<button class="sec" type="submit" name="acao" value="parar">Parar a entrega</button> <span class="muted">a correção continua aprovada</span>{{end}}</form>{{end}}
</div>{{end}}{{end}}`))
	template.Must(pages.New("entrega-faixa").Parse(`{{define "entrega-faixa"}}{{with .}}{{range .Held}}<p class="aviso erro" role="alert"><strong>Entrega parada: <a href="{{.Href}}">{{.Label}}</a>.</strong> {{.Text}}</p>{{end}}{{if .Old}}<form class="aviso atencao" method="post" action="/painel/patch/entrega"><input type="hidden" name="todas" value="1">{{.Old}} {{if eq .Old 1}}item já aprovado não vai sozinho{{else}}itens já aprovados não vão sozinhos{{end}}: {{if eq .Old 1}}foi aprovado{{else}}foram aprovados{{end}} antes da entrega automática, ou com "só aprovar". {{if .CanAll}}<button type="submit">Conferir e entregar também {{if eq .Old 1}}esse{{else}}esses{{end}}</button>{{end}}</form>{{end}}
<p class="muted">O que é aprovado vai sozinho a cada computador que precisa: {{.Text}}.{{if .CanAll}} <a href="/painel/configuracao?aba=parametros">Mudar</a>{{end}}</p>{{end}}{{end}}`))
	template.Must(pages.New("patch-entrega").Parse(`{{define "patch-entrega"}}{{template "topo" .}}
<p><a href="/painel/patch?status=aprovados">← Aprovados</a></p>
<h1>Entregar o que já está aprovado <span class="muted">› conferência</span></h1>
<p class="aviso atencao">{{.Items}} {{if eq .Items 1}}correção já aprovada passa{{else}}correções já aprovadas passam{{end}} a ir {{if eq .Items 1}}sozinha{{else}}sozinhas{{end}}, em {{.Machines}} {{if eq .Machines 1}}computador{{else}}computadores{{end}}: {{.Text}}. Nada reinicia por causa disso.</p>
<div class="card"><div class="card-cab"><h2>O que vai</h2><span class="muted">avaliação de agora</span></div><div class="tabela"><table>
<thead><tr><th>Item</th><th>Tipo</th><th>Corrigido em</th><th>Severidade</th><th>Explorada</th><th>Computadores</th></tr></thead>
<tbody>{{range .Rows}}<tr><td><code>{{.ID}}</code></td><td>{{.Kind}}</td><td><code>{{.FixedIn}}</code></td><td>{{.Severity}}</td><td>{{if .Exploited}}<span class="expl">sim</span>{{end}}</td><td class="num">{{.Machines}}</td></tr>{{end}}</tbody></table></div>
{{if .More}}<p class="muted">E mais {{.More}}: <a href="/painel/patch?status=aprovados">a lista completa</a>.</p>{{end}}
<form class="lote" method="post" action="/painel/patch/entrega"><input type="hidden" name="todas" value="1"><input type="hidden" name="confirmar" value="1"><input type="hidden" name="resumo" value="{{.Digest}}"><button type="submit">Entregar</button><a class="btn" href="/painel/patch?status=aprovados">Voltar sem mudar nada</a></form></div>
{{template "fim"}}{{end}}`))
}
