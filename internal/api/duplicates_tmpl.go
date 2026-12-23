package api

import "html/template"

// As telas de Inventário › Programas duplicados (duplicates.go).

var _ = template.Must(pages.New("duplicados").Parse(`{{template "topo" .}}
<h1>Inventário <span class="muted">› Programas duplicados</span></h1>
{{template "inventario-abas" "duplicados"}}
<nav class="abas" aria-label="sistema operacional">{{range .Tabs}}<a href="{{.Href}}"{{if .Active}} class="ativa" aria-current="page"{{end}}>{{.Label}}</a>{{end}}</nav>
<div class="card"><div class="card-cab"><h2>Duplicados no {{.OSLabel}}</h2><span class="muted">do inventário atual de cada máquina · calculado {{.At}}</span></div>
<p class="muted">O mesmo programa (o nome sem a versão, o mesmo fabricante e a mesma arquitetura) instalado mais de uma vez na mesma máquina. O x64 e o x86 de um programa não contam como duplicado. Em cada máquina fica a instalação para a máquina toda de versão mais nova; as outras podem sair{{if eq .OS "linux"}} (no Linux, uma máquina por vez, pela aba Software dela){{end}}. Alguns programas convivem em versões diferentes de propósito (runtimes do .NET, do Java, do Python): confira antes de remover.</p>
{{if .Programs}}<ul class="kpis"><li><span class="kpi"><span class="kpi-rot">Programas duplicados</span><span class="kpi-val">{{.Programs}}</span></span></li>
<li><span class="kpi"><span class="kpi-rot">Máquinas com duplicado</span><span class="kpi-val">{{.Machines}}</span></span></li>
<li><span class="kpi"><span class="kpi-rot">Instalações a mais</span><span class="kpi-val">{{.Extra}}</span>{{if ne .OS "linux"}}<span class="kpi-sub">{{.Removable}} removível(is) pelo patchd agora</span>{{end}}</span></li></ul>{{end}}
<form class="busca" method="get" action="/painel/inventario/duplicados"><input type="hidden" name="so" value="{{.OS}}">
<input type="search" name="q" value="{{.Q}}" maxlength="100" placeholder="Programa ou fabricante (java, zoom…)" aria-label="buscar programa"><button type="submit">Buscar</button>{{if .Q}} <a href="{{.ClearHref}}">Limpar</a>{{end}}</form>
{{if .Rows}}<div class="tabela"><table><thead><tr><th>Programa</th><th>Fabricante</th><th>Arquitetura</th><th>Máquinas</th><th>Combinações mais comuns</th><th>Instalações a mais</th>{{if ne .OS "linux"}}<th>Removíveis</th>{{end}}</tr></thead>
<tbody>{{range .Rows}}<tr><td><a href="{{.Href}}">{{.Name}}</a></td><td>{{.Publisher}}</td><td>{{.Arch}}</td><td class="num">{{.Machines}}</td><td><code>{{.Combos}}</code></td><td class="num">{{.Extra}}</td>{{if ne $.OS "linux"}}<td class="num">{{.Removable}}</td>{{end}}</tr>{{end}}</tbody></table></div>
<nav class="paginas" aria-label="páginas"><span class="muted">{{.Shown}}</span>{{if .Prev}}<a href="{{.Prev}}">‹ anterior</a>{{end}}{{if .Next}}<a href="{{.Next}}">próxima ›</a>{{end}}</nav>
{{else}}<p class="vazio"><strong>Nenhum programa duplicado{{if .Q}} com “{{.Q}}”{{end}} no {{.OSLabel}}.</strong>{{if .Q}} <a href="{{.ClearHref}}">Ver todos</a>{{end}}</p>{{end}}
</div>
{{template "fim"}}`))

