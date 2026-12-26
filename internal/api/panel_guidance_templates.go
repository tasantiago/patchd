package api

import "github.com/tasantiago/patchd/internal/ui"

var panelGuidanceTemplates = `
{{define "page-guide"}}{{with .PageGuide}}
<details class="page-guide" name="atalho-painel"><summary class="header-help">` + ui.IcErros + `Ajuda</summary>
<div class="page-guide-body"><span class="ux-eyebrow">Como usar esta página</span><h2>{{.Title}}</h2><p>{{.Summary}}</p><ol>{{range .Steps}}<li>{{.}}</li>{{end}}</ol><a href="/painel/ajuda#{{.ID}}">Abrir a ajuda completa →</a></div></details>
{{else}}<a class="header-help" href="/painel/ajuda">` + ui.IcErros + `Ajuda</a>{{end}}{{end}}

{{define "settings-navigation"}}
<nav class="settings-navigation" aria-label="abas da configuração">
<div class="abas">{{range .SettingsPrimary}}<a href="{{.Href}}"{{if .Active}} class="ativa" aria-current="page"{{end}}>{{.Label}}</a>{{end}}</div>
{{$more := .SettingsMore}}
<details class="settings-more"{{if .SettingsMoreOpen}} open{{end}}>
<summary>Mais configurações{{range $more}}{{if .Active}}<span class="settings-current">{{.Label}}</span>{{end}}{{end}}` + ui.IcAbaixo + `</summary>
<div class="settings-more-links">{{range $more}}<a href="{{.Href}}"{{if .Active}} class="ativa" aria-current="page"{{end}}>{{.Label}}</a>{{end}}</div>
</details>
</nav>{{end}}

{{define "settings-start"}}
<div class="settings-start"><h2>O que você quer configurar?</h2><p class="muted">Escolha uma tarefa. Os dados técnicos do servidor ficam em Diagnóstico e versão.</p>
<div class="settings-task-grid">
<a href="/painel/configuracao?aba=agente">` + ui.Icon(`<rect x="2" y="4" width="18" height="13" rx="2"/><path d="M7 21h8m-4-4v4M8 10.5h6M11 7.5v6"/>`) + `<strong>Adicionar computadores</strong><span>Versão do agente, download e tokens de registro.</span></a>
<a href="/painel/configuracao?aba=localizacoes">` + ui.Icon(`<path d="M3 21h18M5 21V4a1 1 0 0 1 1-1h9a1 1 0 0 1 1 1v17m0-12h4v12M9 21v-4h3v4M9 7h3m-3 3h3m-3 3h3"/>`) + `<strong>Organizar prédios e salas</strong><span>Identifique os andares e confira as regras de localização.</span></a>
<a href="/painel/configuracao?aba=acesso">` + ui.IcPessoas + `<strong>Gerenciar usuários e acesso</strong><span>Contas, perfis e formas de entrar no painel.</span></a>
{{if .ParamsOn}}<a href="/painel/configuracao?aba=parametros">` + ui.IcConfig + `<strong>Ajustar preferências</strong><span>Fuso, comunicação dos agentes e notificações.</span></a>{{end}}
<a href="/painel/configuracao?aba=autoatendimento">` + ui.IcLoja + `<strong>Preparar o catálogo da Central</strong><span>Escolha os aplicativos que os usuários podem pedir.</span></a>
{{if .HealthOn}}<a href="/painel/configuracao?aba=saude">` + ui.IcAlertas + `<strong>Ver a saúde do servidor</strong><span>Investigue recursos, lentidão e recomendações.</span></a>{{end}}
</div></div>{{end}}

{{define "ajuda"}}{{template "topo" .}}
<div class="help-heading"><span class="ux-eyebrow">Guia do painel</span><h1>Como podemos ajudar?</h1><p>Procure uma tarefa ou escolha um assunto para ver o passo a passo.</p></div>
<form class="help-search" method="get" action="/painel/ajuda" role="search">
<label for="help-query" class="sr">O que você precisa fazer?</label>
<input id="help-query" type="search" name="q" value="{{.Query}}" maxlength="100" placeholder="Instalar programas, reiniciar, inventário…">
<button type="submit">` + ui.IcBusca + `Buscar ajuda</button>{{if .Query}}<a href="/painel/ajuda">Limpar busca</a>{{end}}
</form>
{{if .Query}}<p class="muted" role="status">{{if eq (len .Tasks) 1}}1 assunto encontrado{{else}}{{len .Tasks}} assuntos encontrados{{end}} para “{{.Query}}”.</p>{{end}}
{{if .Tasks}}<h2 class="sr">Assuntos da ajuda</h2>
<div class="help-tasks">{{range .Tasks}}
<details class="help-task"{{if $.Query}} open{{end}}>
<summary><span class="help-task-title">{{.Title}}</span><span class="help-task-summary">{{.Summary}}</span>` + ui.IcAbaixo + `</summary>
<div class="help-task-body" id="{{.ID}}"><ol>{{range .Steps}}<li>{{.}}</li>{{end}}</ol><div class="help-actions">{{range .Links}}<a class="btn" href="{{.Href}}">{{.Label}} →</a>{{end}}</div></div>
</details>{{end}}</div>
{{else}}<div class="vazio"><strong>Nenhum assunto encontrado.</strong>Tente uma palavra mais simples, como computador, atualização ou acesso. <a href="/painel/ajuda">Ver todos os assuntos</a></div>{{end}}
<aside class="help-support"><h2>Ainda precisa de ajuda?</h2><p>Informe à equipe de TI a tela, o nome da tarefa e a mensagem de erro. Em uma execução, inclua o número e o horário. Não envie senhas, tokens, credenciais ou chaves.</p><p><b>Seu perfil: {{.RoleLabel}}.</b>{{if not .Admin}}{{if .Support}} Você consulta tudo e atende: diagnóstico, correções rápidas, recado, anotações, pedidos de ajuda, alertas e ligar pela rede.{{else}} Você pode consultar as informações.{{end}} Aprovar, instalar ou alterar configurações exige um administrador.{{end}}</p></aside>
{{template "fim"}}{{end}}
`
