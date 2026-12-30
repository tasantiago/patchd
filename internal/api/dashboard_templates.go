package api

import "github.com/tasantiago/patchd/internal/ui"

var dashboardTemplates = `
{{define "inicio"}}{{template "topo" .}}
<div class="dashboard">
<div class="dash-cab">
<div><h1>Visão geral do ambiente</h1><p class="muted"><svg class="ic" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" aria-hidden="true"><circle cx="12" cy="12" r="9"/><path d="M12 6v6l4 2"/></svg>Consultado em {{.AsOf}}</p></div>
<div class="dash-acoes">
<details class="dash-personalizar" name="atalho-painel"><summary>` + ui.IcConfig + `Personalizar gráficos</summary>
<form method="get" action="/painel/"><input type="hidden" name="personalizar" value="1"><fieldset><legend>Escolha o que mostrar na sua página inicial</legend><div class="dash-opcoes">{{range .Options}}<label><input type="checkbox" name="bloco" value="{{.Key}}"{{if .Enabled}} checked{{end}}> {{.Label}}</label>{{end}}</div></fieldset><div class="dash-config-acoes"><button type="submit">Salvar seleção</button><a class="btn" href="/painel/?personalizar=restaurar">Restaurar todos</a></div></form>
</details>
<a class="btn" href="/painel/">` + ui.IcAtualizar + `Atualizar visão</a>
</div>
</div>
{{template "sistemas-fora" .Badges.Down}}{{template "quedas" .Outages}}
{{if .EmptySelection}}<p class="aviso atencao">Todos os gráficos estão ocultos. Abra <strong>Personalizar gráficos</strong> para escolher os que deseja acompanhar.</p>{{end}}
{{if .Issues}}<div class="aviso atencao" role="status"><strong>Há dados que precisam de atenção</strong><ul>{{range .Issues}}<li>{{.}}</li>{{end}}</ul><span>Os indicadores indisponíveis aparecem como —, sem assumir valor zero.</span></div>{{end}}
{{if and .InventoryOn (eq .Total 0)}}<div class="aviso atencao"><strong>Nenhum equipamento ativo cadastrado.</strong> Registre um agente e aguarde o primeiro inventário.{{if .Admin}} <a href="/painel/configuracao?aba=agente">Preparar o primeiro agente</a>.{{end}}</div>{{end}}
{{if .Show.indicadores}}<ul class="kpis dash-kpis" aria-label="Indicadores para decisão">{{range .KPIs}}
<li><a class="kpi" href="{{.Href}}">
<span class="dash-icone {{.Color}}" aria-hidden="true">{{template "dash-icone" .Icon}}</span>
<span class="kpi-rot">{{.Label}}</span><span class="kpi-val {{cor .Color .Value}}">{{.Value}}</span><span class="kpi-sub">{{.Sub}}</span></a></li>{{end}}</ul>{{end}}
<div class="dash-grade">
{{if .Show.conformidade}}<section class="dash-conformidade" aria-labelledby="dash-conformidade"><div class="card-cab"><h2 id="dash-conformidade">Conformidade do parque</h2><a href="/painel/parque">Ver parque →</a></div>
{{if .ComplianceOn}}{{if .FleetTotal}}
<div class="dash-distribuicao">
<div class="dash-anel">
<svg viewBox="0 0 120 120" aria-hidden="true" fill="none" stroke-width="15">
{{range .States}}{{if .N}}<circle class="parte-{{.Color}}" cx="60" cy="60" r="50" transform="rotate(-90 60 60)" pathLength="{{$.FleetTotal}}" stroke-dasharray="{{.N}} {{$.FleetTotal}}" stroke-dashoffset="-{{.Offset}}"/>{{end}}{{end}}
</svg>
<p><strong>{{.OKPercent}}%</strong>em dia</p>
</div>
<ul class="dash-legenda">{{range .States}}<li><a href="{{.Href}}"><span class="parte-{{.Color}}" aria-hidden="true"></span><span>{{.Label}}</span><b>{{.N}}</b><small>{{.Pct}}%</small></a></li>{{end}}</ul>
</div>
<p class="dash-nota"><strong>{{.OK}} de {{.FleetTotal}} equipamentos em dia</strong> · Avaliado em {{.EvaluatedAt}}. Cada equipamento aparece em um único estado.</p>
{{else}}<p class="muted">Sem equipamentos avaliados. A taxa de conformidade fica indisponível até existir uma avaliação.</p>{{end}}
{{else}}<p class="muted">Conformidade indisponível. Os outros indicadores continuam disponíveis conforme suas fontes.</p>{{end}}</section>{{end}}

{{if .Show.decisoes}}<section aria-labelledby="dash-decisoes"><div class="card-cab"><h2 id="dash-decisoes">Onde agir primeiro</h2><a href="/painel/patch?aba=geral">Ver correções →</a></div>
{{if .Signals}}<ul class="dash-sinais">{{range .Signals}}<li><a href="{{.Href}}"><strong class="dash-contagem {{.Color}}">{{.N}}</strong><span><b>{{.Label}}</b><small>{{.Detail}}</small></span><span aria-hidden="true">→</span></a></li>{{end}}</ul>
{{else}}{{if .Issues}}<p class="muted">Nenhum acompanhamento adicional retornou nas consultas disponíveis. Resolva os avisos antes de concluir que não há pendências.</p>{{else}}<p class="muted">Nenhum acompanhamento adicional nas fontes consultadas. Confira a conformidade e os equipamentos prioritários abaixo.</p>{{end}}{{end}}</section>{{end}}

{{if .Show.sistemas}}<section aria-labelledby="dash-sistemas"><div class="card-cab"><h2 id="dash-sistemas">Composição do ambiente</h2><a href="/painel/inventario">Inventário →</a></div>
{{if .InventoryOn}}{{if .Systems}}<ul class="dash-barras">{{range .Systems}}<li><div class="dash-barra-rot"><span>{{.Label}}</span><strong>{{.N}} <small>{{.Pct}}%</small></strong></div><div class="dash-trilho" aria-hidden="true"><span class="sistema w{{.Pct}}"></span></div></li>{{end}}</ul><p class="dash-nota">Equipamentos ativos agrupados pela família informada no inventário.</p>{{else}}<p class="muted">O perfil dos sistemas aparecerá após o primeiro inventário.</p>{{end}}{{else}}<p class="muted">Inventário indisponível nesta consulta.</p>{{end}}</section>{{end}}

{{if .Show.execucoes}}<section aria-labelledby="dash-execucao"><div class="card-cab"><h2 id="dash-execucao">Execuções · últimos 7 dias</h2><a href="/painel/jobs">Ver execuções →</a></div>
{{if .JobsOn}}{{if .JobTotal}}<p class="dash-numero"><strong>{{.JobTotal}}</strong> jobs criados no período</p><ul class="dash-barras">{{range .Execution}}{{if .N}}<li><div class="dash-barra-rot"><span>{{.Label}}</span><strong>{{.N}} <small>{{.Pct}}%</small></strong></div><div class="dash-trilho" aria-hidden="true"><span class="{{.Color}} w{{.Pct}}"></span></div></li>{{end}}{{end}}</ul><p class="dash-nota">Estado atual dos jobs criados nos últimos 7 dias. Conclusão de um job não comprova, sozinha, conformidade do equipamento.</p>{{else}}<p class="muted">Nenhum job criado nos últimos 7 dias.</p>{{end}}{{else}}<p class="muted">Dados de execução indisponíveis nesta consulta.</p>{{end}}</section>{{end}}

{{if .Show.seguranca}}<section aria-labelledby="dash-seguranca"><div class="card-cab"><h2 id="dash-seguranca">Segurança e correções pendentes</h2><a href="/painel/patch">Investigar correções →</a></div>{{if and .ComplianceOn .FleetTotal}}{{template "dashboard-barras" .Security}}<p class="dash-nota">Percentuais sobre os {{.FleetTotal}} equipamentos avaliados. Um equipamento pode aparecer em mais de uma linha. Pendências podem vir de dados antigos; confira o estado no parque.</p>{{else}}<p class="muted">Sem avaliação disponível para apresentar os riscos.</p>{{end}}</section>{{end}}
{{if .Show.comunicacao}}<section aria-labelledby="dash-comunicacao"><div class="card-cab"><h2 id="dash-comunicacao">Comunicação dos equipamentos</h2><a href="/painel/inventario">Investigar contato →</a></div>{{if and .InventoryOn .Total}}{{template "dashboard-barras" .Communication}}<p class="dash-nota">Último contato recebido pelo servidor. Ausência de contato recente não comprova que o equipamento esteja desligado.</p>{{else}}<p class="muted">Sem dados de equipamentos ativos para mostrar a comunicação.</p>{{end}}</section>{{end}}
{{if .Show.campanhas}}<section aria-labelledby="dash-campanhas"><div class="card-cab"><h2 id="dash-campanhas">Situação das campanhas</h2><a href="/painel/campanhas">Ver campanhas →</a></div>{{if .CampaignsOn}}{{if .CampaignTotal}}<p class="dash-numero"><strong>{{.CampaignTotal}}</strong> campanhas consultadas</p>{{template "dashboard-barras" .Campaigns}}<p class="dash-nota">Estado atual das até 200 campanhas mais recentes. Campanhas pausadas exigem análise antes de retomar.</p>{{else}}<p class="muted">Nenhuma campanha cadastrada.</p>{{end}}{{else}}<p class="muted">Dados de campanhas indisponíveis nesta consulta.</p>{{end}}</section>{{end}}
</div>

{{if .Show.prioridades}}<section aria-labelledby="dash-prioridades"><div class="card-cab"><h2 id="dash-prioridades">Equipamentos para priorizar</h2><a href="/painel/parque">Abrir lista completa →</a></div>
{{if .ComplianceOn}}{{if .Priorities}}<p class="dash-nota">Primeiro os equipamentos com exploração conhecida, depois o estado de conformidade e o contato mais antigo. Abra o equipamento para conferir as evidências.</p>
<div class="tabela"><table><thead><tr><th scope="col">Equipamento</th><th scope="col">Estado e motivo</th><th scope="col">Pendências</th><th scope="col">Último contato</th></tr></thead><tbody>{{range .Priorities}}<tr><td><a href="{{.Href}}"><strong>{{.Name}}</strong></a>{{if .Exploited}}<span class="dash-risco">{{.Exploited}} com exploração conhecida</span>{{end}}</td><td><span class="estado {{.State}}">{{.Label}}</span>{{if .Reason}}<small class="dash-motivo">{{.Reason}}</small>{{end}}</td><td>{{.Pending}}</td><td>{{.Seen}}</td></tr>{{end}}</tbody></table></div>
{{if .More}}<p class="dash-nota">Mais {{.More}} equipamentos precisam de atenção na lista completa.</p>{{end}}
{{else}}{{if .FleetTotal}}<p class="muted">Nenhum equipamento fora do estado em dia nesta avaliação. Consulte os avisos e a atualização dos dados antes de encerrar a análise.</p>{{else}}<p class="muted">Sem equipamentos avaliados para priorizar.</p>{{end}}{{end}}
{{else}}<p class="muted">A priorização depende da avaliação de conformidade, indisponível nesta consulta.</p>{{end}}</section>{{end}}
<p class="dash-nota">Contato recente: até 2 h; sem dado recente na conformidade: mais de 7 dias. Esses limites têm finalidades diferentes. A página reúne o retrato atual das fontes, sem estimar tendências históricas.</p>
</div>
{{template "fim"}}{{end}}
{{define "dash-icone"}}
{{if eq . "computadores"}}` + ui.IcFrota + `
{{else if eq . "contato"}}` + ui.Icon(`<path d="M2 2l20 20M3 9a14 14 0 0 1 3-2M10 5a16 16 0 0 1 11 4M6 13a9 9 0 0 1 4-2M16 11l2 2M9 17a5 5 0 0 1 6 0M12 20v.1"/>`) + `
{{else if eq . "alertas"}}` + ui.IcAlertas + `
{{else if eq . "execucoes"}}` + ui.Icon(`<circle cx="12" cy="12" r="9"/><path d="m9 9 6 6m0-6-6 6"/>`) + `
{{else if eq . "conformidade"}}` + ui.IcEscudo + `
{{else if eq . "risco"}}` + ui.Icon(`<path d="M10.3 4a2 2 0 0 1 3.4 0l8 14a2 2 0 0 1-1.7 3H4a2 2 0 0 1-1.7-3zM12 9v4m0 4v.01"/>`) + `
{{end}}{{end}}
{{define "dashboard-barras"}}<ul class="dash-barras">{{range .}}<li>{{if .Href}}<a href="{{.Href}}"><span>{{.Label}}</span><strong>{{.N}} <small>{{.Pct}}%</small></strong></a>{{else}}<div class="dash-barra-rot"><span>{{.Label}}</span><strong>{{.N}} <small>{{.Pct}}%</small></strong></div>{{end}}<div class="dash-trilho" aria-hidden="true"><span class="{{.Color}} w{{.Pct}}"></span></div></li>{{end}}</ul>{{end}}
`

