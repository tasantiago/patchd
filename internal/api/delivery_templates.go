package api

import "html/template"

func init() {
	// Nos formulários de aprovar: a entrega já vem marcada; sem ela, a aprovação espera uma campanha ou um pedido.
	template.Must(pages.New("entrega-pergunta").Parse(`{{define "entrega-pergunta"}}{{with .}}<input type="hidden" name="entrega" value="perguntou"><label class="opcao"><input type="checkbox" name="entregar" value="1" checked><span>Entregar já a cada computador que precisa <small class="muted">{{.Text}}. Desmarque para só aprovar e levar por campanha, com piloto</small></span></label>{{end}}{{end}}`))
	template.Must(pages.New("entrega-cartao").Parse(`{{define "entrega-cartao"}}{{with .Delivery}}<div class="card" id="entrega"><div class="card-cab"><h2>Entrega</h2>{{if .On}}<span class="muted">desde {{.Since}}</span>{{end}}</div>
{{if .Held}}<p class="aviso erro" role="alert"><strong>Parada:</strong> {{.Held}}. Veja o motivo nos computadores abaixo antes de retomar. Se os que já estavam com ela conseguirem, ela volta sozinha.</p>{{end}}
{{with .Whole}}<p class="muted">Vale para a correção inteira: {{.}}.</p>{{end}}
{{if .On}}{{if .Off}}<p>A entrega automática está desligada em <a href="/painel/configuracao?aba=parametros">Parâmetros</a>: a correção só vai quando alguém pede.</p>{{else if not .Held}}<p>Vai sozinha a cada computador que precisa: {{.Text}}.</p>{{end}}
<p><b class="{{cor "v-verde" .Done}}">{{.Done}}</b> {{if eq .Done 1}}já instalou{{else}}já instalaram{{end}} · <b>{{.Running}}</b> {{if eq .Running 1}}está{{else}}estão{{end}} com ela agora · <b>{{.Waiting}}</b> {{if eq .Waiting 1}}espera{{else}}esperam{{end}} · <b class="{{cor "v-vermelho" .Failed}}">{{.Failed}}</b> não {{if eq .Failed 1}}conseguiu{{else}}conseguiram{{end}}</p>
{{else}}<p class="muted">Só vai quando alguém pede: na página de um computador, na Central ou numa <a href="/painel/campanhas">campanha</a>.</p>{{end}}
{{if or .CanStart .CanStop .CanResume}}<form class="acao" method="post" action="/painel/patch/entrega"><input type="hidden" name="id" value="{{$.Item.ID}}"><input type="hidden" name="fix" value="{{$.Item.FixedIn}}">
{{if .CanResume}}<button type="submit" name="acao" value="retomar">Retomar a entrega</button> {{end}}{{if .CanStart}}<button type="submit" name="acao" value="ligar">Entregar sozinha</button> <span class="muted">{{.Text}}</span>{{end}}{{if .CanStop}}<button class="sec" type="submit" name="acao" value="parar">Parar a entrega</button> <span class="muted">a correção continua aprovada</span>{{end}}</form>{{end}}
</div>{{end}}{{end}}`))
	template.Must(pages.New("entrega-faixa").Parse(`{{define "entrega-faixa"}}{{with .}}{{$admin := .CanAll}}{{range .Held}}<form class="aviso erro" method="post" action="/painel/patch/entrega"><strong>{{if eq .N 1}}Entrega parada{{else}}{{.N}} entregas paradas{{end}}: {{range $i, $l := .Links}}{{if $i}}, {{end}}<a href="{{$l.Href}}">{{$l.Label}}</a>{{end}}{{if .More}} e mais {{.More}}{{end}}.</strong> {{if eq .N 1}}{{.Text}}.{{else}}Pararam juntas, e uma só pode ter segurado as outras. {{.Text}}.{{if $admin}}<div class="acoes"><input type="hidden" name="paradas" value="{{.Digest}}"><button type="submit">Retomar as {{.N}}</button></div>{{end}}{{end}}</form>{{end}}{{if .Old}}<form class="aviso atencao" method="post" action="/painel/patch/entrega"><input type="hidden" name="todas" value="1">{{.Old}} {{if eq .Old 1}}item já aprovado não vai sozinho{{else}}itens já aprovados não vão sozinhos{{end}}: {{if eq .Old 1}}foi aprovado{{else}}foram aprovados{{end}} antes da entrega automática, ou com "só aprovar". {{if .CanAll}}<button type="submit">Conferir e entregar também {{if eq .Old 1}}esse{{else}}esses{{end}}</button>{{end}}</form>{{end}}
<p class="muted">O que é aprovado vai sozinho a cada computador que precisa: {{.Text}}.{{if .CanAll}} <a href="/painel/configuracao?aba=parametros">Mudar</a>{{end}}</p>{{end}}{{end}}`))
	// Na conferência de uma campanha. O botão é do formulário de criar: volta à conferência com o que foi escolhido.
	template.Must(pages.New("campanha-entrega").Parse(`{{define "campanha-entrega"}}{{if .Stopped}}<p class="aviso ok" role="status">{{if eq .Stopped 1}}A entrega dessa atualização parou: agora ela só vai{{else}}A entrega dessas {{.Stopped}} atualizações parou: agora elas só vão{{end}} por campanha, ou quando alguém pedir. O que já está com os computadores segue até o fim.</p>{{end}}
{{with .Ahead}}<div class="aviso atencao" role="alert"><strong>{{if eq .N 1}}Uma atualização desta campanha já vai sozinha{{else}}{{.N}} atualizações desta campanha já vão sozinhas{{end}}:</strong> {{.Names}}.
<br>Cada computador que precisa recebe sem esperar a campanha{{if $.Scope.PilotL}}, nem o piloto dela{{end}}: {{.Text}}.
<div class="acoes"><button form="criar" type="submit" name="parar" value="1">Parar a entrega e levar só por campanha</button> <span class="muted">vale para o parque todo; {{if eq .N 1}}a atualização continua aprovada{{else}}as atualizações continuam aprovadas{{end}}</span></div></div>{{end}}{{end}}`))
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
