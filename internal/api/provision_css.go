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
.pv-mini{display:flex;gap:3px;max-width:13rem}.pv-mini i{flex:1;height:5px;border-radius:3px;background:#dfe5ee}.pv-mini i.feito{background:#1f8a4c}.pv-mini i.agora{background:#2f6ae0}.pv-mini i.parou{background:#d98200}
.pv-para span{display:block}.pv-fazer{text-align:right}.pv-fazer a.btn{white-space:nowrap}
.pv-fazer a.btn.sec{border-color:var(--borda);color:var(--texto)}
.pv-fim{list-style:none;margin:-.4rem 0;padding:0}.pv-fim li{display:grid;grid-template-columns:minmax(8rem,1fr) 6.5rem minmax(0,2.4fr) auto;gap:.2rem 1rem;align-items:center;padding:.55rem 0;border-top:1px solid var(--borda)}.pv-fim li:first-child{border-top:0}
.pv-fim a{font-weight:600}.pv-fim .nivel-pill{justify-self:start}
.pv-guia{list-style:none;counter-reset:g;margin:0;padding:0;display:grid;grid-template-columns:repeat(auto-fit,minmax(min(15rem,100%),1fr));gap:1.2rem}
.pv-guia li{counter-increment:g;color:var(--muted)}.pv-guia li::before{content:counter(g);display:grid;place-items:center;width:2rem;height:2rem;margin-bottom:.6rem;border-radius:50%;background:#e8effd;color:#2055c3;font-weight:700}
.pv-guia b{color:var(--texto)}.pv-guia .btn{display:inline-block;margin-top:.6rem}
@media(max-width:1100px){.pv-item{grid-template-columns:auto minmax(0,1fr) auto}.pv-item .pv-so{grid-row:1/4;align-self:start}.pv-item .pv-quem{grid-column:2}.pv-item .pv-onde{grid-column:2}.pv-item .pv-para{grid-column:2}.pv-item .pv-fazer{grid-column:3;grid-row:1/4}}
@media(max-width:900px){.pv-funil{grid-template-columns:repeat(2,minmax(0,1fr))}.pv-etapa+.pv-etapa::before{display:none}}
@media(max-width:600px){.pv-preparar label{flex:1 1 100%}.pv-preparar input{flex:1 1 100%}.pv-funil{gap:.6rem}.pv-etapa-link{padding:.75rem .8rem;gap:.05rem .6rem}.pv-ic{width:2.1rem;height:2.1rem;border-radius:10px}.pv-ic .ic{width:1.15rem;height:1.15rem}.pv-num{font-size:1.4rem}.pv-rot{font-size:.82rem}.pv-dica{display:none}.pv-etapa-acao{padding:.5rem .8rem}
.pv-item{padding:.9rem 1rem;grid-template-columns:auto minmax(0,1fr)}.pv-item .pv-fazer{grid-column:1/-1;grid-row:auto;text-align:left;margin-top:.4rem}.pv-item .pv-fazer a.btn{display:block;text-align:center;padding-block:.55rem}.pv-lista{margin:-1rem}
.pv-fim li{grid-template-columns:minmax(0,1fr) auto}.pv-fim .pv-para,.pv-fim small{grid-column:1/-1}
.pv-abas{flex-wrap:nowrap;overflow-x:auto;scrollbar-width:none}.pv-abas a{white-space:nowrap;flex:none}}
`
