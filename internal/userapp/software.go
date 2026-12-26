package userapp

import "github.com/tasantiago/patchd/internal/ui"

// A imagem da categoria vem da própria Central, inclusive sem acesso à internet.
// O servidor anterior não mandava categoria e nesse caso usamos o pacote genérico.
func (it Item) CategoryID() string { return storeCategory(it) }

var softwareTmpl = `
{{define "figura-programa"}}{{$cat := .CategoryID}}<span class="figura-programa {{$cat}}" aria-hidden="true">
{{if eq $cat "navegadores"}}` + ui.Icon(`<circle cx="12" cy="12" r="9"/><path d="M3 12h18M12 3a14 14 0 0 0 0 18 14 14 0 0 0 0-18Z"/>`) + `
{{else if eq $cat "escritorio"}}` + ui.Icon(`<path d="M14 3H6a1 1 0 0 0-1 1v16a1 1 0 0 0 1 1h12a1 1 0 0 0 1-1V8l-5-5ZM14 3v5h5M9 12h6M9 16h4"/>`) + `
{{else if eq $cat "comunicacao"}}` + ui.Icon(`<path d="M21 11.5a8.7 8.7 0 0 1-9 8.5 10 10 0 0 1-4-.9L3 21l1.5-5A8.7 8.7 0 0 1 12 3a8.7 8.7 0 0 1 9 8.5ZM8 10h8M8 14h5"/>`) + `
{{else if eq $cat "multimidia"}}` + ui.Icon(`<rect x="3" y="4" width="18" height="16" rx="3"/><circle cx="8" cy="9" r="1.4"/><path d="m4 18 5-5 3 3 4-5 5 5"/>`) + `
{{else if eq $cat "utilitarios"}}` + ui.IcConfig + `
{{else if eq $cat "desenvolvimento"}}` + ui.Icon(`<path d="m7 7-5 5 5 5m10-10 5 5-5 5M14 4l-4 16"/>`) + `
{{else if eq $cat "sistemas"}}` + ui.IcSistema + `
{{else}}` + ui.IcTerceiros + `{{end}}</span>{{end}}

{{define "capa-atualizacoes"}}
<header class="capa-atualizacoes">
<div>
<h1>Atualizações para você</h1>
<p>{{if .Updates}}Feche os programas antes de atualizar. Você pode continuar trabalhando durante a instalação.{{else}}Nenhum programa com atualização para você neste computador.{{end}}</p>
{{if or .Windows .OS .Awaiting .Current (and .Reboot .Reboot.Options)}}
<nav class="atalhos" aria-label="Ir para">
{{if .Windows}}<a href="#sistema">` + ui.IcFrota + `Windows</a>{{else if .OS}}<a href="#sistema">` + ui.IcFrota + `Sistema</a>{{end}}
{{if and .Reboot .Reboot.Options}}<a href="{{.Base}}?aba=reinicio">` + ui.IcReinicio + `Agendar reinício</a>{{end}}
{{if .Awaiting}}<a href="#aguardando">Com a TI ({{len .Awaiting}})</a>{{end}}
{{if .Current}}<a href="#em-dia">Em dia ({{len .Current}})</a>{{end}}
</nav>{{end}}
</div>
<svg class="notebook" aria-hidden="true" viewBox="0 0 244 154" fill="none" stroke-linecap="round" stroke-linejoin="round">
<ellipse cx="123" cy="136" rx="100" ry="9" fill="#284c9e" opacity=".13"/>
<circle cx="118" cy="74" r="67" fill="#80aaff" opacity=".25"/>
<circle cx="118" cy="74" r="60" stroke="#ffffff" stroke-width="1.5" stroke-dasharray="2 6" opacity=".8"/>
<rect x="40" y="32" width="154" height="97" rx="10" fill="#234680"/>
<rect x="46" y="38" width="142" height="85" rx="5" fill="#edf6ff"/>
<path d="M46 50v-7a5 5 0 0 1 5-5h132a5 5 0 0 1 5 5v7" fill="#c5ddff"/>
<path d="M54 44h.1m6 0h.1m6 0h.1" stroke="#5373b4" stroke-width="3"/>
<path d="M27 124h180c0 6-5 10-11 10H38c-6 0-11-4-11-10" fill="#7399e7"/>
<path d="M27 124h180m-111 1h42" stroke="#314f90" stroke-width="3"/>
<circle cx="117" cy="86" r="28" fill="#3067ed"/>
<path d="M117 97V74m-10 10 10-10 10 10m-20 16h20" stroke="#fff" stroke-width="4"/>
<g transform="translate(172 72) rotate(8)"><rect width="42" height="42" rx="12" fill="#14967c" stroke="#fff" stroke-width="3"/><path d="m12 21 6 6 12-13" stroke="#fff" stroke-width="4"/></g>
<path d="M23 69h11m-5-6v12m177-50h12m-6-6v12" stroke="#568af1" stroke-width="3"/>
<circle cx="225" cy="62" r="4" fill="#f2ac44"/><circle cx="59" cy="14" r="4" fill="#2cb299"/>
</svg>
</header>{{end}}
{{define "atualizacoes"}}
{{template "capa-atualizacoes" .}}
{{with .Previous}}<p class="aviso andamento">Computador novo? {{if eq (len .Items) 1}}Falta um programa{{else}}Faltam {{len .Items}} programas{{end}} do que você usava antes ({{.Computer}}). <a href="{{$.Base}}?aba=loja#anterior">Ver a lista</a></p>{{end}}{{if or .Updates .Queue.Waiting .Queue.Failed}}
<section class="atualizar-programas"><div class="cab"><h2>Programas <span class="quantidade">{{len .Updates}}</span></h2>{{if .UpdateAll}}<form method="post" action="{{$.Base}}atualizar-tudo"><button type="submit">Atualizar tudo ({{.UpdateAll}})</button></form>{{end}}</div>
{{with .Queue}}{{if .Waiting}}<div class="fila" role="status"><span class="gira" aria-hidden="true"></span><span>Atualizando tudo, uma de cada vez: {{len .Waiting}} na fila. Deixe a Central aberta até terminar.</span><form method="post" action="{{$.Base}}cancelar-fila"><button class="sec" type="submit">Cancelar o restante</button></form></div>{{end}}
{{if .Failed}}<ul class="falhas">{{range .Failed}}<li>{{.}}</li>{{end}}</ul>{{end}}{{end}}
{{if .Updates}}<ul class="lista programas">{{range .Updates}}<li>{{template "figura-programa" .}}<div><strong>{{.Name}}</strong><span class="ver">{{.Installed}} → <b>{{.Target}}</b>{{if .Approval}} · com aprovação da TI{{end}}</span>{{if .Replaces}}<span class="det">Troca a instalação: a atual sai e o programa volta na versão nova em alguns minutos.</span>{{end}}</div>
{{if .Pending}}<span class="selo atencao">Com a TI (pedido nº {{.Pending}})</span>{{else if .Running}}<span class="selo andamento">Instalando</span>{{else if .Queued}}<span class="selo neutro">Na fila</span>{{else}}<form method="post" action="{{$.Base}}pedir"><input type="hidden" name="app" value="{{.App}}"><input type="hidden" name="action" value="atualizar">
<button type="submit" aria-label="{{if .Approval}}Pedir à TI para atualizar{{else}}Atualizar{{end}} {{.Name}}"{{if $.Busy}} disabled{{end}}>{{if .Approval}}Pedir à TI{{else}}Atualizar{{end}}</button></form>{{end}}</li>{{end}}</ul>
{{end}}
</section>{{end}}
{{template "windows" .}}{{template "sistema" .}}
{{if .Awaiting}}<section id="aguardando"><h2>Versão nova a caminho</h2><p class="nota">O fabricante já publicou uma versão mais nova destes programas; a equipe de TI confere e aprova antes de liberar. Depois disso, a atualização chega sozinha ou aparece acima para você atualizar.</p><ul class="lista programas">{{range .Awaiting}}<li>{{template "figura-programa" .}}<div><strong>{{.Name}}</strong><span class="ver">{{.Installed}} → {{.Newer}}</span></div><span class="selo atencao">aguardando a TI</span></li>{{end}}</ul></section>{{end}}
{{if .Current}}<section id="em-dia"><h2>Em dia</h2><ul class="lista programas">{{range .Current}}<li>{{template "figura-programa" .}}<div><strong>{{.Name}}</strong><span class="ver">{{.Installed}}</span></div><span class="selo sucesso">✓ em dia</span></li>{{end}}</ul></section>{{end}}
{{end}}
{{define "loja"}}{{with .Confirm}}<section class="confirma"><h1>Instalar {{.Name}}?</h1>
{{if .Approval}}<p>O pedido{{if .Target}} da versão <b>{{.Target}}</b>{{end}} vai para a aprovação da equipe de TI. Aprovado, a instalação começa sozinha, em segundo plano; você acompanha em Meus pedidos.</p>
{{else if not .Target}}<p>O programa será instalado neste computador, em segundo plano, e aparece no menu quando terminar. Pode levar alguns minutos; você pode continuar trabalhando.</p>
{{else if .PerUser}}<p>A versão <b>{{.Target}}</b> será instalada só para você (no seu usuário), em segundo plano, aprovada pela equipe de TI. Fique conectado até terminar: leva poucos minutos, e você pode continuar trabalhando.</p>
{{else}}<p>A versão <b>{{.Target}}</b> será instalada neste computador, em segundo plano, aprovada pela equipe de TI. Leva poucos minutos; você pode continuar trabalhando.</p>{{end}}
<div class="botoes"><form method="post" action="{{$.Base}}pedir"><input type="hidden" name="app" value="{{.App}}"><input type="hidden" name="action" value="instalar">
<button type="submit"{{if and $.Busy (not .Approval)}} disabled{{end}}>{{if .Approval}}Pedir à TI{{else}}Instalar agora{{end}}</button></form><a class="sec" href="{{$.StoreView}}">Cancelar</a></div></section>{{end}}
<header class="loja-filtro">
<div class="cab">{{if .Confirm}}<h2>Loja de programas</h2>{{else}}<h1>Loja de programas</h1>{{end}}
<a class="atalho-sugestao" href="#sugerir">Sugerir um programa ` + ui.Icon(`<path d="M12 5v14M5 12h14"/>`) + `</a></div>
{{if or .Cats .Install .Installed .Unavailable .Search}}
<form class="busca-loja" method="get" action="{{$.Base}}" role="search"><input type="hidden" name="aba" value="loja">{{if .Category}}<input type="hidden" name="categoria" value="{{.Category}}">{{end}}<label for="busca-loja" class="sr">Buscar programa pelo nome</label>` + ui.IcBusca + `<input id="busca-loja" type="search" name="busca" value="{{.Search}}" placeholder="Nome do programa" maxlength="60"><button type="submit">Buscar</button>{{if .Search}}<a class="sec" href="{{.StoreClear}}">Limpar</a>{{end}}</form>
{{if .Cats}}<nav class="cats" aria-label="categorias da loja">{{range .Cats}}<a href="{{.Href}}"{{if .Active}} class="ativa" aria-current="page"{{end}}>{{.Label}}<span class="n">{{.Count}}</span></a>{{end}}</nav>{{end}}

{{end}}</header>
{{if and .Previous (not .Filtered)}}<section id="anterior"><h2>Do seu computador anterior</h2><p class="nota">Estavam no {{.Previous.Computer}}, que você usou até {{.Previous.Last}}, e faltam neste. Instale só o que ainda precisa.</p><ul class="lista">{{range .Previous.Items}}<li><div><strong>{{.Name}}</strong><span class="ver">{{if .Target}}versão {{.Target}}{{else}}na versão deste sistema{{end}}{{if .PerUser}} · só no seu usuário{{end}}{{if .Approval}} · com aprovação da TI{{end}}</span></div>
{{if .Pending}}<span class="selo atencao">Com a TI (pedido nº {{.Pending}})</span>{{else}}<a class="btn" aria-label="{{if .Approval}}Pedir à TI{{else}}Instalar{{end}} {{.Name}}" href="{{$.StoreView}}&amp;confirmar={{.App}}">{{if .Approval}}Pedir à TI{{else}}Instalar{{end}}</a>{{end}}</li>{{end}}</ul></section>{{end}}
<section class="catalogo"><h2>Programas para instalar{{if .Install}} <span class="quantidade">{{len .Install}}</span>{{end}}</h2>
{{if .Install}}<ul class="vitrine">{{range .Install}}<li>{{template "figura-programa" .}}<div><strong>{{.Name}}</strong><span class="ver">{{if .Target}}versão {{.Target}}{{else}}na versão deste sistema{{end}}{{if .PerUser}} · só no seu usuário{{end}}{{if .Approval}} · com aprovação da TI{{end}}</span></div>
{{if .Pending}}<span class="selo atencao">Com a TI (pedido nº {{.Pending}})</span>{{else}}<a class="btn" aria-label="{{if .Approval}}Pedir à TI{{else}}Instalar{{end}} {{.Name}}" href="{{$.StoreView}}&amp;confirmar={{.App}}">{{if .Approval}}Pedir à TI{{else}}Instalar{{end}}</a>{{end}}</li>{{end}}</ul>
{{else if .Filtered}}<p class="vazio">Nenhum programa para instalar {{if .Search}}com “{{.Search}}” no nome{{if .Category}} nesta categoria{{end}}{{else}}nesta categoria{{end}}. <a href="{{.StoreAll}}">Ver todos</a></p>
{{else}}<p class="vazio">Nenhum programa novo disponível para você neste computador.</p>{{end}}
</section>
{{if .Installed}}<section><h2>Já instalados</h2><ul class="lista programas">{{range .Installed}}<li>{{template "figura-programa" .}}<div><strong>{{.Name}}</strong><span class="ver">{{.Installed}}</span></div><span class="selo sucesso">instalado</span></li>{{end}}</ul></section>{{end}}
{{if .Unavailable}}<section><h2>Indisponíveis agora</h2><ul class="lista programas">{{range .Unavailable}}<li>{{template "figura-programa" .}}<div><strong>{{.Name}}</strong><span class="ver">{{.Reason}}</span></div><span class="selo neutro">indisponível</span></li>{{end}}</ul></section>{{end}}
{{if not .Error}}<section id="sugerir" class="sugerir"><h2>Não achou o programa de que precisa?</h2><p class="nota">Sugira à equipe de TI. Ela avalia (licença, segurança, compatibilidade) e responde em Meus pedidos. A sugestão não instala nada.</p>
<form method="post" action="{{$.Base}}sugerir"><label for="sug-nome">Nome do programa</label><input id="sug-nome" type="text" name="nome" value="{{.SuggestName}}" minlength="2" maxlength="100" required autocomplete="off" placeholder="Ex.: editor de diagramas">
<label for="sug-detalhe">Para que você precisa <span class="opc">(opcional)</span></label><textarea id="sug-detalhe" name="detalhe" maxlength="500" rows="3" placeholder="Ex.: abrir os arquivos que recebo do fornecedor">{{.SuggestDetail}}</textarea>
<button type="submit">Sugerir à TI</button></form></section>{{end}}
{{end}}
`

