package api

// Componentes compartilhados pelas telas do parque e de relatórios.
const reviewCSS = `
/* Hierarquia nos painéis de consulta */
.lado nav .nav-context a.sub-ativo{background:#24416a;box-shadow:inset 3px 0 #8cbeff}
.lado .nav-section{font-size:.65rem}
main>h1+.muted{margin-top:-.55rem;line-height:1.55}
main>.abas a.ativa{box-shadow:inset 0 -2px var(--azul)}
main>.kpis .kpi{border-top:1px solid var(--borda);padding:1rem 1.15rem}
main>.kpis a.kpi.ativo{border-color:var(--azul)}
main>.kpis a.kpi .kpi-rot{display:flex;gap:.4rem;align-items:center;justify-content:space-between}
main>.kpis a.kpi .kpi-rot::after{content:"";width:.36rem;height:.36rem;border:solid currentColor;border-width:1.5px 1.5px 0 0;transform:rotate(45deg);flex:none}
main>.kpis a.kpi:is(:hover,:focus-visible) .kpi-rot{color:var(--azul)}
main>.kpis .kpi:has(.v-vermelho){box-shadow:inset 3px 0 var(--vermelho),var(--sombra)}
main>.kpis .kpi:has(.v-laranja){box-shadow:inset 3px 0 var(--laranja),var(--sombra)}
main>.kpis .kpi:has(.v-verde){box-shadow:inset 3px 0 var(--verde-ok),var(--sombra)}
main>.vazio,main>.card>p.vazio{padding:2rem 1.25rem;background:#f8faff}
main>.vazio strong,main>.card>p.vazio strong{display:block;color:var(--texto);font-size:1rem;margin-bottom:.3rem}
.painel-titulo{display:flex;align-items:center;gap:1rem;margin:0 0 1.3rem}
.painel-titulo h1{font-size:clamp(1.4rem,2vw,1.8rem);margin:0;letter-spacing:-.035em}
.painel-titulo p{margin:.15rem 0 0;color:var(--muted)}
.painel-titulo .btn{flex:none;margin-left:auto}
.painel-simbolo{display:inline-grid;place-items:center;color:var(--azul);background:#e8f0ff;height:2.8rem;width:2.8rem;border-radius:13px;flex:none}
.painel-simbolo svg{width:55%;height:55%}
.ex-regras>.card>details{margin:1.1rem 0 0;border:1px solid var(--borda);border-radius:10px;padding:.75rem 1rem}
.ex-regras>.card>details>summary{font-size:.9rem;color:var(--azul);font-weight:650;cursor:pointer}
.ex-regras .card-cab h2 span{font-size:.9rem;font-variant-numeric:tabular-nums}
.ex-regras .card-cab .muted,.av-lista .card-cab .muted{font-size:.84rem}
.av-lista>.abas{box-shadow:none;border:0;border-radius:0;border-bottom:1px solid var(--borda);padding:0 0 .6rem}
.av-lista .lote{margin-top:1rem}
.av-lista td .nivel-erro,.av-lista td .nivel-atencao{display:inline-block;padding:.18rem .55rem;border-radius:8px;font-size:.82rem}
.av-lista td .nivel-erro{color:#98263c;background:#ffedf0}
.av-lista td .nivel-atencao{color:#80500a;background:#fff2d6}
.av-lista .rel-totais{margin-bottom:1rem}
/* Resumo e planilhas */
.rel-topo{margin-bottom:.9rem;background:linear-gradient(114deg,#112c51,#184b79 66%,#136273)}
.rel-topo p{max-width:65ch}
.rel-topo a.btn{display:inline-flex;align-items:center;gap:.55rem;flex:none;padding:.68rem 1rem}
.rel-topo .ic{width:1.2rem;height:1.2rem}
.rel-barra,.rel-barra nav,.rel-totais,.rel-formatos{display:flex;align-items:center;flex-wrap:wrap;gap:.5rem}
.rel-barra,.rel-totais{justify-content:space-between;font-size:.88rem;gap:.7rem}
.rel-barra{margin-bottom:1rem}
.rel-barra a{font-weight:600;text-decoration:none;padding:.5rem .7rem;border-radius:8px}
.rel-barra a:hover,.rel-barra a:focus-visible{background:#e7efff;text-decoration:underline}
.rel-barra nav a{color:var(--texto);border:1px solid var(--borda);background:#fff}
.rel-totais{background:#f1f6ff;padding:.75rem 1rem;border-radius:12px;border:1px solid var(--borda)}
.rel-colunas{display:grid;grid-template-columns:repeat(2,minmax(0,1fr));gap:1.15rem;align-items:start}
section.rel-grupo{padding:0;margin:0 0 1.15rem;min-width:0}
.rel-grupo:target{outline:2px solid var(--azul);outline-offset:2px}
.rel-grupo h2{margin:0;padding:1rem 1.1rem;display:flex;gap:.7rem;align-items:center}
.rel-grupo .painel-simbolo{width:2.1rem;height:2.1rem;border-radius:10px}
#resumo-alertas .painel-simbolo{color:#954604;background:#fff1d9}
#resumo-atualizacoes .painel-simbolo{color:#11684f;background:#dff6ef}
#resumo-contato .painel-simbolo{color:#6346a7;background:#efeaff}
.rel-grupo p{margin:-.3rem 1.1rem .8rem;font-size:.84rem}
.rel-grupo ul{list-style:none;margin:0;padding:0}
.rel-grupo li{padding:.78rem 1.1rem;display:flex;align-items:center;gap:.75rem;border-top:1px solid var(--borda)}
.rel-grupo li:is(:hover,:focus-within){background:#f5f8ff}
.rel-item{display:flex;gap:.85rem;align-items:center;flex:1;min-width:0;text-decoration:none;color:var(--texto);font-size:.92rem;font-weight:600}
.rel-item:hover span,.rel-item:focus-visible span{color:var(--azul)}
.rel-item b{display:grid;place-items:center;min-width:3.2rem;padding:.32rem .5rem;border-radius:9px;background:#f1f5fc;font-size:1.04rem;font-variant-numeric:tabular-nums}
.rel-item b.v-vermelho{background:#fff0f2}.rel-item b.v-verde{background:#e5f8f1}.rel-item b.v-laranja{background:#fff4de}
.rel-item small{display:block;font-size:.79rem;font-weight:400}
.rel-formatos{gap:.35rem;flex:none}
.rel-formatos a{background:#fff;display:inline-flex;align-items:center;border:1px solid var(--borda);font-size:.8rem;font-weight:600;border-radius:8px;text-decoration:none;padding:.43rem .65rem}
.rel-formatos a:first-child{color:var(--verde-ok)}
.rel-formatos a:is(:hover,:focus-visible){border-color:currentColor;text-decoration:underline}
.rel-zero{position:absolute;width:1px;height:1px;clip-path:inset(50%);overflow:hidden}
@media(max-width:1190px){.rel-colunas{display:block}.rel-totais{margin-bottom:1rem}}
@media(max-width:700px){
.painel-titulo{flex-wrap:wrap;gap:.65rem}.painel-titulo>div{flex:1 1 70%}.painel-titulo .btn{margin:0}
.rel-topo{flex-direction:column;align-items:flex-start;gap:1rem}
.rel-topo a.btn{width:100%;justify-content:center}
.rel-barra nav{display:grid;grid-template-columns:repeat(2,minmax(0,1fr));width:100%;font-size:.82rem}
.rel-barra nav a{display:flex;align-items:center;justify-content:center;text-align:center}
.rel-grupo li{flex-wrap:wrap;gap:.5rem;padding:.85rem 1rem}
.rel-item{gap:.6rem;flex-basis:100%}
.rel-grupo .rel-formatos{margin-left:3.8rem}.rel-zero{display:none}
.rel-formatos a{padding:.58rem .84rem}
main>.kpis .kpi{padding:.8rem .85rem}
}
`
