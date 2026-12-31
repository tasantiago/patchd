package userapp

// css: o que é da Central, por cima do layout do painel (ui.LayoutCSS, Aula 19.1b).
const css = `
:root{--marinho:#10213b;--marinho-2:#1b3456;--marinho-3:#224475;--lado-texto:#d2dced;--lilas:#a9c6ff;--destaque:#275bd4;
--azul:#2155c4;--azul-2:#16449e;--fundo:#f4f7fb;--borda:#dce5f2;--texto:#152947;--muted:#506585;--raio:16px;
--barra-h:4.1rem;--lado-w:16.5rem;--sombra:0 2px 4px #142d5210}
html{scroll-padding-top:calc(var(--barra-h) + 1rem)}
body{font-size:15px}
.lado{scrollbar-width:thin;scrollbar-color:#405573 transparent}
.lado .marca{flex:none;font-size:1.02rem;letter-spacing:-.02em;line-height:1.35}
.lado .marca small,.lado .usuario small{overflow:hidden;text-overflow:ellipsis}
.lado .escudo{border-radius:11px;background:#3067ed;box-shadow:inset 0 1px 1px #ffffff40}
.lado nav{flex:1;overflow-y:auto;overscroll-behavior:contain;scrollbar-width:thin;padding:.9rem 0}
.lado nav a{flex:none;font-size:.89rem;gap:.7rem;min-height:2.55rem;margin:1px .7rem;border-radius:9px;padding:.5rem .75rem}
.lado .grupo{color:#a5b7d3;margin:1.25rem 0 .4rem;padding:0 1.45rem;letter-spacing:.13em;font-size:.65rem}
.lado .grupo:first-child{margin-top:.3rem}
.lado .ic{width:1.15rem;height:1.15rem}
.lado nav a.ativo{background:#275bd4;box-shadow:inset 0 1px 0 #ffffff20,0 2px 5px #08193636}
.lado nav a.ativo .cont{background:#fff;color:#1644a5}
.lado .cont{background:#c52d55;flex:none;line-height:1.5}
.lado .cont.alerta{background:#a85205;color:#fff}
.lado .usuario{flex:none;border-top:1px solid #ffffff24;border-bottom:0;gap:.65rem;padding:.95rem 1.15rem}
.lado .usuario .rot{gap:.22rem}
.lado .usuario small{white-space:normal;overflow-wrap:anywhere;line-height:1.4;display:-webkit-box;-webkit-line-clamp:2;-webkit-box-orient:vertical}
.lado .avatar{background:#254475;color:#deebff;width:2.45rem;height:2.45rem}
.lado .agente{flex:none;font-size:.74rem;padding:0 1.15rem .9rem;color:#a5b7d3;white-space:nowrap}
.agente b{font-weight:500}
.fechar-menu{display:none}
.barra-topo{box-shadow:none;gap:.8rem}
.selos,.consulta{display:flex;align-items:center;gap:.95rem}
.consulta{gap:.4rem;color:var(--muted);font-size:.8rem;white-space:nowrap}
.consulta .ic,.btn-atualizar .ic{width:1rem;height:1rem}
.trilha .titulo{font-size:.92rem}
.btn-atualizar{display:inline-flex;align-items:center;gap:.5rem;padding:.5rem .85rem;border-radius:9px;color:var(--azul);border:1px solid var(--borda);text-decoration:none;font-size:.83rem;font-weight:600;white-space:nowrap}
button.btn-atualizar{background:#fff;line-height:1.5}
.btn-atualizar:hover{background:#eff5ff;border-color:var(--azul)}
main{max-width:68rem;margin:0 auto;padding:1.75rem 1.6rem 3rem;overflow-wrap:anywhere}
@media(min-width:961px){
.menu-chk:checked~.lado:is(:hover,:focus-within){width:var(--lado-w);box-shadow:0 10px 40px #09162d38}
.menu-chk:checked~.lado:is(:hover,:focus-within) .rot{display:block}
.menu-chk:checked~.lado:is(:hover,:focus-within) .usuario .rot{display:flex}
.menu-chk:checked~.lado:is(:hover,:focus-within) :is(.usuario,.marca){justify-content:flex-start;padding-inline:1.1rem}
.menu-chk:checked~.lado:is(:hover,:focus-within) .grupo{height:auto;margin:1.25rem 0 .4rem;background:none;padding:0 1.45rem}
.menu-chk:checked~.lado:is(:hover,:focus-within) nav a{justify-content:flex-start;padding:.5rem .75rem}
.menu-chk:checked~.lado:is(:hover,:focus-within) .cont{position:static;font-size:.7rem;min-width:1.35rem}
.menu-chk:checked~.lado:not(:hover):not(:focus-within) .cont{right:-.24rem;top:-.12rem}
}
@media(max-width:960px){
.lado{width:min(19rem,90vw);visibility:hidden}.menu-chk:checked~.lado{visibility:visible}
.lado .marca{padding-right:3.4rem}
.fechar-menu{position:absolute;right:.45rem;top:calc(var(--barra-h)/2 - 1.375rem);cursor:pointer;width:2.75rem;height:2.75rem;display:grid;place-items:center;border-radius:8px}
.fechar-menu:hover{background:var(--marinho-2)}
.menu-chk:checked:focus-visible~.lado .fechar-menu{outline:2px solid var(--lilas)}
.lado nav a,.hamb,.btn-atualizar{min-height:2.75rem}
.lado nav a{font-size:.95rem}
body:has(.menu-chk:checked){overflow:hidden}.menu-chk:checked~.area{visibility:hidden}
@supports(interactivity:inert){.menu-chk:checked~.area{visibility:visible;interactivity:inert}}
}
@media(max-height:460px){.lado nav{flex:none;overflow:visible}}
@media(max-width:700px){
:root{--barra-h:3.7rem}
main{padding:1rem .9rem 2rem}
.barra-topo{padding:0 .7rem;gap:.4rem}.consulta{display:none}
.btn-atualizar{min-width:2.75rem;justify-content:center;padding:.5rem}
.btn-atualizar .ic{width:1.15rem;height:1.15rem}
.btn-atualizar span{position:absolute;width:1px;height:1px;overflow:hidden;clip-path:inset(50%)}
}
@media(prefers-reduced-motion:reduce){.area,.lado{transition:none}}
.cab{display:flex;flex-wrap:wrap;align-items:center;justify-content:space-between;gap:1rem;margin:0 0 .75rem}.cab h1,.cab h2{margin:0}
.fila{display:flex;flex-wrap:wrap;align-items:center;gap:.7rem;padding:.65rem .85rem;border:1px solid #c3dbf5;background:#eef5fd;color:#0b3f73;border-radius:var(--raio);margin:0 0 .75rem}
a.btn-ir{flex:none;border:1px solid var(--borda);color:var(--azul);background:#fff;text-decoration:none}a.btn-ir:hover{background:#eef5fd}
ul.lista+h2{margin-top:1.4rem}ul.em-ordem{list-style:none;margin:0 0 1rem;padding:0;line-height:1.9;color:#14532d}
.fila form{margin-left:auto}button.sec{background:#fff;color:var(--azul)}button.sec:hover{background:#eef5fd}
ul.falhas{margin:0 0 .75rem;padding:.6rem .9rem .6rem 2rem;background:#fff6e0;border:1px solid #f6d68b;border-radius:var(--raio);color:#7a4b00;font-size:.88rem}
section{background:#fff;border:1px solid var(--borda);border-radius:var(--raio);box-shadow:var(--sombra);padding:clamp(1rem,2.3vw,1.55rem);margin:0 0 1.2rem}
h1,h2,h3{line-height:1.3;text-wrap:balance}
h1{font-size:clamp(1.3rem,2vw,1.65rem);font-weight:700;letter-spacing:-.03em;margin:0 0 1rem}
h2{font-size:1.06rem;font-weight:650;letter-spacing:-.015em;margin:0 0 .7rem}
main p{line-height:1.6}section>:last-child{margin-bottom:0}
main a{text-underline-offset:.18em}
main .ic{flex:none;width:1.15rem;height:1.15rem}
main :is(input,select,textarea):focus-visible{outline:2px solid var(--azul);outline-offset:2px}
main :is(input,select,textarea){color:inherit;accent-color:var(--azul)}
main :is(form,button,a.btn,a.btn-ir,summary,img,select){max-width:100%}
main form{min-width:0}
ul.lista{list-style:none;margin:0;padding:0}
ul.lista li{display:flex;align-items:center;justify-content:space-between;gap:1rem;padding:.95rem 0;border-top:1px solid var(--borda)}
ul.lista li:first-child{border-top:0}
ul.lista li div{display:flex;flex-direction:column;min-width:0}
ul.lista strong{font-weight:650}ul.lista>li:last-child{padding-bottom:0}
.ver{color:var(--muted);font-size:.85rem}.ver b{color:var(--texto)}
form{margin:0}
button{font:inherit;border:1px solid var(--azul);background:var(--azul);color:#fff;cursor:pointer}
button:hover{background:var(--azul-2)}button:disabled{color:#526686;background:#e2eaf5;border-color:#e2eaf5;cursor:not-allowed}
.selo{font-size:.82rem;font-weight:600;padding:.15rem .6rem;border-radius:999px;white-space:normal;text-align:center;border:0;max-width:100%}
.selo.sucesso{color:#14532d;background:#eaf7ee}.selo.andamento{color:#0b3f73;background:#eef5fd}.selo.atencao{color:#7a4b00;background:#fff6e0}
.selo.erro{color:#7f1d1d;background:#fbe9e9}.selo.neutro{color:var(--muted);background:#f1f3f5}
ul.motivos{margin:.25rem 0 0;padding-left:1.2rem}ul.motivos li{margin:.2rem 0}
.det{color:var(--muted);font-size:.8rem;margin-top:.15rem;overflow-wrap:anywhere;white-space:normal}
a.btn{display:inline-block;border:1px solid var(--borda);color:var(--azul);text-decoration:none;background:#fff}
button,a.btn,a.btn-ir{border-radius:9px;font-size:.88rem;font-weight:600;line-height:1.4;padding:.56rem 1rem;text-align:center;overflow-wrap:anywhere}
button.sec{border-color:#c5d7f1}
a.btn:hover{background:#eef5fd}
section.confirma{border-color:#9cc3ec;background:#f7fbff}.confirma p{margin:.25rem 0 1rem}
.botoes{display:flex;flex-wrap:wrap;align-items:center;gap:1rem}a.sec{color:var(--muted)}
.aviso.agendado{background:#eef5fd;border-color:#c3dbf5;color:#0b3f73}
form.horas fieldset{border:0;margin:0 0 1rem;padding:0;min-inline-size:0;display:grid;grid-template-columns:repeat(auto-fit,minmax(min(21rem,100%),1fr));gap:.65rem}
form.horas legend{font-weight:600;margin-bottom:.35rem}
form.horas label{display:flex;min-height:3.3rem;align-items:center;gap:.55rem;padding:.55rem .75rem;border:1px solid var(--borda);border-radius:9px;cursor:pointer;background:#fff}
form.horas label:hover{border-color:var(--azul)}form.horas label:has(input:checked){border-color:var(--azul);background:#eef5fd}
.vazio,.nota{color:var(--muted);margin:.25rem 0 0}.nota{font-size:.85rem;margin-top:.75rem}
.aviso{padding:.9rem 1.1rem;border-radius:12px;margin:0 0 1rem;border:1px solid transparent}
.aviso.sucesso{background:#eaf7ee;border-color:#bfe5c9;color:#14532d}.aviso.atencao{background:#fff6e0;border-color:#f6d68b;color:#7a4b00}.aviso.neutro{background:#f3f5f8;border-color:var(--borda)}
.aviso.erro{background:#fbe9e9;border-color:#ecb3b3;color:#7f1d1d}.aviso.andamento{background:#eef5fd;border-color:#c3dbf5;color:#0b3f73;display:flex;align-items:center;gap:.6rem}
.gira{width:14px;height:14px;border:2px solid #9cc3ec;border-top-color:var(--azul);border-radius:50%;animation:g 1s linear infinite;flex:none}
@keyframes g{to{transform:rotate(360deg)}}
@media(prefers-reduced-motion:reduce){.gira{animation:none}}
.loja-filtro{display:flex;flex-direction:column;gap:1rem}
nav.cats{display:flex;flex-wrap:wrap;gap:.4rem}
nav.cats a{display:inline-flex;align-items:center;gap:.4rem;padding:.4rem .75rem;border:1px solid var(--borda);border-radius:999px;background:#fff;color:var(--texto);text-decoration:none;font-size:.82rem;font-weight:550}
nav.cats a:hover{background:#f1f3f7}nav.cats a.ativa{background:var(--azul);border-color:var(--azul);color:#fff}
nav.cats .n{font-size:.75rem;color:var(--muted)}nav.cats a.ativa .n{color:#fff}
form.busca-loja{display:flex;align-items:center;gap:.5rem}
section.sugerir form{display:flex;flex-direction:column;gap:.35rem;margin-top:.75rem;max-width:44rem}
section.sugerir label{font-weight:600;font-size:.9rem;margin-top:.35rem}section.sugerir .opc{font-weight:400;color:var(--muted)}section.sugerir .perg label,section.sugerir .perg input{display:block;width:100%}section.sugerir .perg label{margin:.35rem 0}
section.sugerir input,section.sugerir textarea{font:inherit;font-size:.9rem;padding:.45rem .7rem;border:1px solid var(--borda);border-radius:9px;min-width:0}
section.sugerir select{font:inherit;font-size:.9rem;padding:.45rem .7rem;border:1px solid var(--borda);border-radius:9px;background:#fff;color:inherit;max-width:100%}.help-aviso,.aviso-ti{white-space:pre-line}.aviso.aviso-ti,.aviso.sem-ti{display:block}.lista li div form{margin-top:.5rem}section.sugerir textarea{resize:vertical}section.sugerir button{align-self:flex-start;margin-top:.5rem}
.resposta{font-size:.85rem;margin-top:.25rem;overflow-wrap:anywhere;white-space:pre-line}.det{white-space:pre-line}
pre.copiar{font:inherit;font-size:.9rem;white-space:pre-wrap;overflow-wrap:anywhere;user-select:all;-webkit-user-select:all;margin:.4rem 0 0;padding:.7rem .9rem;border:1px solid var(--borda);border-radius:9px;background:#f7f8fb;cursor:copy}
.lista li.ajuda{align-items:flex-start}.lista li.ajuda>div{flex:1 1 auto;min-width:0}
.lista .conversa{list-style:none;margin:.6rem 0;padding:0}.lista .conversa li{display:block;padding:.45rem .75rem;margin:0 0 .4rem;border:0;border-left:3px solid var(--borda);background:#f7f8fa;border-radius:4px;font-size:.88rem;overflow-wrap:anywhere;white-space:pre-line}.lista .conversa li.ti{border-left-color:var(--azul)}.lista .conversa small{display:block;margin:0 0 .15rem;font-size:.78rem}
.espaco{width:100%;height:.8rem}
.nota+.busca-loja{margin:.7rem 0 1rem}.guias{list-style:none;margin:.6rem 0 0;padding:0}.guias>li{padding:.7rem 0;border-top:1px solid var(--borda)}.guias summary{cursor:pointer;font-weight:600}.guias .passos{white-space:pre-line;overflow-wrap:anywhere;margin:.6rem 0;line-height:1.6}.guias form{display:flex;flex-wrap:wrap;gap:.5rem;align-items:center}
.talvez{margin:.6rem 0;padding:.5rem .8rem;border-left:3px solid var(--azul);background:#f7f8fa;border-radius:4px;font-size:.9rem}
.responder .nota{margin:0 0 .5rem}.foto-pronta img{display:block;max-width:100%;height:auto;border:1px solid var(--borda);border-radius:9px;margin:.6rem 0}.foto-acoes{display:flex;flex-wrap:wrap;gap:.5rem}.responder input[type=file]{display:block;margin:.4rem 0;max-width:100%}
.responder{margin:.5rem 0}.responder summary{cursor:pointer;font-weight:600;font-size:.9rem}.responder form{margin:.4rem 0 0}.responder textarea{display:block;width:100%;max-width:44rem;margin:0 0 .5rem;padding:.5rem .7rem;border:1px solid var(--borda);border-radius:9px;font:inherit}
.avaliar{margin-top:1rem}.avaliar p{margin:.5rem 0}.avaliar input[type=text]{font:inherit;font-size:.9rem;padding:.45rem .7rem;border:1px solid var(--borda);border-radius:9px;width:100%;max-width:26rem;box-sizing:border-box}
form.busca-loja input[type=search]{flex:1;font:inherit;font-size:.9rem;padding:.45rem .7rem;border:1px solid var(--borda);border-radius:9px;min-width:0}
@media (max-width:600px){form.busca-loja{flex-wrap:wrap}form.busca-loja input[type=search]{flex:1 1 100%}}
@media(max-width:600px){
ul.lista>li{flex-wrap:wrap;gap:.6rem .75rem}
ul.lista>li>div{flex:1 1 10rem}
.botoes,.cab{gap:.75rem}
button,a.btn,a.btn-ir,nav.cats a,form.busca-loja input[type=search]{min-height:2.75rem}
section.sugerir input,section.sugerir textarea,section.sugerir select,form.busca-loja input[type=search]{font-size:1rem}
}
.central-titulo{display:flex;align-items:center;gap:.8rem;margin:0 0 1.1rem}
.cab>.central-titulo,.central-titulo h1{margin:0}
.central-titulo>span,.central-glyph{display:grid;place-items:center;color:var(--azul);background:#e8f1ff;border-radius:13px;width:2.85rem;height:2.85rem;flex:none}
.central-titulo .ic,.central-glyph .ic{height:1.5rem;width:1.5rem}
.central-titulo h1{min-width:0}
ul.central-impressoras>li>div{flex:1 1 12rem}
.central-impressoras .central-glyph{border:1px solid var(--borda);background:var(--fundo);color:var(--muted)}
ul.sistemas-ti{align-items:stretch;margin:1.25rem 0}
ul.sistemas-ti li{position:relative;align-content:flex-start;padding:1rem 1.05rem 1rem 1.3rem;gap:.65rem}
ul.sistemas-ti li::before{content:"";position:absolute;inset:.95rem auto .95rem .5rem;width:3px;background:var(--muted);border-radius:3px}
ul.sistemas-ti .sistema-erro::before{background:#c4384a}
ul.sistemas-ti .sistema-atencao::before{background:#c47a11}
ul.sistemas-ti .sistema-sucesso::before{background:#18815c}
ul.sistemas-ti strong{flex:1 1 8rem;min-width:0}
ul.sistemas-ti .det{line-height:1.5}
@media(max-width:510px){
ul.central-impressoras>li>div{flex-basis:65%}
ul.central-impressoras>li>form{width:100%;display:flex;gap:.5rem;flex-wrap:wrap;align-items:center}
ul.central-impressoras>li>form>button{flex:1}
}
@media(prefers-reduced-motion:no-preference){a,button,form.horas label{transition:background-color .15s,border-color .15s,box-shadow .15s}}
`