const softwareCSS = `
.capa-atualizacoes{display:flex;align-items:center;justify-content:space-between;gap:1.2rem;
background:linear-gradient(105deg,#f1f7ff,#e1efff);border:1px solid #cbdefb;border-radius:var(--raio);padding:1.35rem 2rem;margin-bottom:1.2rem}
.capa-atualizacoes h1,.loja-filtro h1{font-size:clamp(1.5rem,2.4vw,2rem);letter-spacing:-.035em;margin:0}
.capa-atualizacoes p{margin:.5rem 0 0;max-width:52ch;color:#3d5478}
.notebook{width:24%;flex:none;max-width:14rem}
.atalhos{display:flex;flex-wrap:wrap;gap:.5rem;margin-top:1.1rem}
.atalhos a,.atalho-sugestao{display:inline-flex;align-items:center;gap:.4rem;color:var(--azul);font-size:.85rem;text-decoration:none;font-weight:600}
.atalhos a{border-radius:9px;background:#fff;border:1px solid #cedff7;padding:.45rem .8rem}
.atalhos a:hover{border-color:var(--azul)}
.atalho-sugestao:hover{text-decoration:underline}
.quantidade{display:inline-block;margin-left:.35rem;vertical-align:middle;font-size:.78rem;padding:.14rem .55rem;background:#eaf1ff;color:var(--azul);border-radius:999px}
ul.programas>li,.meus-pedidos ul.lista>li{gap:.9rem}
ul.programas li>div,.meus-pedidos ul.lista li>div{flex:1;gap:.12rem}
ul.programas form,.meus-pedidos .selo{flex:none}
ul.programas form button{min-width:7rem}
.atualizar-programas .programas button{color:var(--azul);border-color:#bfd3f7;background:#fff}
.atualizar-programas .programas button:hover{background:#eef5fd;border-color:var(--azul)}
.atualizar-programas .programas button:disabled{color:var(--muted);border-color:var(--borda);background:#f1f3f7}
.figura-programa,.meus-pedidos .estado-pedido{display:grid;place-items:center;flex:none;width:2.75rem;height:2.75rem;border-radius:12px;background:#e9f0ff;color:#2054bd}
.figura-programa .ic,.estado-pedido .ic{width:1.45rem;height:1.45rem}
.figura-programa.escritorio{color:#b33522;background:#fff0ed}
.figura-programa.comunicacao{color:#6142b8;background:#f2edff}
.figura-programa.multimidia{color:#9d306e;background:#fce9f5}
.figura-programa.utilitarios{color:#08766a;background:#ddf7f2}
.figura-programa.desenvolvimento{color:#125d8b;background:#e3f4ff}
.figura-programa.sistemas{color:#905408;background:#fff1d0}
.meus-pedidos .estado-pedido{border-radius:50%;width:2.25rem;height:2.25rem;padding:0}
.meus-pedidos .estado-pedido .ic{width:1.15rem;height:1.15rem}
.meus-pedidos ul.lista>li:has(form){align-items:flex-start}
.loja-filtro{margin-bottom:1.65rem}
.loja-filtro .cab{margin:0}.loja-filtro .busca-loja{position:relative}
.loja-filtro .busca-loja .ic{position:absolute;top:.9rem;left:1rem;color:var(--muted);pointer-events:none}
.loja-filtro .busca-loja input[type=search]{height:3rem;padding-left:2.8rem;font-size:.96rem;background:#fff;box-shadow:var(--sombra)}
.loja-filtro .busca-loja button{min-height:3rem;padding-inline:1.6rem}
.loja-filtro .busca-loja a{padding:.5rem}
.catalogo{padding:0;border:0;box-shadow:none;background:transparent}
.catalogo h2{margin:0 0 1rem}
.vitrine{display:grid;grid-template-columns:repeat(auto-fill,minmax(min(17.5rem,100%),1fr));gap:1rem;list-style:none;padding:0;margin:0}
.vitrine li{display:grid;grid-template-columns:auto minmax(0,1fr);gap:1rem .8rem;align-items:start;
padding:1.25rem;background:#fff;border:1px solid var(--borda);border-radius:var(--raio);box-shadow:var(--sombra)}
.vitrine li:focus-within,.vitrine li:has(a:hover){border-color:#98b9f7}
.vitrine strong{display:block;font-size:1.01rem;letter-spacing:-.015em;font-weight:650}
.vitrine .ver{display:block;margin-top:.15rem;font-size:.83rem}
.vitrine a.btn,.vitrine .selo{grid-column:1/-1;align-self:end}
.vitrine a.btn{background:#eef4ff;border-color:transparent}
.vitrine a.btn:hover{color:#fff;background:var(--azul)}
.vitrine .selo{padding:.55rem}
.catalogo .vazio{padding:1.1rem;background:#fff;border:1px solid var(--borda);border-radius:var(--raio)}
.aba-loja #sugerir{background:#f0f5ff}
.aba-loja #sugerir p{max-width:72ch}
.aba-loja #sugerir form{max-width:100%}
.aba-espaco .espaco{height:1.45rem}.aba-espaco .confirma{margin-top:1rem;padding:1rem;background:#fff6e0;border-radius:10px}
.aba-impressoras .lista form{display:flex;align-items:center;flex-wrap:wrap;gap:.6rem}
.aba-impressoras .lista>li>div{flex:1}
@media(max-width:700px){
.capa-atualizacoes{padding:1.1rem}.notebook{display:none}
.atalhos a{min-height:2.75rem}
.loja-filtro .busca-loja{display:grid;grid-template-columns:minmax(0,1fr) auto}
.loja-filtro .busca-loja button{padding-inline:1rem}.loja-filtro .busca-loja a{padding:0}
.loja-filtro .busca-loja input[type=search]{font-size:1rem;padding-inline:2.3rem .5rem}
.loja-filtro .busca-loja .ic{left:.65rem}
.aba-atualizacoes .cab form,.aba-atualizacoes .cab button,.horas button{width:100%}
ul.programas>li,.meus-pedidos ul.lista>li{display:grid;grid-template-columns:auto minmax(0,1fr);gap:.5rem .75rem}
ul.programas>li>:last-child,.meus-pedidos ul.lista>li>:last-child{grid-column:2;justify-self:start}
.vitrine{gap:.75rem}.vitrine li{padding:1rem}
.aba-impressoras .lista>li>div{flex-basis:100%}
}
`
