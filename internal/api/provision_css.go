package api

// provisionCSS: o Provisionamento. As cores são as do painel; o modo escuro sai daqui sozinho (internal/ui/dark.go).
const provisionCSS = `
a.btn.pv-principal{background:var(--azul);color:#fff;border-color:var(--azul)}a.btn.pv-principal:hover{background:var(--azul-2)}
.maq-acoes a.btn .ic,.pv-abas .ic,.pv-comeco a.btn .ic{width:1.05rem;height:1.05rem;margin-right:.4rem;vertical-align:-.2rem;flex:none}
.maq-acoes a.btn{display:inline-flex;align-items:center}
.pv-abas a{display:inline-flex;align-items:center}
.pv-preparar{display:flex;flex-wrap:wrap;align-items:center;gap:.6rem .8rem;margin:0 0 1.25rem;padding:.8rem 1.1rem;background:#fff;border:1px solid var(--borda);border-radius:var(--raio);box-shadow:var(--sombra)}
.pv-preparar label{font-weight:650}.pv-preparar input{flex:1 1 15rem;min-width:0;min-height:2.35rem}.pv-preparar a.btn.sec{border-color:var(--borda);color:var(--texto);min-height:2.25rem;display:inline-flex;align-items:center}
.pv-funil{display:grid;grid-template-columns:repeat(4,minmax(0,1fr));gap:.9rem;margin:0 0 1.25rem}
.pv-etapa{position:relative;display:flex;flex-direction:column;background:#fff;border:1px solid var(--borda);border-radius:var(--raio);box-shadow:var(--sombra)}
.pv-etapa+.pv-etapa::before{content:"";position:absolute;left:-.72rem;top:2.2rem;width:.5rem;height:.5rem;border-top:2px solid #9fb0c9;border-right:2px solid #9fb0c9;transform:rotate(45deg)}
.pv-etapa-link{display:grid;grid-template-columns:auto minmax(0,1fr);gap:.05rem .8rem;align-items:center;flex:1;align-content:start;padding:1rem 1.1rem;color:var(--texto);text-decoration:none;border-radius:var(--raio)}
.pv-etapa-link:hover .pv-rot{text-decoration:underline}
.pv-ic{grid-row:1/3;display:grid;place-items:center;width:2.7rem;height:2.7rem;border-radius:12px;background:#e8effd;color:#2055c3}.pv-ic .ic{width:1.45rem;height:1.45rem}
.pv-num{font-size:1.75rem;font-weight:700;line-height:1.05;letter-spacing:-.03em;font-variant-numeric:tabular-nums}
.pv-rot{font-weight:600;font-size:.9rem}
.pv-dica,.pv-alerta{grid-column:1/-1;margin-top:.55rem;font-size:.8rem}.pv-dica{color:var(--muted)}.pv-alerta{color:#8a5a00;font-weight:600}
.pv-etapa.vazia .pv-num{color:var(--muted)}.pv-etapa.vazia .pv-ic{background:#eef1f5;color:#5b6b82}
.pv-etapa.ativa{border-color:var(--azul);box-shadow:0 0 0 2px var(--azul)}
.pv-etapa-acao{padding:.55rem 1.1rem;border-top:1px solid var(--borda);font-size:.84rem;font-weight:600;text-decoration:none}.pv-etapa-acao:hover{text-decoration:underline}
.pv-lista{list-style:none;margin:-1rem -1.25rem;padding:0}
.pv-item{display:grid;grid-template-columns:auto minmax(9rem,1.1fr) minmax(12rem,1.7fr) minmax(8rem,1.2fr) 11.6rem;gap:.3rem 1.1rem;align-items:center;padding:.9rem 1.25rem;border-top:1px solid var(--borda)}
.pv-item:first-child{border-top:0}.pv-item.pv-atencao{background:#fffaf0}
.pv-item>div{min-width:0;overflow-wrap:anywhere}.pv-item small{display:block}
.pv-quem a{font-weight:650;font-size:1rem}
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
form.pv-ficha{max-width:62rem}form.pv-ficha .card{margin:0;gap:1.1rem}form.pv-ficha .card>p{margin:0}form.pv-ficha .card>h2+p{margin-top:-.7rem}.pv-campos.dois{grid-template-columns:repeat(auto-fit,minmax(min(22rem,100%),1fr))}form.pv-ficha details .pv-campos+.campo{margin-top:1rem}form.pv-ficha .campo{max-width:none}form.pv-ficha .pv-nome{max-width:22rem}form.pv-ficha fieldset.escolhas{max-width:none;margin:0}
fieldset.pv-imagens,fieldset.pv-grupos{display:grid;grid-template-columns:repeat(auto-fill,minmax(min(17rem,100%),1fr));gap:.6rem}fieldset.escolhas.pv-imagens legend,fieldset.escolhas.pv-grupos legend{grid-column:1/-1}
fieldset.escolhas.pv-imagens .opcao{align-items:center;gap:.75rem;padding:.8rem .9rem;border-radius:10px}fieldset.escolhas.pv-imagens .opcao input{margin:0;order:3;margin-left:auto}fieldset.escolhas.pv-imagens .opcao .pv-so{display:grid;flex:none}fieldset.escolhas.pv-imagens .opcao:has(input:checked){box-shadow:0 0 0 1px var(--azul)}fieldset.escolhas .opcao small.pv-sugere{color:#16692f;font-weight:600}
.pv-gravar{display:flex;flex-wrap:wrap;align-items:center;gap:.6rem 1.1rem}.pv-gravar .muted{font-size:.88rem}
.entrega .pv-de{color:var(--muted);font-weight:500}.entrega .pv-falta li{grid-template-columns:auto minmax(0,1fr) auto;align-items:start;padding:.75rem 0;border-top:1px solid var(--borda)}.entrega .pv-falta{gap:0;margin:.4rem 0 0}.entrega .pv-falta b{display:inline}.pv-texto{display:block;margin-top:.1rem}.pv-checks .n-nada .pv-nivel{color:var(--muted)}.pv-falta a.btn{border-color:var(--borda);color:var(--texto);white-space:nowrap}
.pv-conformes{margin:1.1rem 0 .6rem;font-size:.86rem;font-weight:650;color:#16692f}.pv-bons{grid-template-columns:repeat(auto-fill,minmax(min(15rem,100%),1fr));gap:.7rem 1.2rem;margin:0;font-size:.9rem}.entrega form.pv-ficha{margin:0}.entrega form.pv-ficha p{margin:0}.entrega .pv-principal-col .card{overflow:visible}
@media print{.entrega .pv-duas{display:flex;flex-direction:column}.entrega .pv-lado{order:-1;display:grid;grid-template-columns:1fr 1fr;gap:0 1.5rem}.entrega .pv-lado .so-papel{grid-column:1/-1}.entrega .pv-lado .so-papel dl.dados{grid-template-columns:max-content minmax(0,1fr) max-content minmax(0,1fr)}.entrega .pv-cab{margin:0}.entrega .pv-cab .pv-so{display:none}.entrega .pv-cab h1{font-size:1.2rem}.entrega .pv-principal-col{display:flex;flex-direction:column}.entrega .pv-depois{order:5}.entrega .pv-checks{font-size:.8rem;gap:.15rem 1rem;line-height:1.35}.entrega .pv-checks li{gap:.4rem}.entrega .pv-falta li{padding:.25rem 0}.entrega .pv-texto{display:inline;margin:0 0 0 .3rem}.entrega .pv-bons{grid-template-columns:1fr 1fr}.entrega .pv-bons b{display:inline}.entrega .pv-nivel .ic{width:.95rem;height:.95rem}.entrega .pv-conformes{margin:.4rem 0 .2rem;font-size:.8rem}.entrega .pv-agora{box-shadow:none}.entrega .pv-titulo{margin:0}.entrega .pv-titulo h2{font-size:.95rem}.entrega .pv-conformes,.entrega .pv-nivel{color:#000!important}}
@media(max-width:1000px){.pv-duas{grid-template-columns:minmax(0,1fr)}}
@media(max-width:1100px){.pv-item{grid-template-columns:auto minmax(0,1fr) auto}.pv-item .pv-so{grid-row:1/4;align-self:start}.pv-item .pv-quem{grid-column:2}.pv-item .pv-onde{grid-column:2}.pv-item .pv-para{grid-column:2}.pv-item .pv-fazer{grid-column:3;grid-row:1/4}}
@media(max-width:900px){.pv-funil{grid-template-columns:repeat(2,minmax(0,1fr))}.pv-etapa+.pv-etapa::before{display:none}}
@media(max-width:600px){.pv-preparar label{flex:1 1 100%}.pv-preparar input{flex:1 1 100%}.pv-funil{gap:.6rem}.pv-etapa-link{padding:.75rem .8rem;gap:.05rem .6rem}.pv-ic{width:2.1rem;height:2.1rem;border-radius:10px}.pv-ic .ic{width:1.15rem;height:1.15rem}.pv-num{font-size:1.4rem}.pv-rot{font-size:.82rem}.pv-dica{display:none}.pv-etapa-acao{padding:.5rem .8rem}
.pv-item{padding:.9rem 1.25rem;grid-template-columns:auto minmax(0,1fr)}.pv-item .pv-fazer{grid-column:1/-1;grid-row:auto;text-align:left;margin-top:.4rem}.pv-item .pv-fazer a.btn{display:block;text-align:center;padding-block:.55rem}
.pv-lista.pv-achados .pv-item{grid-template-columns:auto minmax(0,1fr) auto}.pv-lista.pv-achados .pv-fazer{grid-column:3;grid-row:1/3;margin:0;align-self:center}
.entrega .pv-falta li{grid-template-columns:auto minmax(0,1fr)}.entrega .pv-falta a.btn{grid-column:2;justify-self:start}
.pv-marcar label{grid-template-columns:auto minmax(0,1fr)}.pv-marcar label .pv-para{grid-column:2}
.pv-fim li{grid-template-columns:minmax(0,1fr) auto}.pv-fim .pv-para,.pv-fim small{grid-column:1/-1}
.pv-abas{flex-wrap:nowrap;overflow-x:auto;scrollbar-width:none}.pv-abas a{white-space:nowrap;flex:none}.pv-trilha{padding:.9rem .2rem .7rem}.pv-trilha small{display:none}.pv-trilha b{font-size:.68rem;letter-spacing:-.01em}.pv-trilha li{padding:0}.pv-lado dl.dados{grid-template-columns:7.5rem minmax(0,1fr);gap:.35rem .8rem}.pv-lado dl.dados dt{margin:0;font-size:.88rem}.pv-cab .pv-so{display:none}}
`