var _ = template.Must(pages.New("duplicado").Parse(`{{template "topo" .}}
<p><a href="{{.BackHref}}">← Programas duplicados no {{.OSLabel}}</a></p>
{{if .NotFound}}<h1>Programa sem duplicados</h1><p class="muted">Ele não está mais duplicado em nenhuma máquina do {{.OSLabel}} (a lista é de {{.At}}).</p>
{{else}}<h1>{{.Name}} <span class="muted">› duplicado</span></h1>
<div class="card"><dl class="dados"><dt>Fabricante</dt><dd>{{if .Publisher}}{{.Publisher}}{{else}}—{{end}}</dd><dt>Arquitetura</dt><dd>{{if .Arch}}{{.Arch}}{{else}}—{{end}}</dd>
<dt>Máquinas</dt><dd>{{.Total}} com mais de uma instalação · {{.Extra}} instalação(ões) a mais{{if ne .OS "linux"}} · {{.Removable}} removível(is) pelo patchd agora{{end}}</dd></dl>
<p class="muted">Em cada máquina fica a instalação para a máquina toda de versão mais nova. As outras saem pelo desinstalador do próprio programa, em silêncio, uma por job; instalações por usuário e as sem desinstalação silenciosa ficam (o motivo aparece em cada uma). Calculado {{.At}}.</p>
{{if .CanRemove}}<form method="post" action="/painel/inventario/duplicado/remover" class="lote"><input type="hidden" name="so" value="{{.OS}}"><input type="hidden" name="nome" value="{{.Key}}"><input type="hidden" name="fab" value="{{.Publisher}}"><input type="hidden" name="arq" value="{{.Arch}}"><input type="hidden" name="modo" value="todas"><input type="hidden" name="n" value="{{.Removable}}">
<button class="perigo" type="submit">Remover as {{.Removable}} instalação(ões) antiga(s) em todas as máquinas</button> <span class="muted">as que estão marcadas como removíveis abaixo, em todas as páginas; o servidor refaz a lista e só segue se a contagem for a mesma</span></form>{{end}}</div>
<div class="card"><div class="card-cab"><h2>Máquinas</h2><span class="muted">{{.Shown}}</span></div>
{{if .CanRemove}}<form id="dup-marcadas" method="post" action="/painel/inventario/duplicado/remover"><input type="hidden" name="so" value="{{.OS}}"><input type="hidden" name="nome" value="{{.Key}}"><input type="hidden" name="fab" value="{{.Publisher}}"><input type="hidden" name="arq" value="{{.Arch}}"><input type="hidden" name="modo" value="marcadas"></form>{{end}}
<div class="tabela"><table><thead><tr><th>Máquina</th><th>Fica</th><th>Sai (ou por que não)</th></tr></thead>
<tbody>{{range .Machines}}<tr><td class="nowrap"><a href="{{.Href}}">{{.Name}}</a></td>
<td>{{if .KeepVersion}}<code>{{.KeepVersion}}</code><br><span class="muted">{{.KeepName}}</span>{{else}}<span class="muted">nenhuma instalação para a máquina toda</span>{{end}}</td>
<td>{{range .Others}}<div>{{if and $.CanRemove .Removable}}<label class="check"><input type="checkbox" name="e" value="{{.Value}}" form="dup-marcadas" checked> {{end}}<code>{{.Version}}</code> <span class="muted">{{.Name}} · {{.Scope}} · {{.Method}}</span>{{if and $.CanRemove .Removable}}</label>{{end}}{{if .Why}}<br><small class="muted">fica: {{.Why}}</small>{{end}}</div>{{end}}</td></tr>{{end}}</tbody></table></div>
<nav class="paginas" aria-label="páginas">{{if .Prev}}<a href="{{.Prev}}">‹ anterior</a>{{end}}{{if .Next}}<a href="{{.Next}}">próxima ›</a>{{end}}</nav>
{{if .CanRemove}}<p class="acoes"><button class="perigo" type="submit" form="dup-marcadas">Remover as marcadas desta página</button> <span class="muted">desmarque o que deve ficar; nada é removido sem este pedido</span></p>{{end}}
</div>{{end}}
{{template "fim"}}`))
