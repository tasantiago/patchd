package api

import "html/template"

var _ = template.Must(pages.New("visionone").Parse(`{{template "topo" .}}
<p><a href="/painel/configuracao?aba=integracoes">← Integrações</a></p>
<h1>Trend Vision One</h1>
<nav class="abas" aria-label="abas do Vision One"><a href="/painel/visionone"{{if eq .Tab "geral"}} class="ativa" aria-current="page"{{end}}>Visão geral</a><a href="/painel/visionone?aba=config"{{if eq .Tab "config"}} class="ativa" aria-current="page"{{end}}>Configuração</a></nav>
<div class="card"><div class="card-cab"><h2>Sincronização</h2>{{if .LastSync}}<span class="muted">última: {{.LastSync}}</span>{{end}}</div>
{{if not .Ready}}<p class="aviso atencao">A chave mestra das integrações (<code>PATCHD_INTEGRATIONS_KEY_FILE</code>) não está configurada ou é inválida: o token não se guarda nem se abre.{{if .MasterProblem}} Motivo: {{.MasterProblem}}.{{end}} Veja <code>docs/visionone.md</code>. Depois de corrigir, reinicie o servidor.</p>{{end}}
{{if not .Enabled}}<p class="vazio">Integração desligada.{{if .Admin}} Ligue em <a href="/painel/visionone?aba=config">Configuração</a>.{{end}}</p>
{{else}}<p>Ligada · região {{.Region}} · a cada {{.Interval}} hora(s){{if .Requested}} · <b>sincronização pedida</b> (começa em até 1 minuto){{end}}.</p>{{end}}
{{if .SyncError}}<p class="aviso erro">A última sincronização não foi gravada: {{.SyncError}}. A próxima tentativa é no intervalo configurado, ou em "Sincronizar agora".</p>{{end}}
{{if .Sections}}<table><thead><tr><th>Seção</th><th>Situação</th><th>Detalhe</th></tr></thead><tbody>{{range .Sections}}<tr><td>{{.Label}}</td><td>{{if .OK}}<span class="estado em_dia">ok</span>{{else}}<span class="estado faltando">{{.State}}</span>{{end}}</td><td class="muted">{{.Detail}}</td></tr>{{end}}</tbody></table>
<p class="muted">Uma seção que falha (sem permissão, ou sem créditos do Cyber Risk Exposure Management) fica com o retrato anterior; as outras são trocadas.</p>{{end}}
{{if and .Admin .Enabled .HasToken}}<form class="inline" method="post" action="/painel/visionone/sincronizar"><button type="submit">Sincronizar agora</button></form>{{end}}</div>
{{if eq .Tab "config"}}<div class="card"><h2>Configuração</h2>
<p>Só leitura: o patchd consulta o inventário de endpoints, as CVEs dos dispositivos e o risco; nenhuma chamada muda nada no Vision One. Crie no console uma chave de API (Administration › API Keys) com um papel só de visualização: <b>Endpoint Inventory › View</b> e <b>Dashboards &amp; Reports › Reports › View</b> (as CVEs e o risco usam créditos do Cyber Risk Exposure Management).</p>
{{if .Admin}}<form class="formulario" method="post" action="/painel/visionone/config">
<label class="opcao"><input type="checkbox" name="ligada" value="1"{{if .Enabled}} checked{{end}}><span>Integração ligada</span></label>
<div class="campo"><label for="v1-regiao">Região da conta</label><select id="v1-regiao" name="regiao">{{range .Regions}}<option value="{{.ID}}"{{if eq .ID $.Region}} selected{{end}}>{{.Label}} ({{.Host}})</option>{{end}}</select><small class="muted">a do console do Vision One; o token de uma região não vale em outra</small></div>
<div class="campo"><label for="v1-token">Token da API</label><input id="v1-token" name="token" type="password" autocomplete="off" maxlength="8192" placeholder="{{if .HasToken}}guardado: deixe vazio para manter{{else}}cole o token da chave de API{{end}}"><small class="muted">fica cifrado com a chave mestra das integrações e nunca volta para a tela, o log ou a auditoria</small></div>
<div class="campo"><label for="v1-int">Sincronizar a cada (horas)</label><input id="v1-int" name="intervalo" type="number" min="1" max="168" value="{{.Interval}}"></div>
<div class="acoes"><button type="submit">Gravar</button></div></form>
{{if .HasToken}}<form class="inline" method="post" action="/painel/visionone/testar"><button class="sec" type="submit">Testar a conexão</button></form>
<details class="excluir"><summary>Apagar o token</summary><form method="post" action="/painel/visionone/token/apagar"><button class="perigo" type="submit">Apagar o token e desligar</button></form></details>{{end}}
{{if .Updated}}<p class="muted">Alterado por {{.UpdatedBy}} em {{.Updated}}.</p>{{end}}
{{else}}<p class="muted">Só o administrador altera.</p>{{end}}</div>
{{else}}
<ul class="kpis">
<li><div class="kpi"><span class="kpi-rot">Endpoints no Vision One</span><span class="kpi-val">{{.Endpoints}}</span><span class="kpi-sub">{{.Matched}} ligado(s) a máquinas do patchd</span></div></li>
<li><div class="kpi"><span class="kpi-rot">Máquinas do patchd sem o Vision One</span><span class="kpi-val {{cor "v-vermelho" (len .NoTrend)}}">{{len .NoTrend}}{{if .MoreNoTrend}}+{{end}}</span><span class="kpi-sub">provavelmente sem o antivírus</span></div></li>
<li><div class="kpi"><span class="kpi-rot">Proteção desconectada</span><span class="kpi-val {{cor "v-vermelho" (len .Disconnected)}}">{{len .Disconnected}}{{if .MoreDisconnected}}+{{end}}</span><span class="kpi-sub">agente desligado ou sem contato há 7 dias</span></div></li>
<li><div class="kpi"><span class="kpi-rot">CVEs vistas pela Trend</span><span class="kpi-val">{{.CVEs}}</span><span class="kpi-sub">{{.CVEHigh}} com exploração alta no mundo · {{.CVEPairs}} ocorrência(s)</span></div></li>
</ul>
{{if .TopCVEs}}<div class="card"><h2>CVEs mais exploradas no parque</h2>
<div class="tabela"><table><thead><tr><th>CVE</th><th>Exploração no mundo</th><th>CVSS</th><th>Tentativas vistas</th><th>Dispositivos</th><th>Abertas</th><th>Correção indicada</th><th>O que fazer</th></tr></thead><tbody>
{{range .TopCVEs}}<tr><td><code>{{.CVE}}</code></td><td class="{{.ExploitClass}}">{{.Exploit}}</td><td>{{.CVSS}}</td><td>{{.Attempts}}</td><td>{{.Devices}} <span class="muted">({{.Matched}} no patchd)</span></td><td>{{.Open}}</td><td>{{if .KBs}}{{.KBs}}{{end}}{{if .Packages}}{{if .KBs}}; {{end}}{{.Packages}}{{end}}{{if not (or .KBs .Packages)}}—{{end}}</td><td class="muted">{{.PatchHint}}</td></tr>{{end}}</tbody></table></div>
<p class="muted">A ordem: a exploração no mundo (a Trend acompanha ataques reais), as tentativas vistas no parque e o CVSS. "Abertas": os dispositivos em que a mitigação ainda está nova ou em andamento no Vision One.</p></div>
{{else if .Enabled}}<div class="card"><p class="vazio">Nenhuma CVE no último retrato (ou a seção de CVEs falhou: veja a sincronização acima).</p></div>{{end}}
{{if .Risk}}<div class="card"><h2>Dispositivos de maior risco</h2><table><thead><tr><th>Dispositivo</th><th>Sistema</th><th>Risco</th></tr></thead><tbody>
{{range .Risk}}<tr><td>{{if .Href}}<a href="{{.Href}}">{{.Name}}</a>{{else}}{{.Name}} <span class="muted">(fora do patchd)</span>{{end}}</td><td class="muted">{{.OS}}</td><td><b>{{.Score}}</b></td></tr>{{end}}</tbody></table></div>{{end}}
{{range .Lists}}{{if .Rows}}<div class="card"><h2>{{.Title}} ({{len .Rows}}{{if .More}}+{{end}})</h2>{{if .Note}}<p class="muted">{{.Note}}</p>{{end}}<ul>{{range .Rows}}<li>{{if .Href}}<a href="{{.Href}}">{{.Name}}</a>{{else}}{{.Name}}{{end}} <span class="muted">· {{.Detail}}</span></li>{{end}}</ul>{{if .More}}<p class="muted">E mais {{.More}}.</p>{{end}}</div>{{end}}{{end}}
{{end}}
{{template "fim" .}}
`))
