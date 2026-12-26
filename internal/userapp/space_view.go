package userapp

import "github.com/tasantiago/patchd/internal/ui"

var spaceTmpl = `
{{define "espaco"}}{{with .Space}}
<header class="esp-titulo">
<h1>Liberar espaço</h1>
<span>` + ui.Icon(`<rect x="5" y="10" width="14" height="11" rx="2"/><path d="M8 10V7a4 4 0 0 1 8 0v3m-4 5v2"/>`) + `Só você vê estes dados</span>
</header>
{{if .Running}}
<section class="esp-espera" role="status"><span class="gira" aria-hidden="true"></span><h2>Conferindo o que ocupa o disco</h2><p>Esta página se atualiza sozinha em alguns instantes.</p></section>
{{else}}
{{if .Partial}}<p class="aviso atencao" role="status"><b>Análise parcial.</b> A leitura terminou antes de verificar todos os arquivos. Os tamanhos das pastas podem ser maiores.</p>{{end}}
<div class="esp-resumo">
<section class="esp-disco">
{{if .Total}}
<div class="esp-anel{{if ge .Used 90}} esp-cheio{{else if ge .Used 80}} esp-alerta{{end}}" role="img" aria-label="{{.Used}}% do disco em uso">
<svg viewBox="0 0 120 120" fill="none" stroke-width="11" aria-hidden="true">
<circle cx="60" cy="60" r="52" stroke="currentColor" opacity=".15"/>
{{if .Used}}<circle cx="60" cy="60" r="52" pathLength="100" stroke="currentColor" stroke-dasharray="{{.Used}} 100" transform="rotate(-90 60 60)"/>{{end}}
</svg>
<div><b>{{.Used}}%</b>em uso</div>
</div>
<div class="esp-volume"><h2>Espaço livre</h2><strong>{{.Free}}</strong>
<p>{{.Occupied}} usados de {{.Total}}</p>
{{if ge .Used 90}}<span class="selo erro">Disco quase cheio</span>{{end}}</div>
{{else}}
<div><h2>Espaço em disco</h2><p>Não foi possível ler a capacidade do disco.</p></div>
{{end}}
</section>
<section class="esp-limpeza">
<h2>Limpeza rápida</h2>
{{if .AskTrash}}
<div class="confirma" role="alert"><p><b>Esvaziar a Lixeira?</b> Depois de esvaziar, não dá para recuperar os arquivos.</p>
<div class="botoes"><form method="post" action="{{$.Base}}espaco"><button type="submit" name="acao" value="lixeira">Esvaziar ({{.Trash}})</button></form>
<a class="sec" href="{{$.Base}}?aba=espaco">Cancelar</a></div></div>
{{else if .NothingToMake}}
<div class="esp-item"><span class="esp-icone esp-ok">` + ui.Icon(`<path d="m5 12 4 4L19 6"/>`) + `</span>
<div>{{if .Partial}}<strong>Nenhum item para limpar até agora</strong>{{else}}<strong>Tudo limpo</strong><p>A Lixeira está vazia e não há temporários antigos para limpar.</p>{{end}}</div></div>
{{else}}
{{if or .Trash .TrashUnknown}}
<div class="esp-item"><span class="esp-icone esp-lixeira">` + ui.Icon(`<path d="M3 6h18M9 6V3h6v3m-9 0 1 15h10l1-15m-8 4v7m4-7v7"/>`) + `</span>
<div><strong>Lixeira</strong>{{if .TrashUnknown}}<p>O sistema não deixa ver daqui. Abra a Lixeira no computador.</p>
{{else}}<p>{{.Trash}} em arquivos excluídos</p>{{end}}</div>
{{if .Trash}}<a class="btn" href="{{$.Base}}?aba=espaco&amp;confirmar=lixeira" aria-label="Esvaziar a Lixeira">Esvaziar</a>{{end}}</div>
{{end}}
{{if .Temp}}
<div class="esp-item"><span class="esp-icone esp-temp">` + ui.Icon(`<path d="m10 4 1.9 6.1L18 12l-6.1 1.9L10 20l-1.9-6.1L2 12l6.1-1.9L10 4ZM18 2v5m-2.5-2.5h5M19 16v5m-2.5-2.5h5"/>`) + `</span>
<div><strong>Temporários antigos</strong><p>{{.Temp}} com mais de 7 dias</p></div>
<form method="post" action="{{$.Base}}espaco"><button type="submit" class="sec" name="acao" value="temporarios" aria-label="Limpar temporários antigos">Limpar</button></form></div>
{{end}}
{{end}}
</section>
</div>
<div class="esp-listas">
{{if .Files}}
<section class="esp-arquivos">
<h2>Maiores arquivos</h2><p>Abra a pasta para revisar os arquivos.</p>
<ul>{{range .Files}}{{template "esp-arquivo" .}}{{end}}</ul>
{{if .MoreFiles}}<details class="esp-mais"{{if .ShowFiles}} open{{end}}><summary><span>Ver mais {{len .MoreFiles}} {{if eq (len .MoreFiles) 1}}arquivo{{else}}arquivos{{end}}</span><span>Mostrar menos arquivos</span>` + ui.IcAbaixo + `</summary>
<ul>{{range .MoreFiles}}{{template "esp-arquivo" .}}{{end}}</ul></details>{{end}}
</section>
{{end}}
{{if .Places}}
<section class="esp-pastas">
<h2>Maiores pastas</h2><p>As barras comparam as pastas da sua conta.</p>
<ul>{{range .Places}}{{template "esp-pasta" .}}{{end}}</ul>
{{if .MorePlaces}}<details class="esp-mais"><summary><span>Ver mais {{len .MorePlaces}} {{if eq (len .MorePlaces) 1}}pasta{{else}}pastas{{end}}</span><span>Mostrar menos pastas</span>` + ui.IcAbaixo + `</summary>
<ul>{{range .MorePlaces}}{{template "esp-pasta" .}}{{end}}</ul></details>{{end}}
</section>
{{end}}
</div>
<p class="esp-rodape">` + ui.Icon(`<circle cx="12" cy="12" r="9"/><path d="M12 11v5m0-9v.2"/>`) + `<span>{{if .Files}}A lista mostra arquivos locais a partir de 50 MB. Nada é apagado ao abrir a pasta. {{else if not .Partial}}Nenhum arquivo de 50 MB ou mais foi encontrado. {{end}}Arquivos que estão só na nuvem ficam de fora.</span></p>
{{end}}{{end}}{{end}}

{{define "esp-arquivo"}}
<li id="arquivo-{{.N}}">
{{template "esp-icone" .Kind}}
<div class="esp-nome">
{{$curto := .ShortName}}{{if $curto}}<details class="esp-completo"><summary title="{{.Name}}"><strong><span class="sr">Mostrar nome completo de </span>{{$curto}}</strong><span>Recolher nome</span>` + ui.IcAbaixo + `</summary><strong>{{.Name}}</strong></details>
{{else}}<strong>{{.Name}}</strong>{{end}}
<div><span>{{.Dir}}</span> · <span title="Data de modificação"><span class="sr">Modificado em </span>{{.Since}}</span></div></div>
<b class="esp-tamanho">{{.Size}}</b>
<form method="post" action="{{.Base}}espaco"><input type="hidden" name="n" value="{{.N}}">
<button class="sec" type="submit" name="acao" value="abrir" aria-label="Abrir a pasta de {{.Name}}" title="Abrir a pasta de {{.Name}}">` + ui.Icon(`<path d="M3 18V6a2 2 0 0 1 2-2h5l2 3h6a2 2 0 0 1 2 2v2M3 18l3-7h16l-3 8a1.5 1.5 0 0 1-1.5 1H5a2 2 0 0 1-2-2Z"/>`) + `<span>Abrir pasta</span></button>
</form></li>
{{end}}

{{define "esp-pasta"}}
<li class="esp-{{.Kind}}">{{template "esp-icone" .Kind}}
<div><strong>{{.Name}}</strong><b class="esp-tamanho">{{.Size}}</b>
<svg class="esp-barra" viewBox="0 0 100 6" preserveAspectRatio="none" aria-hidden="true"><rect width="100" height="6" fill="currentColor" opacity=".17"/><rect width="{{.Percent}}" height="6" fill="currentColor"/></svg></div>
</li>
{{end}}

{{define "esp-icone"}}<span class="esp-icone esp-{{.}}" aria-hidden="true">
{{if eq . "compactado"}}` + ui.Icon(`<path d="M4 4h16v4H4zM5 8v12h14V8M10 12h4"/>`) + `
{{else if eq . "pacote"}}` + ui.IcTerceiros + `
{{else if eq . "imagem"}}` + ui.Icon(`<rect x="3" y="4" width="18" height="16" rx="3"/><circle cx="8" cy="9" r="1.5"/><path d="m4 18 5-5 3 3 4-5 5 5"/>`) + `
{{else if eq . "video"}}` + ui.Icon(`<rect x="3" y="4" width="18" height="16" rx="3"/><path d="m10 9 5 3-5 3z"/>`) + `
{{else if eq . "audio"}}` + ui.Icon(`<path d="M9 17V6l11-2v11M9 10l11-2"/><ellipse cx="6" cy="17" rx="3" ry="2.5"/><ellipse cx="17" cy="15" rx="3" ry="2.5"/>`) + `
{{else if eq . "download"}}` + ui.Icon(`<path d="M12 3v12m-5-5 5 5 5-5M4 16v4h16v-4"/>`) + `
{{else if eq . "desktop"}}` + ui.IcFrota + `
{{else if eq . "pasta"}}` + ui.Icon(`<path d="M3 18V6a2 2 0 0 1 2-2h5l2 3h7a2 2 0 0 1 2 2v9a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2Z"/>`) + `
{{else}}` + ui.Icon(`<path d="M14 3H6a1 1 0 0 0-1 1v16a1 1 0 0 0 1 1h12a1 1 0 0 0 1-1V8l-5-5ZM14 3v5h5M9 12h6M9 16h4"/>`) + `
{{end}}</span>{{end}}`