const dashboardCSS = `
.dashboard{width:100%}
.dash-cab,.dash-acoes,.dash-config-acoes{display:flex;align-items:center;flex-wrap:wrap;gap:.65rem}
.dash-cab{position:relative;justify-content:space-between;margin:0 0 1.35rem;gap:1rem}
.dash-cab h1{margin:0 0 .35rem;font-size:clamp(1.45rem,2.2vw,1.9rem);font-weight:700;letter-spacing:-.035em;line-height:1.25}
.dash-cab .muted{display:flex;align-items:center;gap:.38rem;margin:0;font-size:.82rem}
.dash-cab .ic{width:1.12rem;height:1.12rem;flex:none}.dash-cab .muted .ic{width:.94rem;height:.94rem}
.dash-personalizar{margin:0}
.dash-cab .dash-personalizar summary,.dash-acoes>a.btn{display:inline-flex;align-items:center;justify-content:center;gap:.5rem;min-height:2.6rem;
padding:.55rem 1rem;cursor:pointer;font-size:.84rem;font-weight:600;border-radius:9px;box-shadow:var(--sombra)}
.dash-personalizar summary{background:#fff;border:1px solid var(--borda);list-style:none}
.dash-personalizar summary::-webkit-details-marker{display:none}
.dash-personalizar[open] summary,.dash-personalizar summary:hover{background:#edf4ff;color:var(--azul);border-color:#b4c9ed}
.dash-acoes>a.btn{background:var(--azul);color:#fff}.dash-acoes>a.btn:hover{background:var(--azul-2)}
.dash-personalizar form{position:absolute;right:0;top:calc(100% + .6rem);z-index:5;width:min(38rem,100%);max-height:65dvh;overflow:auto;
background:#fff;padding:1.25rem;border:1px solid var(--borda);border-radius:var(--raio);box-shadow:0 10px 32px #10213b24}
.dash-personalizar fieldset{border:0;padding:1rem 0 0;margin:0;min-width:0}.dash-personalizar legend{font-size:.94rem;font-weight:600;padding:0}
.dash-opcoes{display:grid;grid-template-columns:repeat(auto-fit,minmax(min(15rem,100%),1fr));gap:.42rem}
.dash-opcoes label{display:flex;align-items:center;gap:.55rem;padding:.55rem;border-radius:7px;cursor:pointer;font-size:.84rem}
.dash-opcoes label:has(:checked){background:#f0f5fd}.dash-opcoes input{width:1rem;height:1rem;margin:0;flex:none}
.dash-config-acoes{padding-top:1rem;margin-top:1rem;border-top:1px solid var(--borda)}
.dash-kpis{grid-template-columns:repeat(3,minmax(0,1fr));gap:1rem;margin-bottom:1.25rem}
.dash-kpis .kpi{display:grid;grid-template-columns:minmax(0,1fr) auto;grid-template-rows:auto auto 1fr;gap:.2rem .5rem;padding:1.05rem 1.2rem;border-top-width:1px;border-top-color:var(--borda)}
.dash-kpis .kpi-rot{text-wrap:balance;grid-column:1;line-height:1.35;color:var(--muted)}
.dash-kpis .kpi-val{margin:.15rem 0;font-size:1.86rem;line-height:1.15;font-weight:700;letter-spacing:-.035em}
.dash-kpis .kpi-sub{grid-column:1/-1;font-size:.78rem;line-height:1.45}
.dash-icone{grid-column:2;grid-row:1/3;width:2.55rem;height:2.55rem;display:grid;place-items:center;border-radius:12px;background:#eaf1ff;color:var(--azul)}
.dash-icone .ic{width:1.38rem;height:1.38rem}
.dash-icone.v-verde{color:var(--verde-ok);background:#def7ee}.dash-icone.v-vermelho{color:var(--vermelho);background:#ffebed}
.dash-icone.v-laranja{color:var(--laranja);background:#fff2d9}.dash-icone.v-cinza{color:var(--muted);background:#edf1f7}
.dash-grade{display:grid;grid-template-columns:repeat(2,minmax(0,1fr));gap:0 1.15rem;align-items:start}
.dash-grade section{min-width:0;align-self:stretch}.dash-grade section:last-child:nth-child(odd){grid-column:1/-1}
.dashboard section .card-cab a{font-size:.81rem;font-weight:600;text-decoration:none}.dashboard section .card-cab a:hover{text-decoration:underline}
.dashboard .card-cab h2{font-size:1.02rem}
.dash-numero{color:var(--muted);font-size:.85rem;margin:.2rem 0 1rem}.dash-numero strong{font-size:1.55rem;color:var(--texto);margin-right:.25rem}
.dash-distribuicao{display:flex;align-items:center;flex-wrap:wrap;justify-content:center;gap:1rem 1.4rem}
.dash-anel{position:relative;flex:1 1 9rem;min-width:0;max-width:12.5rem}
.dash-anel svg{display:block;width:100%}
.dash-anel p{display:grid;place-content:center;text-align:center;position:absolute;inset:0;margin:0;font-size:.83rem;color:var(--muted)}
.dash-anel strong{color:var(--texto);font-size:1.9rem;letter-spacing:-.045em;line-height:1.25}
.dash-legenda{flex:1.6 1 14rem;max-width:34rem;list-style:none;margin:0;padding:0;min-width:0}
.dash-legenda a{display:grid;align-items:center;grid-template-columns:.6rem minmax(0,1fr) auto 2.4rem;gap:.58rem;text-decoration:none;
padding:.55rem .3rem;color:var(--texto);font-size:.84rem;font-variant-numeric:tabular-nums;line-height:1.38;border-radius:6px}
.dash-legenda a:hover{background:#f0f5fd}.dash-legenda li+li{border-top:1px solid var(--borda)}
.dash-legenda a span:first-child{height:.6rem;border-radius:50%;background:currentColor}
.dash-legenda a span+span::first-letter{text-transform:uppercase}.dash-legenda small{font-size:.77rem;color:var(--muted);text-align:right}
.dash-anel circle{stroke:currentColor}
.parte-em_dia{color:#119875}.parte-faltando{color:#e15260}.parte-reboot_pendente{color:#f3a12c}
.parte-sem_dado_recente{color:#617fc0}.parte-desconhecido{color:#a7b4c9}
.dash-barras{padding:0;margin:0;list-style:none}.dash-barras li{margin:0 0 .95rem}.dash-barras a,.dash-barra-rot{display:flex;justify-content:space-between;align-items:center;gap:.75rem;font-size:.86rem;text-decoration:none;color:var(--texto)}.dash-barras a:hover{text-decoration:underline}.dash-barras strong{font-variant-numeric:tabular-nums;white-space:nowrap}.dash-barras small{font-weight:400;color:var(--muted);margin-left:.5rem}
.dash-trilho{height:.55rem;border-radius:999px;background:#eaf0f7;overflow:hidden;margin-top:.4rem}.dash-trilho>span{display:block;height:100%;border:0;border-radius:999px}.dash-trilho .em_dia{background:var(--verde-ok)}.dash-trilho .faltando{background:var(--vermelho)}.dash-trilho .reboot_pendente{background:var(--laranja)}.dash-trilho .sem_dado_recente{background:#788398}.dash-trilho .desconhecido{background:#a0acbf}.dash-trilho .sistema{background:var(--azul)}
.dash-sinais{list-style:none;padding:0;margin:0}.dash-sinais li+li{border-top:1px solid var(--borda)}.dash-sinais a{display:flex;align-items:center;gap:.85rem;padding:.8rem 0;color:var(--texto);text-decoration:none}.dash-sinais a:hover b,.dash-sinais a:focus-visible b{color:var(--azul);text-decoration:underline}.dash-sinais a>span:last-child{color:var(--muted)}.dash-sinais a>span:nth-child(2){flex:1;min-width:0}.dash-sinais b{font-size:.86rem;font-weight:600}.dash-sinais small{display:block;color:var(--muted);font-size:.78rem;line-height:1.5;margin-top:.2rem}.dash-contagem{display:grid;place-items:center;flex:none;min-width:3.7rem;min-height:2.6rem;padding:.25rem;border-radius:.6rem;font-size:1.1rem;font-variant-numeric:tabular-nums}
.dash-nota{color:var(--muted);font-size:.78rem;line-height:1.6;margin:1rem 0 0}.dashboard .card-cab+.dash-nota{margin:0 0 1rem}.dash-motivo{display:block;max-width:40rem;color:var(--muted);margin-top:.35rem;line-height:1.5}.dash-risco{display:block;color:var(--vermelho);font-size:.76rem;margin-top:.35rem}.dashboard .aviso ul{padding-left:1.2rem;margin:.5rem 0}.dashboard .aviso>span{font-size:.8rem}
@media(min-width:1660px){
.dash-kpis{grid-template-columns:repeat(6,minmax(0,1fr))}
.dash-kpis .kpi{grid-template-rows:auto auto auto 1fr}
.dash-icone{grid-row:1;grid-column:1;margin-bottom:.4rem}
.dash-kpis .kpi-rot{grid-column:1/-1;min-height:2.3rem}
}
@media(max-width:1100px){.dash-kpis .kpi{padding:.95rem}.dash-icone{width:2rem;height:2rem;border-radius:9px}.dash-icone .ic{width:1.15rem;height:1.15rem}}
@media(max-width:820px),(min-width:961px) and (max-width:1080px){.dash-grade{grid-template-columns:minmax(0,1fr)}}
@media(max-width:740px){
.dash-kpis{grid-template-columns:repeat(2,minmax(0,1fr));gap:.7rem}
.dash-kpis .kpi{padding:.85rem}.dash-kpis .kpi-rot{font-size:.8rem}.dash-kpis .kpi-val{font-size:1.6rem}
.dash-kpis .kpi-sub{font-size:.75rem}.dash-cab{margin-bottom:1rem}.dash-acoes{width:100%}
.dash-acoes>a.btn,.dash-personalizar{flex:1 1 auto}
.dash-cab .dash-personalizar summary,.dash-acoes>a.btn{min-height:2.75rem;font-size:.8rem;padding:.5rem .65rem;gap:.4rem}
.dash-personalizar summary{width:100%}.dash-legenda a{min-height:2.75rem}
}
@media(max-width:530px){
.dash-kpis .kpi{grid-template-columns:minmax(0,1fr) auto;grid-template-rows:auto auto 1fr;gap:.24rem .35rem}
.dash-icone{grid-row:2;grid-column:2;align-self:center;width:1.7rem;height:1.7rem}.dash-icone .ic{width:1rem;height:1rem}.dash-kpis .kpi-rot{grid-column:1/-1;min-height:2.17rem}.dash-kpis .kpi-val{grid-column:1;grid-row:2}
.dash-anel{max-width:10rem}.dash-anel strong{font-size:1.6rem}.dash-acoes{gap:.45rem}
}
@media(max-width:350px){.dash-kpis{grid-template-columns:1fr}.dash-kpis .kpi-rot{min-height:0;grid-column:1}.dash-icone{grid-column:2;grid-row:1/3}.dash-acoes>a.btn,.dash-personalizar{flex-basis:100%}}
`
