package api

// Exclusivo do servidor: o tema e o executável da Central não são alterados.
const panelGuidanceCSS = `
/* Navegação do painel. O menu compacto expande sobre a página, sem deslocar a tabela. */
.lado{scrollbar-width:thin;scrollbar-color:#405573 transparent;background:#10213b}
.lado .marca{padding:.75rem 1.15rem;font-size:1.2rem;letter-spacing:-.025em;line-height:1.2;min-height:var(--barra-h)}
.lado .escudo{background:#3067ed;border-radius:11px;box-shadow:inset 0 1px 1px #ffffff40}
.lado nav{flex:1;min-height:0;padding:0}
.nav-lista{flex:1;overflow-y:auto;overscroll-behavior:contain;padding:.15rem 0 1rem;scrollbar-width:thin;scrollbar-color:#405573 transparent}
.nav-admin{border-top:1px solid #ffffff24;padding:.55rem 0}
.nav-admin .grupo{position:absolute;width:1px;height:1px;overflow:hidden;clip-path:inset(50%)}
@media(max-height:440px){.lado nav{flex:none}.nav-lista{overflow:visible}}
.lado .grupo{color:#9baecb;font-size:.64rem;letter-spacing:.13em;padding:0 1.35rem;margin:1.2rem 0 .45rem}
.lado nav a,.nav-tools>summary{margin:1px .7rem;border-radius:8px;padding:.47rem .72rem;gap:.75rem;font-size:.855rem;line-height:1.4;min-height:2.32rem}
.lado nav a .rot,.nav-tools>summary .rot{white-space:normal;overflow-wrap:anywhere}
.lado .ic{width:1.15rem;height:1.15rem}
.lado nav a.ativo{background:#285dd5;box-shadow:inset 0 1px 0 #ffffff27,0 2px 5px #05152d24}
.lado nav a:not(.ativo) .ic,.nav-tools>summary .ic{color:#acc0dd}
.lado .cont{flex:none;font-size:.69rem;padding:.09rem .38rem;font-variant-numeric:tabular-nums}
.lado .nav-section{display:flex;align-items:center;gap:.55rem;margin:.6rem .6rem .12rem;color:#adc3e2;font-size:.66rem;font-weight:650;letter-spacing:.075em;text-transform:uppercase}
.lado .nav-section:first-child{margin-top:.25rem}
.lado .nav-section::after{content:"";flex:1;border-top:1px solid #ffffff20}
.lado nav .nav-pendencias a{gap:.4rem}
.lado .nav-pendencias a[href*="instalador="] .cont{color:#512806;background:#ffd795}
.patch-atalhos{margin-bottom:.75rem}
.tp-quantidade{display:none}
@media(max-width:760px){
.kpis.tp-resumo{grid-template-columns:1fr;gap:.5rem}
.tp-resumo .kpi{display:flex;align-items:center;justify-content:space-between;padding:.65rem .9rem;gap:.5rem}
.tp-resumo .kpi-val{margin:0;font-size:1.2rem}
.tp-resumo .kpi-sub{display:none}
.tp-foco table,.tp-foco tbody{display:block}
.tp-foco thead{position:absolute;clip-path:inset(50%);width:1px;height:1px;overflow:hidden}
.tp-foco tr{display:flex;flex-wrap:wrap;align-items:center;gap:.5rem;padding:.9rem 1.1rem;border-top:1px solid var(--borda)}
.tp-foco td{padding:0;border:0;white-space:normal;overflow-wrap:anywhere;min-width:0}
.tp-foco td:not(.col-lote):first-child,.tp-foco td.col-lote+td{flex:1;font-size:1rem}
.tp-foco td:nth-last-child(3){flex-basis:100%}
.tp-foco td.num{margin-right:auto}
.tp-foco .tp-quantidade{display:inline}
}
.lado nav .nav-context{display:grid;gap:.1rem;margin:.2rem .7rem .35rem 1.95rem;padding-left:.5rem;border-left:1px solid #ffffff35}
.lado nav .nav-context a{margin:0;padding:.32rem .6rem;min-height:1.85rem;font-size:.8rem;white-space:normal;line-height:1.4}
.lado nav .nav-context a.sub-ativo,.lado nav .nav-context a.ativo{background:#ffffff12;box-shadow:none;color:#fff;font-weight:650}
.lado .nav-tools{margin:0;border:0;padding:0;background:transparent;color:var(--lado-texto)}
.nav-tools>summary{display:flex;align-items:center;cursor:pointer;list-style:none}
.nav-tools>summary::-webkit-details-marker,.page-guide>summary::-webkit-details-marker{display:none}
.nav-tools>summary:hover{background:var(--marinho-2);color:#fff}
.nav-tools>summary:focus-visible{outline:2px solid #a9c9f2;outline-offset:-2px}
.nav-chevron{margin-left:auto;font-size:1.2rem}.nav-tools[open] .nav-chevron{transform:rotate(90deg)}
.fechar-menu{display:none}
.barra-topo{gap:1rem;box-shadow:none}
.trilha{overflow:hidden;font-size:.88rem}.trilha .titulo{color:var(--texto);min-width:0}
.trilha .secao{overflow:hidden;text-overflow:ellipsis}.trilha a.secao{flex-shrink:1}
.barra-topo .busca-topo input{height:2.45rem;border-radius:10px;background:#f5f7fb;font-size:.84rem}
.busca-topo input::placeholder{color:#61718a}
.barra-topo .conta summary{gap:.65rem;padding:.3rem}
.conta .nome{line-height:1.4}.conta .nome strong,.conta .nome small{display:block;overflow:hidden;text-overflow:ellipsis}
.conta .nome strong{font-size:.84rem;font-weight:650}.conta .nome small{color:var(--muted);font-size:.73rem}
.conta summary .avatar{width:2.15rem;height:2.15rem;background:#e6efff;color:#1e4db4}
.conta-menu{width:min(18.5rem,calc(100vw - 2rem));min-width:0;overflow-wrap:anywhere;max-height:calc(100dvh - var(--barra-h) - 1rem);overflow:auto}
.conta-menu p{margin-bottom:.3rem}
.conta-menu>a{display:block;border-radius:7px;color:var(--texto);font-size:.86rem;font-weight:500;padding:.55rem .6rem;text-decoration:none}
.conta-menu>a:hover,.conta-menu>a:focus-visible{background:#edf3ff;color:var(--azul)}
.conta-menu .selos{display:flex;flex-direction:column;gap:.25rem;margin:.3rem 0 0;padding:.6rem;border-block:1px solid var(--borda)}
.conta-menu .selo{display:flex;justify-content:space-between;gap:.4rem;background:none;border:0;padding:0;white-space:normal;font-size:.78rem}
.header-help{display:inline-flex;align-items:center;justify-content:center;gap:.4rem;min-height:2.4rem;color:var(--muted);font-size:.85rem;font-weight:600;text-decoration:none;border-radius:8px;padding:.35rem .55rem;white-space:nowrap;list-style:none;cursor:pointer}
.header-help .ic{height:1.18rem;width:1.18rem}
.header-help:hover,.page-guide[open] .header-help{background:#eaf1ff;color:var(--azul)}
.page-guide{margin:0;padding:0;background:none;border:0;font-size:.85rem}
.page-guide-body{position:absolute;top:calc(100% + .45rem);right:1rem;width:min(26rem,calc(100vw - 2rem));max-height:calc(100dvh - var(--barra-h) - 1rem);overflow:auto;overflow-wrap:anywhere;padding:1.25rem;border:1px solid var(--borda);background:#fff;box-shadow:0 10px 36px #11264b24;border-radius:var(--raio)}
.page-guide-body h2{font-size:1.05rem;margin:.4rem 0}.page-guide-body p{margin:.25rem 0}
.page-guide-body ol{padding-left:1.3rem;margin:.8rem 0 1rem}.page-guide-body li{margin:.35rem 0}.page-guide-body a{font-weight:600}
@media(min-width:961px){
.menu-chk:checked~.lado:not(:hover):not(:focus-within) .nav-context,.menu-chk:checked~.lado .nav-chevron{display:none}
.menu-chk:checked~.lado:not(:hover):not(:focus-within) .nav-tools>summary{justify-content:center;padding:.6rem 0}
.menu-chk:checked~.lado:not(:hover):not(:focus-within) .cont{top:-.1rem;right:-.22rem}
.menu-chk:checked~.lado:not(:hover):not(:focus-within) a:has(+.nav-pendencias)::after{content:"";position:absolute;top:.3rem;right:.3rem;width:.55rem;height:.55rem;border-radius:50%;background:#ffd795}
.menu-chk:checked~.lado:is(:hover,:focus-within){width:var(--lado-w);box-shadow:0 10px 35px #07172f42}
.menu-chk:checked~.lado:is(:hover,:focus-within) .rot{display:block}
.menu-chk:checked~.lado:is(:hover,:focus-within) .marca{justify-content:flex-start;padding-inline:1.15rem}
.menu-chk:checked~.lado:is(:hover,:focus-within) .grupo{height:auto;margin:1.2rem 0 .45rem;background:none;padding:0 1.35rem}
.menu-chk:checked~.lado:is(:hover,:focus-within) nav a{justify-content:flex-start;padding:.47rem .72rem}
.menu-chk:checked~.lado:is(:hover,:focus-within) nav .nav-context a{justify-content:flex-start;padding:.32rem .6rem}
.menu-chk:checked~.lado:is(:hover,:focus-within) .cont{position:static;padding:.09rem .38rem}
}
@media(min-width:961px) and (max-width:1180px){.conta .nome{display:none}.barra-topo{gap:.5rem}.busca-topo{max-width:21rem}}
@media(max-width:960px){
.lado{width:min(19rem,90vw);visibility:hidden}.menu-chk:checked~.lado{visibility:visible}
.lado .marca{padding-right:3.4rem}
.fechar-menu{display:grid;place-items:center;position:absolute;top:.6rem;right:.5rem;width:2.75rem;height:2.75rem;cursor:pointer;border-radius:8px}
.fechar-menu:hover{background:var(--marinho-2)}
.menu-chk:focus-visible:checked~.lado .fechar-menu{outline:2px solid var(--lilas);outline-offset:-2px}
.lado nav a,.lado nav .nav-context a,.nav-tools>summary,.conta-menu>a,.header-help,.hamb{min-height:2.75rem}
.lado nav a,.nav-tools>summary{font-size:.92rem}.lado nav .nav-context a{font-size:.88rem}
.barra-topo{gap:.5rem}.barra-topo .conta{margin-left:0}.trilha{flex:1}.header-help{flex:none}
body:has(.menu-chk:checked){overflow:hidden}.menu-chk:checked~.area{visibility:hidden}
@supports(interactivity:inert){.menu-chk:checked~.area{visibility:visible;interactivity:inert}}
}
@media(max-width:600px){.barra-topo{gap:.3rem;padding-inline:.55rem}.barra-topo .conta summary{gap:.15rem}.conta summary .ic{display:none}.header-help{font-size:.8rem;padding:.25rem .4rem}.trilha{font-size:.82rem}}
.settings-navigation{margin-bottom:1.4rem;background:#fff;border:1px solid var(--borda);border-radius:var(--raio);box-shadow:var(--sombra)}
.settings-navigation>.abas{margin:0;padding:.45rem;background:none;border:0;box-shadow:none}
.settings-more{border-top:1px solid var(--borda);font-size:.84rem}
.settings-more>summary,.help-task>summary{cursor:pointer;list-style:none;border-radius:10px}
.settings-more>summary::-webkit-details-marker,.help-task>summary::-webkit-details-marker{display:none}
.settings-more>summary{display:flex;align-items:center;flex-wrap:wrap;gap:.4rem .8rem;padding:.7rem 1.2rem;font-weight:600;color:var(--texto)}
.settings-more>summary .ic,.help-task>summary .ic{width:1.15rem;height:1.15rem;color:var(--muted);margin-left:auto}
.settings-more[open]>summary .ic,.help-task[open]>summary .ic{transform:rotate(180deg);color:var(--azul)}
.settings-more>summary:hover,.help-task>summary:hover,.settings-more-links a:hover{background:#f4f7fb;color:var(--azul)}
.settings-current{color:var(--azul);font-size:.8rem}.settings-more[open] .settings-current{display:none}
.settings-more-links{display:grid;grid-template-columns:repeat(auto-fit,minmax(min(max(13rem,23%),100%),1fr));gap:.25rem;padding:.1rem .55rem .6rem}
.settings-more-links a{display:flex;align-items:center;padding:.6rem .65rem;border-radius:8px;text-decoration:none;color:var(--muted)}
.settings-more-links a.ativa{background:#eaf1ff;color:#194cb1;font-weight:650;box-shadow:inset 3px 0 0 var(--azul)}
.logo-acoes{min-width:0}.logo-acoes input[type=file]{width:100%;min-width:0}
.settings-start{margin:1.4rem 0}.settings-start>h2{font-size:1.15rem;margin:0 0 .3rem}.settings-start>p{margin:.3rem 0 1rem;font-size:.87rem}
.settings-task-grid{display:grid;grid-template-columns:repeat(auto-fit,minmax(min(max(18rem,30%),100%),1fr));gap:.9rem}
.settings-task-grid:has(>a:last-child:nth-child(4)){grid-template-columns:repeat(auto-fit,minmax(min(max(18rem,45%),100%),1fr))}
.settings-task-grid>a{display:grid;grid-template-columns:auto minmax(0,1fr);align-content:start;gap:.25rem .8rem;min-width:0;padding:1.15rem;background:#fff;border:1px solid var(--borda);border-radius:var(--raio);text-decoration:none;color:var(--texto);box-shadow:var(--sombra)}
.settings-task-grid .ic{grid-row:1/3;width:2.5rem;height:2.5rem;padding:.56rem;color:var(--azul);background:#eaf1ff;border-radius:11px}
.settings-task-grid strong{font-size:.93rem;line-height:1.4;font-weight:650}
.settings-task-grid span{font-size:.83rem;color:var(--muted);line-height:1.5}
.settings-task-grid>a:is(:hover,:focus-visible){border-color:#90afe9;color:var(--azul);background:#f9fbff;box-shadow:0 4px 14px #194cb112}
.settings-diagnostics,.settings-explanation{border:1px solid var(--borda);border-radius:10px;padding:.8rem 1rem;background:#fff;margin-bottom:1.25rem;font-size:.85rem}
.settings-diagnostics>summary,.settings-explanation>summary{cursor:pointer;color:#435970;font-weight:600}.settings-diagnostics[open]>summary{margin-bottom:1rem}.settings-diagnostics>.card{margin:0;box-shadow:none}.settings-explanation p{margin:.75rem 0 .2rem}
.param-source{font-size:.76rem;margin:.25rem 0}.param-source>summary{color:#4e6380;cursor:pointer}.param-source[open]{padding:.4rem .6rem;border-left:2px solid #c3d5ef;background:#f5f8fc}.param-source[open]>span{display:block;margin:.3rem 0}
.help-heading{margin:.25rem 0 1.25rem;max-width:46rem}.help-heading h1{font-size:clamp(1.5rem,2vw,1.9rem);letter-spacing:-.035em;margin:.25rem 0 .5rem}.help-heading p{color:var(--muted);font-size:.9rem;margin:0}
.help-search{display:flex;align-items:center;flex-wrap:wrap;gap:.55rem;padding:.6rem;border:1px solid var(--borda);border-radius:var(--raio);background:#fff;box-shadow:var(--sombra);margin-bottom:1.25rem}
.help-search input{flex:1 1 16rem;min-width:0;height:2.75rem;background:#f4f7fb;border-color:transparent}
.help-search button{display:inline-flex;align-items:center;justify-content:center;gap:.55rem;min-height:2.75rem;padding:0 1.1rem}
.help-search button .ic{width:1.1rem;height:1.1rem}.help-search a{padding:.55rem;font-size:.84rem}
.help-tasks{display:grid;grid-template-columns:repeat(auto-fit,minmax(min(26rem,100%),1fr));gap:.85rem}
.help-task{margin:0;min-width:0;border:1px solid var(--borda);border-radius:var(--raio);background:#fff;align-self:start;box-shadow:var(--sombra)}
.help-task>summary{display:grid;grid-template-columns:minmax(0,1fr) auto;gap:.3rem 1rem;padding:1.1rem 1.2rem;color:var(--texto)}
.help-task>summary .ic{grid-column:2;grid-row:1/3;align-self:center}
.help-task-title{font-weight:650;font-size:.95rem;line-height:1.45}
.help-task-summary{font-size:.84rem;color:var(--muted);line-height:1.5}
.help-task[open]>summary{background:#f4f7fb;color:var(--azul);border-radius:var(--raio) var(--raio) 0 0}
.help-task:has(.help-task-body:target){border-color:#759ed7;box-shadow:0 0 0 3px #245ab418}
.help-task-body{padding:.25rem 1.2rem 1.1rem;scroll-margin-top:12rem}
.help-task ol{font-size:.87rem;padding-left:1.3rem;margin:.6rem 0 1rem;line-height:1.65}.help-task li{margin:.6rem 0;padding-left:.25rem}
.help-task li::marker{color:var(--azul);font-weight:650}
.help-actions{display:flex;flex-wrap:wrap;gap:.45rem}.help-actions .btn{font-size:.8rem;white-space:normal}
.help-support{padding:1rem 1.2rem;margin-top:1.2rem;border:1px solid var(--borda);border-radius:var(--raio);color:var(--muted);font-size:.84rem}
.help-support h2{font-size:1rem;color:var(--texto);margin:0 0 .4rem}.help-support p{margin:.35rem 0}
@media(max-width:600px){
.settings-navigation>.abas a,.settings-more-links a,.settings-more>summary{display:flex;align-items:center;min-height:2.75rem}
.settings-more-links{grid-template-columns:1fr}.settings-task-grid>a{padding:1rem}
.help-search input{flex-basis:100%;width:100%;font-size:1rem}.help-search button{flex:1}
.help-task>summary{padding:1rem}.help-task-body{padding:0 1rem 1rem}
.help-actions{flex-direction:column}.help-actions a{text-align:center}
}
@media(max-width:600px){.page-guide-body{padding:.8rem}.settings-diagnostics{padding:.8rem}.settings-diagnostics>.card{padding:.8rem}}
`