const spaceCSS = `
main.aba-espaco{max-width:75rem;font-variant-numeric:tabular-nums}
.esp-titulo{display:flex;flex-wrap:wrap;align-items:center;justify-content:space-between;gap:.4rem 1rem;margin-bottom:1.2rem}
.esp-titulo h1,.esp-resumo h2,.esp-listas h2{margin:0}
.esp-titulo span,.esp-rodape{display:flex;align-items:center;gap:.45rem;color:var(--muted);font-size:.83rem}
.esp-titulo .ic,.esp-rodape .ic{width:1rem;height:1rem}
.esp-espera{text-align:center;padding:3rem 1rem}
.esp-espera .gira{display:inline-block;width:2.25rem;height:2.25rem;border-width:4px;margin-bottom:1rem}
.esp-espera p,.esp-disco p,.esp-item p,.esp-listas p{color:var(--muted);font-size:.85rem;margin:.25rem 0 0;line-height:1.45}
.esp-resumo{display:grid;overflow:hidden;grid-template-columns:46% minmax(0,1fr);border:1px solid var(--borda);background:#fff;border-radius:var(--raio);box-shadow:var(--sombra);margin-bottom:1.25rem}
.esp-resumo section{border:none;margin:0;border-radius:0;box-shadow:none;display:flex;justify-content:center}
.esp-resumo .esp-disco{background:#f0f5ff;border-radius:var(--raio) 0 0 var(--raio);border-right:1px solid var(--borda);align-items:center;gap:clamp(1rem,2vw,2rem)}
.esp-anel{display:grid;place-items:center;flex:none;width:clamp(6.75rem,10vw,9rem);color:#3067e8}
.esp-anel.esp-alerta{color:#c67706}.esp-anel.esp-cheio{color:#c52d55}
.esp-anel svg,.esp-anel div{grid-area:1/1}
.esp-anel svg{width:100%;height:auto}
.esp-anel div{text-align:center;font-size:.8rem;color:var(--muted);line-height:1.3}
.esp-anel b{display:block;font-size:clamp(1.2rem,1.75vw,1.6rem);color:var(--texto);letter-spacing:-.04em}
.esp-volume h2{font-size:.95rem;color:var(--muted);font-weight:550}
.esp-volume strong{display:block;font-size:clamp(1.65rem,2.6vw,2.55rem);letter-spacing:-.045em;line-height:1.25;margin:.16rem 0}
.esp-volume .selo{display:inline-block;margin-top:.6rem}
.esp-limpeza{flex-direction:column;gap:.95rem}
.esp-limpeza .confirma{padding:.85rem 1rem;border-radius:12px;background:#fff6e0;color:#7a4b00}
.esp-limpeza .confirma button{background:#b32636;border-color:#b32636}
.esp-limpeza .confirma button:hover{background:#8f1a27}
.esp-limpeza .confirma a{color:inherit}
.esp-item{display:grid;grid-template-columns:auto minmax(0,1fr) auto;gap:.8rem;align-items:center}
.esp-item+.esp-item{border-top:1px solid var(--borda);padding-top:.85rem}
.esp-item p{margin-top:.05rem}
.esp-item :is(button,a.btn){min-width:6rem;border-color:#c5d7f1}
.esp-icone{width:2.5rem;height:2.5rem;border-radius:12px;display:grid;place-items:center;color:#2054bd;background:#e9f0ff;flex:none}
.esp-icone .ic{width:1.32rem;height:1.32rem}
.esp-icone:is(.esp-ok,.esp-temp,.esp-imagem){color:#08766a;background:#ddf7f2}
.esp-icone:is(.esp-compactado,.esp-pasta){color:#905408;background:#fff1d0}
.esp-icone:is(.esp-video,.esp-pacote,.esp-lixeira){color:#6142b8;background:#f2edff}
.esp-icone.esp-audio{color:#9d306e;background:#fce9f5}
.esp-icone.esp-pdf{color:#b33522;background:#fff0ed}
.esp-listas{display:grid;grid-template-columns:minmax(0,1.8fr) minmax(0,1fr);gap:1.25rem;align-items:start}
.esp-listas section{margin:0;padding-bottom:.5rem}
.esp-listas section:only-child{grid-column:1/-1}
.esp-listas ul{padding:0;margin:0;list-style:none}
.esp-listas section>ul{margin-top:.75rem}
.esp-listas li{display:grid;align-items:center;gap:.8rem;min-height:4.55rem;padding:.85rem 0;border-top:1px solid var(--borda)}
.esp-listas section>ul>li:first-child{border-top-color:transparent}
.esp-listas strong,.esp-tamanho,.esp-item strong{font-size:.91rem;font-weight:620;line-height:1.4}
.esp-tamanho{white-space:nowrap;font-size:.89rem}
.esp-arquivos li{grid-template-columns:auto minmax(0,1fr) auto auto}
.esp-nome{min-width:0}
.esp-nome strong{display:block;overflow-wrap:anywhere;min-width:0}
.esp-completo summary{list-style:none;cursor:pointer;display:inline-flex;align-items:center;gap:.25rem;max-width:100%}
.esp-completo summary .ic{color:var(--azul);width:1rem}
.esp-completo summary:hover strong{text-decoration:underline}
.esp-completo summary>span{color:var(--azul);font-size:.8rem}
.esp-completo[open] summary strong,.esp-completo:not([open]) summary>span{display:none}
.esp-nome div{font-size:.8rem;color:var(--muted);margin-top:.14rem}
.esp-nome span[title]{white-space:nowrap}
.esp-arquivos button.sec{display:flex;align-items:center;justify-content:center;gap:.45rem;white-space:nowrap;font-size:.825rem;min-height:2.5rem;padding:.5rem .7rem;border-color:transparent}
.esp-arquivos button:hover{background:#eef4ff}
.esp-pastas li{grid-template-columns:auto minmax(0,1fr)}
.esp-pastas li div{display:grid;grid-template-columns:minmax(0,1fr) auto;align-items:center;gap:.5rem}
.esp-barra{display:block;width:100%;height:.4rem;grid-column:1/-1;border-radius:1rem;color:#5483ec}
.esp-imagem .esp-barra{color:#15a495}.esp-pasta .esp-barra{color:#e7a446}
.esp-video .esp-barra{color:#926ee3}.esp-audio .esp-barra{color:#d268a6}
.esp-mais>summary{cursor:pointer;display:flex;justify-content:center;align-items:center;gap:.4rem;color:var(--azul);font-size:.88rem;font-weight:600;min-height:3rem;border-top:1px solid var(--borda)}
.esp-mais summary::-webkit-details-marker,.esp-completo summary::-webkit-details-marker{display:none}
.esp-mais>summary:hover{text-decoration:underline}
.esp-mais[open]>summary span:first-child,.esp-mais:not([open])>summary span+span{display:none}
.esp-mais[open]>summary .ic,.esp-completo[open] summary .ic{transform:rotate(180deg)}
.esp-rodape{align-items:flex-start;margin:1rem 0 0;line-height:1.5}
.esp-rodape .ic{margin-top:.12rem}
@media(max-width:1199px){
.esp-arquivos button span{display:none}
.esp-arquivos button.sec{width:2.75rem;min-height:2.75rem;padding:.4rem;background:#eef4ff}
.esp-arquivos button.sec:hover{border-color:var(--azul)}
.esp-listas{grid-template-columns:minmax(0,1.55fr) minmax(16rem,1fr);gap:1rem}
.esp-resumo .esp-disco,.esp-limpeza,.esp-listas section{padding-inline:1.1rem}
}
@media(max-width:1060px) and (min-width:961px),(max-width:800px){
.esp-listas{grid-template-columns:minmax(0,1fr)}
.esp-resumo{grid-template-columns:minmax(0,1fr)}
.esp-resumo .esp-disco{border-radius:var(--raio) var(--raio) 0 0;border-right:0;border-bottom:1px solid var(--borda);gap:1.5rem}
.esp-volume strong{font-size:2rem}
}
@media(max-width:550px){
.esp-titulo{flex-direction:column;align-items:flex-start;margin-bottom:1rem}
.esp-resumo .esp-disco{gap:.9rem;padding:1.3rem .9rem}
.esp-anel{width:clamp(5.6rem,25vw,7rem)}
.esp-volume strong{font-size:1.65rem}
.esp-volume p{font-size:.8rem}
.esp-listas li,.esp-item{gap:.6rem}
.esp-arquivos li{grid-template-columns:auto minmax(0,1fr) auto;row-gap:.2rem}
.esp-arquivos :is(.esp-icone,form){grid-row:1/3}
.esp-arquivos form{grid-column:3}
.esp-arquivos .esp-tamanho{grid-column:2;grid-row:2}
.esp-item :is(button,a.btn){padding:.55rem .65rem;min-width:0;min-height:2.75rem;display:inline-grid;place-items:center}
.esp-listas section,.esp-limpeza{padding-inline:.9rem}
.esp-icone{width:2.15rem;height:2.15rem;border-radius:10px}
}
`
