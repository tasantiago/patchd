package api

// provisionCSS: o Provisionamento. As cores são as do painel; o modo escuro sai daqui sozinho (internal/ui/dark.go).
const provisionCSS = `
a.btn.pv-principal{background:var(--azul);color:#fff;border-color:var(--azul)}a.btn.pv-principal:hover{background:var(--azul-2)}
.maq-acoes a.btn .ic,.pv-abas .ic,.pv-comeco a.btn .ic{width:1.05rem;height:1.05rem;margin-right:.4rem;vertical-align:-.2rem;flex:none}
.maq-acoes a.btn{display:inline-flex;align-items:center}
/* Navegação e busca da oficina. */
.pv-area{min-width:0;max-width:94rem;margin-inline:auto}
.pv-area button{white-space:normal;max-width:100%}
.pv-area a.btn{display:inline-flex;align-items:center;justify-content:center;border-color:var(--borda);padding:.48rem .85rem;line-height:1.3}
.pv-area a.btn:hover{border-color:var(--azul)}
.pv-area a.btn.pv-principal{border-color:var(--azul)}
.pv-abas{margin:0 0 1.15rem}
.pv-abas a{display:inline-flex;align-items:center;justify-content:center;min-height:2.4rem;font-weight:600}
.pv-hero{display:flex;align-items:center;justify-content:space-between;gap:1rem;padding:1.6rem 2rem;margin-bottom:1.15rem;border-radius:1rem;color:#fff;background:linear-gradient(115deg,#10274d,#19488d 72%,#245baa);box-shadow:0 4px 12px #12366914}
.pv-hero>div{flex:1;max-width:47rem;min-width:0}
.pv-hero h1{font-size:clamp(1.45rem,2.2vw,1.85rem);font-weight:700;letter-spacing:-.035em;line-height:1.25;color:inherit;margin:0}
.pv-hero p{margin:.4rem 0 0;color:#deebff;line-height:1.5}
.pv-art{width:24%;max-width:17rem;flex:none}
.pv-start{display:flex;flex-wrap:wrap;align-items:center;gap:.6rem 1.15rem;margin-top:1.1rem}
.pv-start a{display:inline-flex;align-items:center;gap:.5rem;font-size:.9rem;font-weight:600;text-decoration:none;color:#fff;padding:.55rem 0}
.pv-start .ic{width:1.15rem;height:1.15rem;flex:none}
.pv-start a:is(:hover,:focus-visible){text-decoration:underline}
.pv-start a:focus-visible{outline-color:currentColor}
.pv-preparar{display:flex;align-items:center;position:relative;flex:1 1 21rem;gap:.4rem;min-width:0;padding:.28rem;border-radius:.75rem;background:#fff;color:var(--texto)}
.pv-preparar>.ic{color:var(--muted);position:absolute;left:.9rem;pointer-events:none}
.pv-preparar input{flex:1;min-width:0;height:2.35rem;padding:.5rem .5rem .5rem 2.45rem;border-color:transparent;background:transparent;font-size:.95rem}
.pv-preparar input::placeholder{color:var(--muted);opacity:1}
.pv-preparar input:focus{outline-offset:-2px;outline-color:var(--azul)}
.pv-preparar button{min-height:2.35rem}
.pv-preparar button:focus-visible{outline-offset:1px}
@media(max-width:1180px){.pv-hero{padding:1.35rem}.pv-art{width:21%}}
@media(max-width:970px){.pv-art{display:none}}
@media(max-width:600px){
.pv-hero{padding:1.1rem}
.pv-start{gap:.35rem;margin-top:.85rem}
.pv-start a{flex:auto;justify-content:center}
.pv-preparar input{font-size:1rem}
.pv-preparar button{padding-inline:.65rem}
}
@media(max-width:450px){
.pv-preparar{flex-basis:100%;flex-wrap:wrap;padding:0;background:transparent}
.pv-preparar input{flex:1 1 100%;background:#fff;height:2.65rem}
.pv-preparar button{width:100%;min-height:2.5rem}
.pv-preparar button:focus-visible{outline-color:currentColor}
.pv-preparar>.ic{top:.75rem}
}
/* As mesmas cores identificam as quatro etapas na lista e na bancada. */
.pv-etapa:first-child .pv-ic{background:#fff2df;color:#945000}
.pv-etapa:nth-child(3) .pv-ic{background:#f2ecfb;color:#6941b1}
.pv-etapa:nth-child(4) .pv-ic{background:#e3f6f1;color:#0b7567}
.pv-funil{display:grid;grid-template-columns:repeat(4,minmax(0,1fr));gap:.9rem;margin:0 0 1.25rem}
.pv-etapa{position:relative;display:flex;flex-direction:column;background:#fff;border:1px solid var(--borda);border-radius:var(--raio);box-shadow:var(--sombra)}
.pv-etapa-link{display:grid;grid-template-columns:auto minmax(0,1fr);gap:.05rem .8rem;align-items:center;flex:1;align-content:start;padding:1rem 1.1rem;color:var(--texto);text-decoration:none;border-radius:var(--raio)}
.pv-etapa:hover{border-color:var(--azul)}.pv-etapa.ativa{background:#f2f7ff}
.pv-ic{grid-row:1/3;display:grid;place-items:center;width:2.7rem;height:2.7rem;border-radius:12px;background:#e8effd;color:#2055c3}.pv-ic .ic{width:1.45rem;height:1.45rem}
.pv-num{font-size:1.75rem;font-weight:700;line-height:1.05;letter-spacing:-.03em;font-variant-numeric:tabular-nums}
.pv-rot{font-weight:600;font-size:.9rem}
.pv-dica,.pv-alerta{grid-column:1/-1;margin-top:.55rem;font-size:.8rem}.pv-dica{color:var(--muted)}.pv-alerta{color:#8a5a00;font-weight:600}
.pv-etapa.vazia .pv-num{color:var(--muted)}.pv-etapa.vazia .pv-ic{background:#eef1f5;color:#5b6b82}
.pv-etapa.ativa{border-color:var(--azul);box-shadow:0 0 0 2px var(--azul)}
.pv-lista{list-style:none;margin:-1rem -1.25rem;padding:0}
.pv-item{display:grid;grid-template-columns:auto minmax(9rem,1.1fr) minmax(12rem,1.7fr) minmax(8rem,1.2fr) 11.6rem;gap:.3rem 1.1rem;align-items:center;padding:.9rem 1.25rem;border-top:1px solid var(--borda)}
.pv-item:first-child{border-top:0}.pv-item.pv-atencao{background:#fffaf0}.pv-atencao>.pv-nivel{color:#b06a00}
.pv-item>div{min-width:0;overflow-wrap:anywhere}.pv-item small{display:block}
.pv-quem a{font-weight:650;font-size:1rem;text-decoration:none}
.pv-quem a:hover,.pv-fim a:hover{text-decoration:underline}
.pv-lista .pv-item:has(a:hover),.pv-lista .pv-item:focus-within{box-shadow:inset 3px 0 var(--azul)}
.pv-item>div small{font-size:.8rem;line-height:1.45;margin-top:.1rem}
.pv-fazer a.btn{background:#edf4ff;border-color:#d4e3fc}
.pv-fazer a.btn:hover{background:#e2ecff}
.pv-fazer a.btn.sec{background:#fff}
.pv-fim a{text-decoration:none}
.pv-so{display:grid;place-items:center;width:2.4rem;height:2.4rem;border-radius:10px;background:#e8effd;color:#2055c3}.pv-so.linux{background:#f3ecfb;color:#6b3fa0}.pv-so .ic{width:1.25rem;height:1.25rem}
.pv-onde b{display:block}.pv-onde b::first-letter{text-transform:uppercase}.pv-onde{display:flex;flex-direction:column;gap:.4rem}.pv-item.pv-atencao .pv-onde b{color:#8a5a00}
.pv-mini{display:flex;gap:3px;max-width:13rem}.pv-mini i{flex:1;height:5px;border-radius:3px;background:#dfe5ee}.pv-mini i.feito{background:#1a7a42}.pv-mini i.agora{background:#2f6ae0}.pv-mini i.parou{background:#d98200}
.pv-para span{display:block}.pv-fazer{text-align:right}.pv-fazer a.btn{white-space:nowrap}
.pv-fazer a.btn.sec{border-color:var(--borda);color:var(--texto)}
.pv-fim{list-style:none;margin:-.4rem 0;padding:0}.pv-fim li{display:grid;grid-template-columns:minmax(8rem,1fr) 6.5rem minmax(0,2.4fr) auto;gap:.2rem 1rem;align-items:center;padding:.55rem 0;border-top:1px solid var(--borda)}.pv-fim li:first-child{border-top:0}
.pv-fim a{font-weight:600}.pv-fim .nivel-pill{justify-self:start}
.pv-guia{list-style:none;counter-reset:g;margin:0;padding:0;display:grid;grid-template-columns:repeat(auto-fit,minmax(min(15rem,100%),1fr));gap:1.2rem}
.pv-guia li{counter-increment:g;color:var(--muted)}.pv-guia li::before{content:counter(g);display:grid;place-items:center;width:2rem;height:2rem;margin-bottom:.6rem;border-radius:50%;background:#e8effd;color:#2055c3;font-weight:700}
.pv-guia b{color:var(--texto)}.pv-guia .btn{display:inline-block;margin-top:.6rem}
.pv-cab{display:flex;flex-wrap:wrap;align-items:center;gap:.6rem 1rem;margin:.25rem 0 1.1rem}.pv-cab .maq-id{flex:1 1 18rem;min-width:0}.pv-cab h1{margin:0 0 .15rem;overflow-wrap:anywhere}.pv-cab p{margin:0;overflow-wrap:anywhere}.pv-cab .pv-so{width:3.1rem;height:3.1rem;border-radius:14px}.pv-cab .pv-so .ic{width:1.6rem;height:1.6rem}
@media(min-width:601px){.pv-cab h1{font-size:1.62rem;letter-spacing:-.03em}}
.pv-trilha{list-style:none;display:grid;grid-template-columns:repeat(5,minmax(0,1fr));margin:0 0 1.25rem;padding:1.1rem .6rem 1rem;background:#fff;border:1px solid var(--borda);border-radius:var(--raio);box-shadow:var(--sombra)}
.pv-trilha li{position:relative;display:flex;flex-direction:column;align-items:center;text-align:center;gap:.05rem;padding:0 .3rem;color:var(--muted);min-width:0;overflow-wrap:anywhere}
.pv-trilha li+li::before{content:"";position:absolute;top:.95rem;right:calc(50% + 1.25rem);left:calc(-50% + 1.25rem);height:3px;border-radius:2px;background:#dfe5ee}.pv-trilha li.feito+li::before{background:#1a7a42}
.pv-bola{display:grid;place-items:center;width:2rem;height:2rem;margin-bottom:.35rem;border-radius:50%;border:3px solid #cfd8e5;background:#fff;font-weight:700}.pv-bola .ic{width:1.1rem;height:1.1rem}
.pv-trilha .feito .pv-bola{background:#1a7a42;border-color:#1a7a42;color:#fff}.pv-trilha .agora .pv-bola{border-color:#2f6ae0;box-shadow:0 0 0 4px #e8effd}.pv-trilha .agora .pv-bola::after{content:"";width:.7rem;height:.7rem;border-radius:50%;background:#2f6ae0}.pv-trilha .parou .pv-bola{background:#fff4dc;border-color:#d98200;color:#8a5a00}
.pv-trilha b{font-size:.9rem;font-weight:600}.pv-trilha .feito b,.pv-trilha .agora b{color:var(--texto)}.pv-trilha .agora b{font-weight:700}.pv-trilha .parou b{color:#8a5a00}.pv-trilha small{font-size:.75rem;line-height:1.35}
.pv-duas{display:grid;grid-template-columns:minmax(0,1fr) minmax(17rem,21rem);gap:0 1.25rem;align-items:start}.pv-duas>*{min-width:0}
.pv-lado h2{margin:0 0 .4rem}.pv-lado h3{margin:1.1rem 0 .4rem;font-size:.8rem;font-weight:650;color:var(--muted)}.pv-lado h2+h3{margin-top:.4rem}.pv-lado dl.dados{gap:.3rem .9rem;font-size:.88rem}.pv-lado dl.dados dt{max-width:8rem}
.pv-agora{border-color:#a9c0ee;box-shadow:0 0 0 3px #e8effd}.pv-agora.pv-atencao{border-color:#e6c07a;box-shadow:0 0 0 3px #fff4dc}
.pv-vez{margin:0 0 .15rem;color:#2055c3;font-weight:650;font-size:.86rem}.pv-atencao>.pv-vez{color:#8a5a00}
.pv-titulo{display:flex;flex-wrap:wrap;align-items:baseline;justify-content:space-between;gap:.2rem 1rem;margin:0 0 .9rem}.pv-titulo h2{margin:0;font-size:1.25rem;letter-spacing:-.015em}.pv-titulo .muted{font-size:.84rem}.pv-titulo>*{min-width:0;overflow-wrap:anywhere}
.pv-checks{list-style:none;margin:0 0 1rem;padding:0;display:grid;gap:.6rem}.pv-checks li{display:grid;grid-template-columns:auto minmax(0,1fr);gap:.65rem;overflow-wrap:anywhere}.pv-checks b{display:block}
.pv-nivel{color:#16692f}.pv-nivel .ic{width:1.35rem;height:1.35rem;display:block}.pv-checks .n-atencao .pv-nivel{color:#b06a00}.pv-checks .n-grave .pv-nivel{color:#a12424}
.pv-agora .acoes{display:flex;flex-wrap:wrap;gap:.6rem;margin:1rem 0 .4rem}.pv-agora>:last-child{margin-bottom:0}.pv-agora button.perigo{background:#b42323;border-color:#b42323;color:#fff}.pv-agora button.perigo:hover{background:#971c1c}
.pv-iso td,.pv-iso code{overflow-wrap:anywhere;white-space:normal}.pv-iso td:last-child{white-space:nowrap;overflow-wrap:normal}
#dominio pre{margin:.7rem 0 .9rem;max-width:none;overflow-x:auto}#dominio>p{margin:0 0 .7rem}
form.pv-pen{gap:0}.pv-passo-corpo{display:grid;gap:.9rem;margin-top:.9rem}.pv-passo-corpo>*{margin:0;min-width:0}.pv-passo-corpo .acoes{margin:.2rem 0 0}.pv-passo-corpo p.muted{font-size:.85rem}
form.pv-pen:has(input[name=disco][value=escolher]:checked) .so-apagar{display:none}.pv-caminho{overflow-wrap:anywhere;font-weight:600}
form.pv-varios{gap:1.1rem}form.pv-varios .card{margin:0}form.pv-varios fieldset.escolhas{max-width:none;margin:0}form.pv-varios .pv-passos{margin:0}form.pv-varios .pv-passos p{margin:.6rem 0 0}form.pv-varios .campo{max-width:none}form.pv-varios .so-apagar{max-width:28rem}form.pv-varios .card>p{margin:0}
.pv-marcar{list-style:none;margin:-1.8rem -1.25rem 0;padding:0;border-bottom:1px solid var(--borda)}.pv-marcar li{display:flex;align-items:center;gap:1rem;padding-right:1.25rem;border-top:1px solid var(--borda)}.pv-marcar li:first-child{border-top:0}.pv-marcar li:has(input:checked){background:#eef5fd}
.pv-marcar label{flex:1;display:grid;grid-template-columns:auto minmax(9rem,1fr) minmax(0,2fr);gap:.2rem 1rem;align-items:center;padding:.75rem 0 .75rem 1.25rem;cursor:pointer;min-width:0}.pv-marcar label span{min-width:0;overflow-wrap:anywhere}.pv-marcar small{display:block}.pv-marcar li>a{font-size:.88rem}
.pv-imagem-de{display:flex;flex-wrap:wrap;gap:.7rem;margin:0 0 1.1rem}.pv-imagem-de a{display:flex;align-items:center;gap:.75rem;padding:.7rem 1.1rem .7rem .8rem;background:#fff;border:1px solid var(--borda);border-radius:var(--raio);color:var(--texto);text-decoration:none;min-width:0;overflow-wrap:anywhere}.pv-imagem-de a:hover{border-color:var(--azul)}.pv-imagem-de a.ativa{border-color:var(--azul);box-shadow:0 0 0 1px var(--azul)}.pv-imagem-de small{display:block}
.pv-campos{display:grid;grid-template-columns:repeat(auto-fit,minmax(min(15rem,100%),1fr));gap:1rem 1.2rem;align-items:start}
.pv-passos{list-style:none;counter-reset:p;margin:0 0 1rem;padding:0;display:grid;gap:.75rem}.pv-passos li{counter-increment:p;position:relative;padding-left:2.5rem;min-height:1.75rem;overflow-wrap:anywhere}.pv-passos li::before{content:counter(p);position:absolute;left:0;top:-.1rem;display:grid;place-items:center;width:1.75rem;height:1.75rem;border-radius:50%;background:#e8effd;color:#2055c3;font-weight:700;font-size:.88rem}
.pv-mais{margin:.6rem 0 0}.pv-mais>summary,.pv-outras summary{cursor:pointer;font-weight:600;font-size:.9rem;padding:.35rem 0}.pv-mais[open]>summary{margin-bottom:.7rem}
.pv-outras details+details{border-top:1px solid var(--borda)}.pv-outras summary{font-weight:500}
.pv-feitos .opcao:has(input:checked) span{color:var(--muted)}
.pv-historia{list-style:none;margin:.6rem 0 1rem;padding:0}.pv-historia li{position:relative;display:flex;flex-direction:column;gap:.05rem;padding:0 0 .9rem 1.3rem;font-size:.88rem;overflow-wrap:anywhere}.pv-historia li::before{content:"";position:absolute;left:.1rem;top:.42rem;width:.6rem;height:.6rem;border-radius:50%;background:#2f6ae0}.pv-historia li:not(:last-child)::after{content:"";position:absolute;left:.34rem;top:1.15rem;bottom:-.3rem;width:2px;background:#dfe5ee}.pv-historia li:last-child{padding-bottom:0}.pv-historia b{font-weight:600}
.pv-achar h2{margin:.2rem 0 .8rem;font-size:1.3rem}.pv-achar form.busca input{font-size:1.1rem;min-height:3rem}.pv-achar form.busca button{min-height:3rem;padding-inline:1.4rem}
.pv-tipos{list-style:none;margin:1.4rem 0 0;padding:1.2rem 0 0;border-top:1px solid var(--borda);display:grid;grid-template-columns:repeat(auto-fit,minmax(min(14rem,100%),1fr));gap:1rem 1.6rem}.pv-tipos b,.pv-tipos span{display:block}.pv-tipos span{margin-top:.15rem;color:var(--muted);font-size:.88rem}
@media(min-width:1101px){.pv-achados .pv-item{grid-template-columns:auto minmax(9rem,1fr) minmax(9rem,1.4fr) auto}}
form.pv-ficha{counter-reset:bloco}form.pv-ficha .card{margin:0;gap:1.1rem}form.pv-ficha .card>p{margin:0}form.pv-ficha .card>h2+p{margin-top:-.3rem}.pv-campos.dois{grid-template-columns:repeat(auto-fit,minmax(min(22rem,100%),1fr))}form.pv-ficha details .pv-campos+.campo{margin-top:1rem}form.pv-ficha .campo{max-width:none}form.pv-ficha .pv-nome{max-width:22rem}form.pv-ficha fieldset.escolhas{max-width:none;margin:0}
fieldset.pv-imagens,fieldset.pv-grupos{display:grid;grid-template-columns:repeat(auto-fill,minmax(min(17rem,100%),1fr));gap:.6rem}fieldset.escolhas.pv-imagens legend,fieldset.escolhas.pv-grupos legend{grid-column:1/-1}
fieldset.escolhas.pv-imagens .opcao{align-items:center;gap:.75rem;padding:.8rem .9rem;border-radius:10px}fieldset.escolhas.pv-imagens .opcao input{margin:0;order:3;margin-left:auto}fieldset.escolhas.pv-imagens .opcao .pv-so{display:grid;flex:none}fieldset.escolhas.pv-imagens .opcao:has(input:checked){box-shadow:0 0 0 1px var(--azul)}fieldset.escolhas .opcao small.pv-sugere{color:#16692f;font-weight:600}
.pv-gravar{display:flex;flex-wrap:wrap;align-items:center;gap:.6rem 1.1rem}.pv-gravar .muted{font-size:.88rem}
.entrega .pv-de{color:var(--muted);font-weight:500}.entrega .pv-falta li{grid-template-columns:auto minmax(0,1fr) auto;align-items:start;padding:.75rem 0;border-top:1px solid var(--borda)}.entrega .pv-falta{gap:0;margin:.4rem 0 0}.entrega .pv-falta b{display:inline}.pv-texto{display:block;margin-top:.1rem}.pv-checks .n-nada .pv-nivel{color:var(--muted)}.pv-falta a.btn,.pv-falta form button{border-color:var(--borda);color:var(--texto);white-space:nowrap}.pv-falta form{margin:0}.pv-acertar{display:flex;flex-wrap:wrap;gap:.4rem;justify-content:flex-end}#senha-bios .acoes{display:flex;flex-wrap:wrap;gap:.6rem;margin:.8rem 0 0}#senha-bios form{margin:0}.pv-digita{margin:.2rem 0 1rem}.pv-digita .senha-bios{font-size:clamp(1.35rem,6vw,2.4rem);white-space:nowrap}.pv-senha .pv-passos .dados{margin:.5rem 0 0}.pv-bios p{margin:0 0 .6rem}.pv-bios p:last-child{margin:0}
.pv-conformes{margin:1.1rem 0 .6rem;font-size:.86rem;font-weight:650;color:#16692f}.pv-bons{grid-template-columns:repeat(auto-fill,minmax(min(15rem,100%),1fr));gap:.7rem 1.2rem;margin:0;font-size:.9rem}.entrega form.pv-ficha{margin:0}.entrega form.pv-ficha p{margin:0}.entrega .pv-principal-col .card{overflow:visible}
@media print{.entrega .pv-duas{display:flex;flex-direction:column}.entrega .pv-lado{order:-1;display:grid;grid-template-columns:1fr 1fr;gap:0 1.5rem}.entrega .pv-lado .so-papel{grid-column:1/-1}.entrega .pv-lado .so-papel dl.dados{grid-template-columns:max-content minmax(0,1fr) max-content minmax(0,1fr)}.entrega .pv-cab{margin:0}.entrega .pv-cab .pv-so{display:none}.entrega .pv-cab h1{font-size:1.2rem}.entrega .pv-principal-col{display:flex;flex-direction:column}.entrega .pv-depois{order:5}.entrega .pv-checks{font-size:.8rem;gap:.15rem 1rem;line-height:1.35}.entrega .pv-checks li{gap:.4rem}.entrega .pv-falta li{padding:.25rem 0}.entrega .pv-texto{display:inline;margin:0 0 0 .3rem}.entrega .pv-bons{grid-template-columns:1fr 1fr}.entrega .pv-bons b{display:inline}.entrega .pv-nivel .ic{width:.95rem;height:.95rem}.entrega .pv-conformes{margin:.4rem 0 .2rem;font-size:.8rem}.entrega .pv-agora{box-shadow:none}.entrega .pv-titulo{margin:0}.entrega .pv-titulo h2{font-size:.95rem}.entrega .pv-conformes,.entrega .pv-nivel{color:#000!important}}
.bn-quadro{display:grid;grid-template-columns:repeat(5,minmax(0,1fr));gap:.8rem;align-items:start;margin:0 0 1.25rem}
.bn-coluna{min-width:0;margin:0;padding:0;background:#edf3fc;border:1px solid var(--borda);border-top:3px solid #2f6ae0;border-radius:var(--raio);overflow:hidden}
.bn-coluna:first-child{background:#fbf6ed;border-top-color:#c68428}
.bn-coluna:nth-child(3){background:#f3f0fc;border-top-color:#8658cc}
.bn-coluna:nth-child(4){background:#ebf7f6;border-top-color:#149487}
.bn-coluna:last-child{background:#eaf6ef;border-top-color:#1a7a42}
.bn-coluna.bn-vazia{background:#f4f7fb;border-top-color:#cfd8e5}
.bn-coluna li:focus-within,.bn-coluna li:has(a:hover){border-color:var(--azul)}
.bn-coluna .bn-atencao strong{font-weight:650}
.bn-coluna>header{min-height:5rem}
.bn-tempos ol li{border:0;background:#f4f7fb;border-radius:.7rem;padding:.9rem 1rem}
.bn-tempos ol li:last-child{background:#eaf2ff;color:var(--azul)}
.bn-tempos li>span,.bn-tempos li>small{display:block}
.bn-tv .bn-coluna>header{min-height:0}
.bn-coluna>header{display:grid;grid-template-columns:minmax(0,1fr) auto;gap:0 .5rem;align-items:center;padding:.7rem .8rem .55rem}.bn-coluna h2{margin:0;font-size:.98rem;line-height:1.25}.bn-coluna>header p{grid-column:1/-1;margin:0;color:var(--muted);font-size:.78rem}
.bn-n{font-size:1.18rem;display:inline-grid;place-items:center;min-width:1.8em;min-height:1.8em;padding:.25rem;border-radius:.65em;background:#fff;font-weight:700;line-height:1;font-variant-numeric:tabular-nums}.bn-vazia .bn-n{color:var(--muted)}
.bn-coluna ul{list-style:none;margin:0;padding:0 .5rem .1rem}.bn-coluna li{display:grid;grid-template-columns:minmax(0,1fr) auto;gap:.15rem .5rem;align-items:baseline;margin:0 0 .5rem;padding:.6rem .7rem;background:#fff;border:1px solid var(--borda);border-radius:8px;box-shadow:0 1px 2px rgba(16,24,40,.05);overflow-wrap:anywhere}
.bn-coluna li>a{font-weight:700;color:var(--azul);text-decoration:none}.bn-coluna li>a:hover{text-decoration:underline}.bn-ha{color:var(--muted);font-size:.78rem;white-space:nowrap}.bn-coluna li>strong,.bn-nota,.bn-coluna li>small{grid-column:1/-1;font-size:.8rem;line-height:1.4}.bn-coluna li>small{color:var(--muted)}.bn-nota::first-letter,.bn-coluna li>strong::first-letter{text-transform:uppercase}
.bn-coluna li.bn-atencao{background:#fff8ec;border-color:#e6c07a}.bn-coluna li>strong,.bn-alerta{color:#8a5a00}.bn-mais{margin:0;padding:.1rem .8rem .8rem;color:var(--muted);font-size:.84rem}
.bn-alerta{display:inline-block;padding:.2rem .7rem;border-radius:999px;background:#fff4dc;font-size:.85rem;letter-spacing:0;vertical-align:middle;font-weight:650}
.bn-tempos ol{list-style:none;margin:0;padding:0;display:grid;grid-template-columns:repeat(4,minmax(0,1fr));gap:1rem}.bn-tempos li{min-width:0;padding-left:.9rem;border-left:3px solid #cfd8e5}.bn-tempos li:last-child{border-left-color:#2f6ae0}.bn-tempos b{display:block;font-size:1.5rem;letter-spacing:-.02em;line-height:1.2}.bn-tempos span{display:block;font-weight:600;font-size:.9rem}.bn-tempos small{color:var(--muted)}
.bn-tv main{max-width:none;padding:clamp(.8rem,1.4vw,2rem)}.bn-topo{display:flex;flex-wrap:wrap;align-items:center;gap:.6rem 1.4rem;margin:0 0 clamp(.8rem,1.2vw,1.6rem)}.bn-topo h1{margin:0;font-size:clamp(1.5rem,2.2vw,3.4rem)}.bn-topo time{font-size:clamp(1.6rem,2.8vw,4.4rem);font-weight:700;line-height:1;font-variant-numeric:tabular-nums}.bn-topo a.btn{margin-left:auto}.bn-topo .bn-alerta{font-size:clamp(1rem,1.3vw,2rem)}
@media(min-width:1101px){.bn-tv .bn-coluna h2{font-size:clamp(1rem,1.25vw,2rem)}.bn-tv .bn-n{padding:0;min-width:0;min-height:0;background:transparent;font-size:clamp(1.8rem,2.8vw,4.4rem)}.bn-tv .bn-coluna>header p,.bn-tv .bn-imagem{display:none}.bn-tv .bn-coluna li>a{font-size:clamp(1rem,1.35vw,2.1rem)}.bn-tv .bn-ha,.bn-tv .bn-coluna li>strong,.bn-tv .bn-nota,.bn-tv .bn-coluna li>small,.bn-tv .bn-mais{font-size:clamp(.85rem,.98vw,1.5rem)}.bn-tv .bn-tempos .card-cab{display:none}.bn-tv .bn-tempos b{font-size:clamp(1.4rem,1.9vw,3rem)}.bn-tv .bn-tempos span{font-size:clamp(.9rem,1vw,1.6rem)}.bn-tv .bn-tempos small{display:none}}
@media(max-width:1100px){.bn-quadro{grid-template-columns:repeat(2,minmax(0,1fr))}.bn-tempos ol{grid-template-columns:repeat(2,minmax(0,1fr))}}
@media(max-width:600px){.bn-quadro{grid-template-columns:minmax(0,1fr)}.bn-coluna.bn-vazia .bn-mais{display:none}}
form.im-form:has(input[name=instalador]:checked):not(:has(input[name=instalador][value=outro]:checked)) .so-outra,form.im-form:has(input[name=instalador][value=outro]:checked) .so-pen,form.im-form:has(input[name=instalador]:checked):not(:has(input[name=instalador][value=windows]:checked)) .so-windows,form.im-form:has(input[name=midia][value=microsoft]:checked) .so-propria,form.im-form:has(input[name=instalador][value=windows]:checked) .so-linux{display:none}.im-form .so-windows pre{margin:0;max-width:none;overflow-x:auto}.im-lida{font-weight:600}.so-propria pre{margin:.6rem 0;max-width:none;overflow-x:auto}.so-windows{display:grid;gap:1rem}.so-windows p{margin:0}
.im-cartoes{list-style:none;margin:0 0 1.25rem;padding:0;display:grid;grid-template-columns:repeat(auto-fill,minmax(min(22rem,100%),1fr));gap:1rem}.im-cartoes .card{display:flex;flex-direction:column;gap:.9rem;margin:0;min-width:0}.im-cartoes header{display:flex;align-items:flex-start;gap:.8rem}.im-cartoes header>div{flex:1;min-width:0;overflow-wrap:anywhere}.im-cartoes header .pv-so{flex:none}.im-cartoes h2{margin:0;font-size:1.02rem}.im-cartoes header p{margin:.1rem 0 0;font-size:.84rem}
.im-cartoes dl.dados{font-size:.88rem;gap:.3rem .9rem}.im-cartoes footer span{min-width:0;overflow-wrap:anywhere}.im-cartoes footer{display:flex;flex-wrap:wrap;justify-content:space-between;gap:.2rem 1rem;margin-top:auto;padding-top:.7rem;border-top:1px solid var(--borda);font-size:.8rem}.im-parada .pv-so{opacity:.55}
.im-versoes{margin-top:1.25rem}.im-versoes>ol{list-style:none;margin:0;padding:0}.im-versoes>ol>li{display:flex;flex-wrap:wrap;gap:.5rem 1rem;align-items:flex-start;justify-content:space-between;padding:.8rem 0;border-top:1px solid var(--borda)}.im-versoes>ol>li>div{flex:1 1 16rem;min-width:0;overflow-wrap:anywhere}.im-versoes small{display:block}.im-versoes div ul{margin:.35rem 0 0;padding-left:1.1rem;font-size:.86rem}.im-versoes form{margin:0}
.hi-quando small,.hi-que small,.hi-que span{display:block}.hi-que .nivel-pill{display:inline-block}.lt-lista .nivel-pill:not(.ok,.grave,.atencao){color:#4b5563}.lt-fora{color:#8a5a00}.lt-colunas p{margin:.2rem 0;font-size:.88rem;line-height:1.9}.lt-colunas code{padding:.12rem .45rem;border-radius:5px;background:#eef1f5}.lt-abrir{margin:1.6rem 0 0}
@media(min-width:1101px){.hi-lista .pv-item{grid-template-columns:10.5rem minmax(9rem,1fr) minmax(10rem,1.4fr) minmax(9rem,1.2fr);align-items:start}.lt-lista .pv-item{grid-template-columns:auto minmax(9rem,1.2fr) minmax(10rem,1.5fr) minmax(9rem,1.2fr);align-items:start}}
@media(max-width:1100px){.hi-lista .pv-item{grid-template-columns:minmax(0,1fr) minmax(0,1fr)}.hi-lista .pv-item>div{grid-column:auto}.lt-lista .pv-item{grid-template-columns:auto minmax(0,1fr)}.lt-lista .pv-item>.pv-nivel{grid-row:1/4;align-self:start}.lt-lista .pv-item>div{grid-column:2}}
@media(max-width:1000px){.pv-duas{grid-template-columns:minmax(0,1fr)}}
@media(max-width:1100px){.pv-item{grid-template-columns:auto minmax(0,1fr) auto}.pv-item .pv-so{grid-row:1/4;align-self:start}.pv-item .pv-quem{grid-column:2}.pv-item .pv-onde{grid-column:2}.pv-item .pv-para{grid-column:2}.pv-item .pv-fazer{grid-column:3;grid-row:1/4}}
@media(max-width:900px){.pv-funil{grid-template-columns:repeat(2,minmax(0,1fr))}}
@media(max-width:600px){.pv-funil{gap:.6rem}.pv-etapa-link{padding:.75rem .8rem;gap:.05rem .6rem}.pv-ic{width:2.1rem;height:2.1rem;border-radius:10px}.pv-ic .ic{width:1.15rem;height:1.15rem}.pv-num{font-size:1.4rem}.pv-rot{font-size:.82rem}.pv-dica{display:none}
.pv-item{padding:.9rem 1.25rem;grid-template-columns:auto minmax(0,1fr)}.pv-item .pv-fazer{grid-column:1/-1;grid-row:auto;text-align:left;margin-top:.4rem}.pv-item .pv-fazer a.btn{display:block;text-align:center;padding-block:.55rem}
.pv-lista.pv-achados .pv-item{grid-template-columns:auto minmax(0,1fr) auto}.pv-lista.pv-achados .pv-fazer{grid-column:3;grid-row:1/3;margin:0;align-self:center}
.hi-lista .pv-item{grid-template-columns:minmax(0,1fr)}.hi-lista .hi-quando{display:flex;flex-wrap:wrap;justify-content:space-between;gap:0 .8rem;font-size:.86rem;color:var(--muted)}
.entrega .pv-falta li{grid-template-columns:auto minmax(0,1fr)}.entrega .pv-falta .pv-acertar{grid-column:2;justify-content:flex-start}
.pv-marcar label{grid-template-columns:auto minmax(0,1fr)}.pv-marcar label .pv-para{grid-column:2}
.pv-fim li{grid-template-columns:minmax(0,1fr) auto}.pv-fim .pv-para,.pv-fim small{grid-column:1/-1}
.pv-trilha{padding:.9rem .2rem .7rem}.pv-trilha small{display:none}.pv-trilha b{font-size:.68rem;letter-spacing:-.01em}.pv-trilha li{padding:0}.pv-lado dl.dados{grid-template-columns:7.5rem minmax(0,1fr);gap:.35rem .8rem}.pv-lado dl.dados dt{margin:0;font-size:.88rem}.pv-cab .pv-so{display:none}}

/* Formulários, conferência e entrega. */
@media screen{
.pv-cab h1{font-size:clamp(1.45rem,2.2vw,1.85rem);font-weight:700;letter-spacing:-.035em;line-height:1.3}
.pv-cab p{margin-top:.35rem}
.pv-area .card,.pv-area .campo,.pv-area .pv-gravar{min-width:0}
.pv-area .campo :is(input:not([type=checkbox]):not([type=radio]),select,textarea){min-height:2.55rem;padding:.5rem .7rem;min-width:0;width:100%}
.pv-area textarea{resize:vertical}
.pv-area .campo small{line-height:1.45;overflow-wrap:anywhere}
.pv-ficha>.card>h2{display:flex;align-items:center;gap:.65rem;line-height:1.35;padding-bottom:.85rem;border-bottom:1px solid var(--borda);counter-increment:bloco}
.pv-ficha>.card>h2::before{content:counter(bloco);display:inline-grid;place-items:center;flex:none;min-width:1.7rem;min-height:1.7rem;border-radius:.55rem;background:#edf4ff;color:var(--azul);font-size:.9rem;font-weight:700}
.pv-area fieldset.escolhas .opcao{border-radius:10px;min-width:0}
.pv-area .escolhas .opcao:has(input:focus-visible){outline:2px solid var(--azul);outline-offset:2px}
.pv-area .escolhas .opcao:has(input[value=apagar]:checked){background:#fff4f4;border-color:#cc626a;color:#982e35}
.pv-area .so-apagar label{color:#982e35}
.pv-area .pv-marcar li:has(input:checked){box-shadow:inset 3px 0 var(--azul)}
.pv-area .pv-marcar input{flex:none;width:1rem;height:1rem}
.pv-area .pv-marcar li>a{padding:.5rem}
.pv-area .pv-gravar button{min-height:2.5rem;padding:.55rem 1.15rem}
.pv-area :is(#autorizar,.pv-varios) .pv-campos{align-items:end}
.pv-area .pv-agora:has(button.perigo){border-color:#e6c07a;box-shadow:0 0 0 2px #fff4dc}
.pv-area .pv-agora:has(button.perigo) .pv-vez{color:#8a5a00}
.pv-area .pv-historico form.busca{margin:0}
.pv-historico :is(input,select,button){min-height:2.5rem}
.pv-area .im-cartoes header{border-bottom:1px solid var(--borda);padding-bottom:.85rem}
.im-cartoes h2 a{text-decoration:none}
.im-cartoes h2 a:hover{text-decoration:underline}
.pv-area .im-cartoes footer{display:grid;grid-template-columns:minmax(0,1fr) auto;align-items:center}
.im-cartoes footer span{grid-column:1}
.im-cartoes footer .btn{grid-row:1/4;grid-column:2;font-size:.82rem}
.im-cartoes .card:has(a:hover),.im-cartoes .card:focus-within{border-color:var(--azul)}
form.lt-form{display:grid;grid-template-columns:repeat(auto-fit,minmax(min(100%,25rem),1fr))}
.lt-form .pv-gravar{grid-column:1/-1}
form.lt-form .pv-campos{grid-template-columns:repeat(auto-fit,minmax(min(12rem,100%),1fr))}
.lt-form .pv-mais{margin:0}
.lt-form #lt-lista{font:.88rem/1.6 ui-monospace,Consolas,monospace;min-height:12rem}
.lt-lista{max-height:32rem;overflow:auto}
.lt-lista:focus-visible{outline:2px solid var(--azul);outline-offset:-2px}
.lt-colunas{padding:.65rem .8rem;border-radius:.6rem;background:#f6f8fc}
.lt-colunas code{background:#e4ecf8}
}
@media(max-width:780px){
.pv-abas{display:grid;grid-template-columns:repeat(3,minmax(0,1fr));gap:.25rem}
.pv-abas a{padding:.4rem .2rem;line-height:1.25;font-size:.83rem}
.pv-abas a .ic{width:1rem;height:1rem}
.pv-area .maq-acoes{gap:.4rem}
.pv-area .maq-acoes .btn{flex:auto;font-size:.82rem}
}
@media(max-width:520px){
.pv-abas a{flex-direction:column;gap:.25rem;text-align:center;font-size:.78rem}
.pv-abas a .ic{margin:0}
.pv-area .pv-ic{grid-row:1;grid-column:1;width:2rem;height:2rem}
.pv-area .pv-rot{grid-column:1/-1;line-height:1.3;margin-top:.35rem}
.pv-area .pv-num{font-size:1.38rem}
.pv-area .pv-dica,.pv-area .pv-alerta{margin-top:.15rem;line-height:1.3}
.pv-area .pv-etapa-link{gap:.2rem .6rem}
.pv-historico form.busca>*:not(.sr){flex:1 1 10rem}
}
`
