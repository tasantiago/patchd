package api

import "github.com/tasantiago/patchd/internal/ui"

// Aparência do painel (Aula 11.3, refeita na 19.1): o padrão das aplicações do tribunal. Barra
// lateral azul-marinho com o logotipo, o usuário e os grupos do menu; barra superior branca;
// conteúdo em cinza-claro com os cartões brancos. Tudo inline: a CSP do painel não carrega
// nada de fora (sem CDN, sem fonte externa, sem JavaScript). Os ícones são SVG de linha
// desenhados no próprio HTML (layout.go).

// WithBrand define o nome no topo do painel e na tela de login (PATCHD_PANEL_TITLE).
func WithBrand(name string) Option {
	return func(a *api) {
		if n := len([]rune(name)); n > 0 && n <= 40 { // letras, não bytes: "Justiça" tem 7 (Aula 18.2)
			a.brand = name
		}
	}
}

// shieldSVG é o escudo da marca, desenhado em linha (Aula 19.1b: em internal/ui, o mesmo da Central).
const shieldSVG = ui.ShieldSVG

// themeCSS: as cores das aplicações do tribunal (marinho da barra lateral, lilás dos títulos
// dos grupos, rosa dos contadores) e as do painel de conformidade nos indicadores.
const themeCSS = `
.mescla-escolha select{flex:1 1 20rem;min-width:0;max-width:100%}
.descoberta-acoes{display:flex;flex-wrap:wrap;align-items:center;gap:.75rem;margin:.8rem 0 1.2rem}
.descoberta-estado{display:inline-block;padding:.15rem .5rem;border:1px solid transparent;border-radius:999px;font-size:.8rem}
.descoberta-credencial{max-width:52rem;margin-top:1.25rem}
.descoberta-campos{display:grid;grid-template-columns:repeat(2,minmax(0,1fr));gap:1.25rem}
.descoberta-campo{display:flex;flex-direction:column;gap:.4rem}
.descoberta-campo label{font-weight:600}.descoberta-campo input{width:100%;min-width:0}
.descoberta-opcao{display:flex;align-items:flex-start;gap:.65rem;padding:1rem;margin:1.25rem 0;border:1px solid var(--borda);border-radius:6px}
.descoberta-opcao input{margin-top:.3rem}.descoberta-opcao small{display:block;margin-top:.3rem}
.descoberta-credencial input:disabled,.descoberta-credencial button:disabled{opacity:.55;cursor:not-allowed}
.descoberta-ajuda{margin-top:1rem}.descoberta-ajuda summary{cursor:pointer;font-weight:600}
.descoberta-status progress{display:block;width:100%;height:1rem;margin:.6rem 0;accent-color:var(--azul)}
.descoberta-atividade{list-style:none;padding:0;margin:.75rem 0;max-height:22rem;overflow-y:auto}
.descoberta-atividade li{display:grid;grid-template-columns:10rem minmax(0,1fr);gap:.75rem;padding:.6rem 0;border-bottom:1px solid var(--borda)}
.descoberta-atividade time{color:var(--muted);font-size:.8rem}
@media(max-width:700px){.descoberta-campos{grid-template-columns:1fr}.descoberta-atividade li{grid-template-columns:1fr;gap:.2rem}}
/* Ajustes de largura (telas largas e celular): por último, para vencer as regras acima. */
fieldset{min-width:0}select{max-width:100%}form.grade>span:last-child>.muted{flex:1 1 16rem;min-width:0}
@media (max-width:600px){dl.dados{grid-template-columns:minmax(0,1fr);gap:.1rem}dl.dados dt{margin-top:.5rem}form.grade{grid-template-columns:minmax(0,1fr);gap:.3rem}form.grade>span:empty{display:none}form.grade>span:last-child{grid-column:1/-1;margin-top:.4rem}}
` + ui.LayoutCSS + `
main{padding:1.5rem 1.75rem 3rem;overflow-wrap:break-word} /* nome longo sem espaço quebra, em vez de a página rolar de lado */
form.grade>span:last-child{display:flex;flex-wrap:wrap;align-items:center;gap:.4rem .75rem}form.grade input:not([type=checkbox]):not([type=radio]),form.grade select{width:100%}
/* Páginas com tabelas usam toda a área disponível, inclusive ao recolher o menu. */
main:has(.tabela){width:100%;max-width:none;min-width:0}
@media (max-width:600px){main{padding:1rem .9rem 2rem}.barra-topo{padding:0 .8rem}}
h1{font-size:1.3rem;font-weight:600;margin:.25rem 0 1.1rem}h2{font-size:1rem;font-weight:600;margin:0 0 .75rem}
ul.usuarios{margin:0;padding:0;list-style:none}
.logo-linha{display:flex;flex-wrap:wrap;gap:1.25rem;align-items:flex-start}.logo-acoes{flex:1 1 20rem}.logo-acoes p{margin:0 0 .4rem}
.logo-previa{display:grid;place-items:center;flex:none;width:6.5rem;height:6.5rem;border-radius:var(--raio);background:var(--marinho);color:#fff}
.logo-previa img{max-width:5rem;max-height:5rem;object-fit:contain}.logo-previa svg{width:2.6rem;height:2.6rem}
@media screen{.so-papel{display:none}}
.card,section{background:#fff;border:1px solid var(--borda);border-radius:var(--raio);box-shadow:var(--sombra);padding:1rem 1.25rem;margin:0 0 1.25rem}
.card-cab{display:flex;flex-wrap:wrap;align-items:center;justify-content:space-between;gap:.5rem 1rem;margin:-1rem -1.25rem 1rem;padding:.8rem 1.25rem;border-bottom:1px solid var(--borda)}
.card-cab h2{margin:0}.card-cab .muted{font-size:.8rem}
.kpis{display:grid;grid-template-columns:repeat(auto-fit,minmax(min(14.5rem,100%),1fr));gap:1rem;margin:0 0 1.5rem;padding:0;list-style:none}
.kpi{display:block;height:100%;background:#fff;border:1px solid var(--borda);border-radius:var(--raio);box-shadow:var(--sombra);padding:1.1rem 1.25rem 1rem;color:var(--texto);text-decoration:none}
a.kpi:hover{border-color:#c4cad3}.kpi.ativo{border-color:var(--azul);box-shadow:0 0 0 3px rgba(6,111,209,.12)}
.kpi-rot{display:block;font-size:.74rem;font-weight:500;letter-spacing:.035em;text-transform:uppercase;color:var(--muted)}
.kpi-val{display:block;font-size:1.65rem;font-weight:600;line-height:1.25;margin-top:.2rem}
.kpi-sub{display:block;font-size:.8rem;color:var(--muted)}
.v-vermelho{color:var(--vermelho)}.v-laranja{color:var(--laranja)}.v-verde{color:var(--verde-ok)}.v-cinza{color:var(--muted)}.v-zero{color:#8a919e}
/* Lista vazia: diz o que não há e o que fazer em seguida. */
.vazio{margin:.25rem 0;padding:1.5rem 1rem;border:1px dashed #d5dae1;border-radius:var(--raio);background:#fafbfc;color:var(--muted);text-align:center}
.vazio strong{display:block;margin-bottom:.2rem;color:var(--texto);font-weight:600;font-size:.95rem}
table{border-collapse:collapse;width:100%;font-size:.9rem}
th,td{text-align:left;padding:.55rem .6rem;border-bottom:1px solid var(--borda);vertical-align:top}
th{font-weight:500;color:var(--muted);font-size:.74rem;text-transform:uppercase;letter-spacing:.035em;background:#f9fafb;vertical-align:bottom}
tbody tr:hover td{background:#fbfcfd}td.num{text-align:right;font-variant-numeric:tabular-nums}
/* Linha com botão: o botão é mais alto que o texto, e com tudo no topo o texto das outras
colunas ficava acima da linha do botão. */
tbody tr:has(>td>button,>td>form>button,>td>a.btn,>td>form>select)>td{vertical-align:middle}
.tabela{overflow-x:auto;margin:0 -1.25rem}.card-cab+.tabela,.card-cab+form>.tabela:first-child{margin-top:-1rem}
.card>.tabela:last-child,section>.tabela:last-child{margin-bottom:-1rem}.tabela tbody tr:last-child td{border-bottom:0}.tabela th:first-child,.tabela td:first-child{padding-left:1.25rem}.tabela th:last-child,.tabela td:last-child{padding-right:1.25rem}
.estado,.job{display:inline-block;padding:.12rem .55rem;border-radius:999px;font-size:.76rem;font-weight:600;white-space:nowrap;border:1px solid transparent}
.faltando{color:#a12424;background:#fbe9e9;border-color:#f3c4c4}.reboot_pendente{color:#8a5a00;background:#fff4dc;border-color:#f6d68f}
.sem_dado_recente{color:#4b5563;background:#f1f3f5;border-color:#d7dbe0}.desconhecido{color:#3b4a6b;background:#edf2fb;border-color:#cdd8ee}
.em_dia{color:#16692f;background:#e7f6ec;border-color:#b4e1c1}
.job.concluido,.job.concluida{color:#16692f;background:#e7f6ec}.job.falhou,.job.rejeitado{color:#a12424;background:#fbe9e9}
.job.pendente,.job.entregue,.job.em_andamento{color:#0b4f96;background:#e6f0fb}.job.pausada,.job.adiado{color:#8a5a00;background:#fff4dc}.job.dispensado{color:#4b5563;background:#f1f3f5}
.job.cancelado,.job.cancelada,.job.expirado{color:#4b5563;background:#f1f3f5}
td.nowrap{white-space:nowrap}.barra{display:inline-block;vertical-align:middle;width:4.5rem;height:.45rem;background:#eef0f3;border-radius:999px;overflow:hidden}.barra>span{display:block;height:100%;background:var(--verde-ok)}
.atencao-lista{list-style:none;margin:0;padding:0}.atencao-lista li{padding:.45rem .7rem;border-left:3px solid var(--laranja);background:#fffaf0;margin:0 0 .4rem;border-radius:4px}
.atencao-lista li.erro{border-left-color:var(--vermelho);background:#fdf2f2}.atencao-lista a{color:var(--texto);text-decoration:none}.atencao-lista a:hover{text-decoration:underline}
/* Terminal do administrador: a transcrição (comando, quem e quando, a saída) e a linha de comando. */
.terminal{background:#0f172a;color:#e2e8f0;border-radius:6px;padding:.75rem 1rem;max-height:36rem;overflow-y:auto;font-family:ui-monospace,SFMono-Regular,Menlo,Consolas,monospace;font-size:.82rem}
.term-item{padding:.45rem 0;border-bottom:1px solid #1e293b}.term-item:last-child{border-bottom:0}
.term-prompt{color:#38bdf8;font-weight:600}.term-cmd{color:#f8fafc;white-space:pre-wrap;overflow-wrap:anywhere}
.term-meta{color:#94a3b8;font-size:.76rem;margin:.15rem 0 .3rem;font-family:inherit}.term-meta a{color:#7dd3fc}
pre.term-saida{margin:0;padding:.4rem .6rem;background:#020617;color:#cbd5e1;border-radius:4px;white-space:pre-wrap;overflow-wrap:anywhere;max-height:22rem;overflow-y:auto;font-size:.8rem}pre.term-saida.vazia{color:#64748b}
details.term-det summary{cursor:pointer;color:#7dd3fc;font-size:.78rem}details.term-det pre{margin-top:.3rem}
form.term-form{display:flex;gap:.5rem;margin:.9rem 0 .5rem;flex-wrap:wrap}form.term-form input[type=text]{flex:1 1 22rem;min-width:12rem;font-family:ui-monospace,SFMono-Regular,Menlo,Consolas,monospace}form.term-form select{width:auto}
pre.comando.copiar{white-space:pre-wrap;overflow-wrap:anywhere;user-select:all;-webkit-user-select:all;cursor:copy;font-family:inherit;font-size:.88rem;line-height:1.5}pre.comando{margin:0;padding:.75rem 1rem;background:#0f172a;color:#e2e8f0;border-radius:6px;overflow-x:auto;font-size:.82rem;white-space:pre}
dd.nivel-atencao,td.nivel-atencao,span.nivel-atencao{color:#8a5a00}dd.nivel-erro,td.nivel-erro,span.nivel-erro{color:var(--vermelho)}dd.nivel-ok{color:var(--verde-ok)}.senha-bios{font-size:1.5rem;letter-spacing:.12em;padding:.2rem .6rem}
.duas-col{display:grid;grid-template-columns:repeat(auto-fit,minmax(min(28rem,100%),1fr));gap:0 1.25rem}tr.total td{font-weight:600}
.motivos{margin:.15rem 0 0;padding-left:1.1rem;color:var(--muted);font-size:.84rem}
/* Cabeçalho da máquina: quem é, como está e por quê, antes das abas. */
.maq-cab{display:flex;flex-wrap:wrap;align-items:flex-start;justify-content:space-between;gap:.6rem 1.5rem;margin:.25rem 0 1rem}
.maq-cab h1{margin:0 0 .35rem;overflow-wrap:anywhere}.maq-id{min-width:0}
.maq-fatos{display:flex;flex-wrap:wrap;gap:.2rem 0;margin:0;padding:0;list-style:none;font-size:.9rem}
.maq-fatos li{padding-right:.85rem;margin-right:.85rem;border-right:1px solid var(--borda);min-width:0;overflow-wrap:anywhere}.maq-fatos li:last-child{border:0;margin:0;padding:0}
.maq-acoes{display:flex;flex-wrap:wrap;gap:.5rem}
.motivos.maq-motivos{margin:0 0 1.1rem;padding:.65rem .9rem .65rem 2rem;border:1px solid var(--borda);border-left:3px solid var(--laranja);border-radius:var(--raio);background:#fff;color:var(--texto);font-size:.9rem}
.motivos.maq-motivos.faltando{border-left-color:var(--vermelho)}.motivos.maq-motivos.em_dia{border-left-color:var(--verde-ok)}
@media (max-width:600px){.kpis{grid-template-columns:repeat(2,minmax(0,1fr));gap:.6rem;margin-bottom:1rem}.kpi{padding:.75rem .85rem .7rem}.kpi-val{font-size:1.35rem}.kpi-rot{font-size:.68rem;letter-spacing:.02em}.kpi-sub{font-size:.74rem}
.maq-fatos{flex-direction:column;gap:.15rem}.maq-fatos li{border:0;margin:0;padding:0}}
.aviso{padding:.7rem .9rem;border-radius:var(--raio);margin:0 0 1rem;border:1px solid transparent}.aviso>.acoes{margin-top:.6rem}
.ok{background:#e7f6ec;border-color:#b4e1c1;color:#14532d}.erro{background:#fbe9e9;border-color:#f3c4c4;color:#8a1c1c}.atencao{background:#fff4dc;border-color:#f6d68f;color:#7a4a00}
dl.dados{display:grid;grid-template-columns:max-content minmax(0,1fr);gap:.45rem 1.4rem;margin:0}dl.dados+.aviso,dl.dados+form.formulario{margin-top:1.1rem}dl.dados dt{color:var(--muted)}dl.dados dd{margin:0;min-width:0;overflow-wrap:anywhere}
.expl{color:var(--vermelho);font-weight:600}.muted{color:var(--muted)}
.nota{font-size:.78rem;max-width:34rem;margin-top:.15rem}
.abas{display:flex;flex-wrap:wrap;gap:.25rem;border-bottom:1px solid var(--borda);margin:0 0 1.2rem}
.abas a{padding:.55rem .95rem;color:var(--muted);text-decoration:none;border-bottom:2px solid transparent;margin-bottom:-1px;font-weight:500}
.abas a:hover{color:var(--texto)}.abas a.ativa{color:var(--destaque);border-bottom-color:var(--destaque)}
.abas .cont{display:inline-block;min-width:1.3rem;padding:0 .35rem;border-radius:999px;background:#eef1f4;color:var(--muted);font-size:.72rem;text-align:center}
.grade2{display:grid;grid-template-columns:repeat(auto-fit,minmax(min(22rem,100%),1fr));gap:0 1.2rem}
.grade2>*{min-width:0}
.roscas{list-style:none;padding:0;margin:0;display:flex;flex-wrap:wrap;gap:1rem 2.2rem}.roscas li{display:flex;align-items:center;gap:.8rem;min-width:0}.roscas li>span{min-width:0;overflow-wrap:anywhere}
.rosca .fundo{stroke:var(--borda)}.rosca .ok{stroke:var(--verde-ok)}.rosca .alto{stroke:var(--laranja)}.rosca .cheio{stroke:var(--vermelho)}
.rosca text{font-size:18px;font-weight:600;fill:var(--texto)}.fontes{font-size:.8rem;margin:.9rem 0 0}
th a{color:inherit;text-decoration:none;white-space:nowrap}th a:hover{color:var(--azul)}h1 .muted{font-weight:400}
form.busca{display:flex;flex-wrap:wrap;gap:.5rem;align-items:center;margin-bottom:1rem}form.busca input[type=search]{flex:1 1 16rem}
.paginas{display:flex;flex-wrap:wrap;gap:.35rem .7rem;align-items:center;margin-top:1rem;font-size:.88rem}.paginas .muted{margin-right:auto}
.paginas a,.paginas span.atual{padding:.15rem .5rem;border-radius:6px}.paginas span.atual{background:var(--azul);color:#fff}
:root{--st-ok:#0ca30c;--st-falta:#ec835a;--st-reinicio:#fab219;--st-sem:#a3a9b4;--st-desc:#d4d8df;--st-erro:#d03b3b;--st-aberto:#2a78d6}.seg{display:flex;gap:2px;align-items:stretch}.seg-alta{height:30px}.seg-fina{height:12px}.seg-p{position:relative;display:flex;align-items:center;min-width:3px;flex:0 1 auto;border-radius:4px;text-decoration:none;outline-offset:2px}.seg-fina .seg-p{border-radius:3px}.st-ok{background:var(--st-ok)}.st-falta{background:var(--st-falta)}.st-reinicio{background:var(--st-reinicio)}.st-sem{background:var(--st-sem)}.st-desc{background:var(--st-desc)}.st-erro{background:var(--st-erro)}.st-aberto{background:var(--st-aberto)}.seg-rot{padding:0 .5rem;font-size:.78rem;font-weight:600;color:#fff;white-space:nowrap;font-variant-numeric:tabular-nums}.st-falta .seg-rot,.st-reinicio .seg-rot,.st-sem .seg-rot,.st-desc .seg-rot{color:#1f2328}.seg-dica{position:absolute;bottom:calc(100% + 8px);white-space:nowrap;background:#fff;color:var(--texto);border:1px solid var(--borda);border-radius:6px;padding:.3rem .55rem;font-size:.8rem;font-weight:500;box-shadow:0 4px 12px rgba(17,24,39,.12);display:none;z-index:30;pointer-events:none}.dica-meio{left:50%;transform:translateX(-50%)}.dica-inicio{left:0}.dica-fim{right:0}.seg-p:hover .seg-dica,.seg-p:focus-visible .seg-dica{display:block}.seg-p:hover,.seg-p:focus-visible{filter:brightness(1.1)}.seg-linhas{list-style:none;margin:.3rem 0 0;padding:0;display:grid;gap:.9rem}.seg-linhas li{display:grid;grid-template-columns:minmax(7rem,12rem) 1fr 6.5rem;align-items:center;gap:.9rem}.seg-nome{display:flex;flex-direction:column;font-weight:500;color:var(--texto)}.seg-nome small{color:var(--muted);font-weight:400;font-size:.8rem}.seg-linhas.empilhada li{grid-template-columns:1fr auto;gap:.35rem .9rem}.seg-linhas.empilhada li .seg{grid-column:1/-1;grid-row:2}.seg-linhas.empilhada .seg-nome{flex-direction:row;flex-wrap:wrap;align-items:baseline;gap:0 .5rem}.seg-fim{text-align:right;font-variant-numeric:tabular-nums;color:var(--muted);font-size:.88rem}.seg-trilho{width:100%}.seg-legenda{list-style:none;padding:0;margin:.9rem 0 0;display:flex;flex-wrap:wrap;gap:.3rem 1.1rem;font-size:.82rem;color:var(--muted)}.seg-legenda i{display:inline-block;width:10px;height:10px;border-radius:3px;margin-right:.35rem;vertical-align:-1px}.conf-corpo{display:grid;grid-template-columns:auto 1fr;gap:1.75rem;align-items:center;padding:.2rem 0 .3rem}.conf-num{display:flex;flex-direction:column;gap:.3rem;text-decoration:none;color:inherit}.hero{font-size:3.25rem;font-weight:600;line-height:1;color:var(--texto)}@media (max-width:700px){.conf-corpo{grid-template-columns:1fr}.seg-linhas li{grid-template-columns:1fr auto}.seg-linhas li .seg,.seg-linhas li .seg-trilho{grid-column:1/-1;grid-row:2}}
:root{--s1:#2a78d6;--s2:#eb6834;--s3:#1baf7a;--grade:#eef0f4}.graficos{display:grid;gap:.9rem;margin-top:.9rem}.grafico-cartao{margin:0;padding:.8rem 1rem .4rem;border:1px solid var(--borda);border-radius:var(--raio);background:#fff}.grafico-cartao figcaption{display:flex;flex-wrap:wrap;align-items:baseline;gap:.2rem .7rem;margin-bottom:.35rem}.g-titulo{font-weight:600;color:var(--texto)}.g-agora{font-size:1.2rem;font-weight:600;color:var(--texto)}.g-sub{flex-basis:100%;color:var(--muted);font-size:.82rem}.g-legenda{margin-left:auto;display:flex;gap:.9rem;font-size:.82rem;color:var(--muted)}.g-chave::before{content:"";display:inline-block;width:14px;height:2px;border-radius:1px;margin-right:.35rem;vertical-align:middle}.g-chave.s1::before{background:var(--s1)}.g-chave.s2::before{background:var(--s2)}.g-chave.s3::before{background:var(--s3)}.grafico{display:block;width:100%;height:auto;overflow:visible}.g-grade{stroke:var(--grade);stroke-width:1}.g-eixo{font-size:10px;fill:var(--muted);font-variant-numeric:tabular-nums}.g-limite{stroke:var(--vermelho);stroke-width:1;stroke-dasharray:4 3;opacity:.8}.g-limite-rot{font-size:10px;fill:var(--muted)}.g-alerta{fill:var(--vermelho);opacity:.08}.g-linha{fill:none;stroke-width:2;stroke-linejoin:round;stroke-linecap:round}.g-area{stroke:none;opacity:.1}.g-linha.s1,.g-chave-linha.s1{stroke:var(--s1)}.g-linha.s2,.g-chave-linha.s2{stroke:var(--s2)}.g-linha.s3,.g-chave-linha.s3{stroke:var(--s3)}.g-area.s1,.g-ponta.s1{fill:var(--s1)}.g-area.s2,.g-ponta.s2{fill:var(--s2)}.g-area.s3,.g-ponta.s3{fill:var(--s3)}.g-ponta{stroke:#fff;stroke-width:2}.g-valor{font-size:11px;font-weight:600;fill:var(--texto)}.g-alvo{fill:transparent}.g-dica{visibility:hidden;pointer-events:none}.g-zona:hover .g-dica{visibility:visible}.g-guia{stroke:var(--muted);stroke-width:1;opacity:.55}.g-caixa{fill:#fff;stroke:var(--borda);stroke-width:1}.g-quando{font-size:10px;fill:var(--muted)}.g-dica-valor{font-size:11px;font-weight:700;fill:var(--texto)}.g-dica-nome{font-size:11px;fill:var(--muted)}.g-chave-linha{stroke-width:2;stroke-linecap:round}.g-chave-linha.pico{stroke:var(--muted)}.legenda-geral{margin:.6rem 0 0;font-size:.85rem}.tabela-grafico{margin-top:.6rem}.tabela-grafico summary{cursor:pointer;color:var(--azul)}@media (forced-colors:active){.g-linha{stroke:CanvasText}.g-dica .g-caixa{fill:Canvas;stroke:CanvasText}}
.uso{display:inline-block;vertical-align:middle;width:8rem;height:.5rem;border-radius:4px;background:var(--borda);overflow:hidden}
.uso>span{display:block;height:100%;background:var(--verde-ok)}.uso.alto>span{background:var(--laranja)}.uso.cheio>span{background:var(--vermelho)}
.card h3{font-size:.9rem;margin:1.1rem 0 .5rem;color:var(--muted);font-weight:600}
button{font:inherit;font-size:.88rem;padding:.4rem .95rem;border-radius:6px;border:1px solid var(--azul);background:var(--azul);color:#fff;cursor:pointer;white-space:nowrap}
button:hover{background:var(--azul-2);border-color:var(--azul-2)}
button.sec{background:#fff;color:var(--azul)}button.sec:hover{background:#eef5fd}
button.perigo{background:#fff;color:var(--vermelho);border-color:#ecb3b3}button.perigo:hover{background:#fbe9e9}
a.btn{display:inline-block;padding:.32rem .75rem;border:1px solid var(--azul);border-radius:6px;color:var(--azul);text-decoration:none;font-size:.84rem;background:#fff}
a.btn:hover{background:#eef5fd}.grupo-btn{display:inline-flex}.grupo-btn a.btn{border-radius:0}.grupo-btn a.btn:first-child{border-radius:6px 0 0 6px}.grupo-btn a.btn:last-child{border-radius:0 6px 6px 0;margin-left:-1px}.grupo-btn a.btn:only-child{border-radius:6px;margin-left:0}
input,select{font:inherit;font-size:.9rem;padding:.38rem .6rem;border:1px solid #d5dae1;border-radius:6px;background:#fff;color:var(--texto)}
input:focus,select:focus{outline:2px solid rgba(6,111,209,.25);border-color:var(--azul)}
input[type=checkbox],input[type=radio]{padding:0}
form.acao{margin-top:.6rem;display:flex;flex-wrap:wrap;gap:.5rem;align-items:center}form.acao input{flex:1 1 20rem}
td form{margin:0}form.inline{display:inline;margin-left:.6rem}details.excluir{margin-top:.4rem}details.excluir summary{cursor:pointer;color:var(--vermelho);font-size:.84rem}details.excluir form{margin-top:.4rem}pre.andamento{margin-top:.6rem;max-height:18rem;overflow-y:auto}.dias label{margin-right:.7rem}
details.host summary{cursor:pointer;color:var(--azul);font-size:.84rem}details.retorno{margin-top:.8rem}details.retorno summary{cursor:pointer;color:var(--azul);font-weight:600}.help-acoes{align-items:center}details.host .metodo{margin-top:.7rem}p.rot-metodo{margin:.2rem 0 .25rem;font-weight:600;font-size:.84rem}form.linha-faixa{display:flex;gap:.5rem;flex-wrap:wrap;margin:.6rem 0}form.linha-faixa input[type=text]{flex:1;min-width:11rem}.mt{margin-top:.8rem}
.lote{margin-top:.8rem;display:flex;flex-wrap:wrap;gap:.6rem .9rem;align-items:center}.lote label{min-width:0;max-width:100%}form.lote+form>.tabela{margin-top:1rem}
th.col-lote,td.col-lote{width:1%;text-align:center}div.acao{display:flex}div.acao input{flex:1 1 20rem}
/* Lista de escolhas fora do formulário de campanha (a limpeza): uma opção por linha, com a explicação embaixo. */
table.bios-cfg{table-layout:fixed;width:100%}table.bios-cfg th.c-cfg{width:38%}table.bios-cfg th.c-val{width:18%}table.bios-cfg th.c-new{width:22%}table.bios-cfg select{width:100%}.bios-hub{display:grid;grid-template-columns:repeat(auto-fit,minmax(min(100%,22rem),1fr));gap:1rem;align-items:stretch}.bios-h2{margin-top:2rem}.lote+.tabela{margin-top:1rem}.bios-hub .card{display:flex;flex-direction:column;margin:0}.bios-hub h3{margin:0 0 .3rem;color:var(--texto)}.bios-hub dl{margin:.2rem 0 1rem}.bios-hub dl div{display:flex;justify-content:space-between;gap:1rem;padding:.4rem 0;border-bottom:1px solid var(--borda)}.bios-hub dd{margin:0;font-weight:600}.bios-hub section>p:last-child{margin:auto 0 0}.bios-consultas{list-style:none;padding:0;display:grid;gap:.5rem}input.pos{width:4.5rem}
@media (max-width:700px){table.bios-cfg{table-layout:auto}}
fieldset.escolhas{display:flex;flex-direction:column;gap:.35rem;margin:0 0 1rem;padding:0;border:0;min-width:0;max-width:52rem}
fieldset.escolhas legend{max-width:100%;overflow-wrap:anywhere;font-weight:600;font-size:.88rem;padding:0;margin-bottom:.45rem}fieldset.escolhas legend small{font-weight:400;color:var(--muted);margin-left:.4rem}
fieldset.escolhas .opcao{display:flex;align-items:flex-start;gap:.6rem;padding:.55rem .75rem;border:1px solid var(--borda);border-radius:6px;cursor:pointer;background:#fff}
fieldset.escolhas .opcao span{display:flex;flex-direction:column;gap:.15rem;min-width:0;overflow-wrap:anywhere}fieldset.escolhas .opcao small{color:var(--muted);font-size:.8rem}
fieldset.escolhas .opcao input{margin-top:.25rem}fieldset.escolhas .opcao:has(input:checked){border-color:var(--azul);background:#eef5fd}
form.limpeza .nota-limpeza{max-width:52rem;margin:.2rem 0 1rem}form.limpeza .tabela{margin-bottom:1rem;max-width:52rem}
/* Leia mais: o começo do texto; aberto, o texto todo. */
td.detalhe{min-width:13rem;max-width:42rem}details.acao-rara summary{cursor:pointer}form.formulario>.opcao{display:flex;align-items:flex-start;gap:.5rem;margin:.2rem 0 .8rem}form.formulario>.opcao span{display:flex;flex-direction:column}form.formulario>.opcao small{color:var(--muted)}form.formulario>.opcao input{margin-top:.25rem}td>a[href^="/painel/maquinas/"]{white-space:nowrap}details.acao-rara[open] summary{margin-bottom:.8rem}
details.leia-mais summary{cursor:pointer;list-style:none}details.leia-mais summary::-webkit-details-marker{display:none}
details.leia-mais .mais,details.leia-mais .menos{color:var(--azul);font-size:.84rem;white-space:nowrap}
details.leia-mais .menos,details.leia-mais[open] .curto,details.leia-mais[open] .mais{display:none}details.leia-mais[open] .menos{display:inline}
.que-erro{white-space:nowrap;font-size:.86rem}.erro-diz{font-size:1.06rem;font-weight:600;margin:.1rem 0 .8rem}details.dicionario summary{cursor:pointer}
details.leia-mais .todo{margin-top:.3rem;max-height:20rem;overflow-y:auto;overflow-wrap:anywhere}
form.grade{display:grid;grid-template-columns:max-content minmax(0,1fr);gap:.65rem 1rem;align-items:center;max-width:46rem}form.grade>*{min-width:0}@media (max-width:600px){form.grade{grid-template-columns:minmax(0,1fr);gap:.3rem}}
form.grade input[type=text]{width:100%}
form.grade .opcao-linha{display:flex;gap:.5rem;align-items:flex-start;font-weight:400}form.grade .opcao-linha input{margin-top:.25rem}
/* Formulário da campanha (Aula 16.6): campos em coluna; o que não vale para o tipo
escolhido some, por :has(), sem JavaScript. Navegador sem :has() mostra tudo, como antes. */
form.campanha{display:flex;flex-direction:column;gap:1.1rem;max-width:46rem}
form.campanha .campo{display:flex;flex-direction:column;gap:.3rem;margin:0;padding:0;border:0}
form.campanha .campo>label:not(.opcao):not(.anel),form.campanha legend{font-weight:600;font-size:.88rem;padding:0;margin-bottom:.2rem}
form.campanha legend small{font-weight:400}
form.campanha small{font-size:.8rem}
form.campanha .opcao{display:flex;align-items:flex-start;gap:.6rem;padding:.55rem .75rem;border:1px solid var(--borda);border-radius:6px;cursor:pointer;background:#fff;margin-bottom:.35rem}
form.campanha .opcao span{display:flex;flex-direction:column;gap:.1rem;min-width:0}form.campanha .opcao small.linha{display:flex;flex-wrap:wrap;align-items:center;gap:.4rem;font-size:.88rem;color:var(--texto)}form.campanha .opcao small.linha input,form.campanha .opcao small.linha select{width:auto}
form.campanha .opcao small{color:var(--muted)}
form.campanha .opcao input{margin-top:.25rem}
form.campanha .opcao:has(input:checked){border-color:var(--azul);background:#eef5fd}
form.campanha .quando .opcao span{flex-direction:row;flex-wrap:wrap;align-items:center;gap:.5rem}
form.campanha .quando .opcao:last-child span{flex-direction:column;align-items:flex-start;gap:.1rem}
form.campanha .chips{display:flex;flex-wrap:wrap;gap:.4rem}
form.campanha .anel{display:inline-flex;align-items:center;gap:.4rem;padding:.35rem .7rem;border:1px solid var(--borda);border-radius:999px;cursor:pointer;background:#fff}
form.campanha .anel:has(input:checked){border-color:var(--azul);background:#eef5fd}
form.campanha details.vazios{margin-top:.5rem}form.campanha details.vazios summary{cursor:pointer;color:var(--muted);font-size:.84rem;margin-bottom:.4rem}
form.campanha:has(input[name=tipo]:checked:not([value=thirdparty])) .so-terceiros,
form.campanha:has(input[name=tipo]:checked:not([value=instalar])) .so-linux,
form.campanha:has(input[name=tipo]:checked:not([value=update]):not([value=windows_update])) .so-fontes,
form.campanha:has(input[name=tipo]:checked:not([value=reboot])) .so-reinicio,
form.campanha:has(input[name=tipo]:checked:not([value=windows_update]):not([value=sistema_todas])) .so-windows,
form.campanha:has(input[name=tipo]:checked:not([value=thirdparty]):not([value=terceiros_todos])) .so-fechar{display:none}
form.campanha:has(input[value=janela]:checked) select[name=prazo]{opacity:.45}
form.campanha .repetir label:not(.opcao){font-size:.88rem;font-weight:400}form.campanha .repetir>div,form.campanha label.rep-hora{margin:.25rem 0}form.campanha .repetir select,form.campanha .repetir input[type=time]{width:auto}
form.campanha .repetir:has(input[name=repetir]:checked:not([value=semana])) .rep-semana,form.campanha .repetir:has(input[name=repetir]:checked:not([value=mes])) .rep-mes,
form.campanha .repetir:has(input[name=repetir]:checked:not([value=patch])) .rep-patch,form.campanha .repetir:has(input[name=repetir][value=""]:checked) .rep-hora{display:none}
form.campanha .acoes{display:flex;align-items:center;gap:.75rem}
/* Saúde do servidor (docs/saude-servidor.md): o veredito, as recomendações e os medidores. */
.saude-veredito{border-left:5px solid var(--st-ok)}.saude-veredito.borda-atencao{border-left-color:var(--st-reinicio)}.saude-veredito.borda-critico{border-left-color:var(--st-erro)}
.saude-veredito h2{font-size:1.25rem}
.saude-recs{list-style:none;margin:0 0 .6rem;padding:0;display:grid;gap:.7rem}
.rec{display:grid;grid-template-columns:5.6rem 1fr;gap:.8rem;align-items:start;padding:.75rem .9rem;border:1px solid var(--borda);border-radius:var(--raio);background:#fff}
.rec-critico{background:#fdf1f1;border-color:#f1c4c4}.rec-atencao{background:#fff8e6;border-color:#f3dc9c}
.rec-tag{display:inline-block;text-align:center;padding:.15rem .45rem;border-radius:999px;font-size:.74rem;font-weight:600;text-transform:uppercase;letter-spacing:.03em;color:#fff;background:var(--st-erro)}
.rec-atencao .rec-tag{background:var(--st-reinicio);color:#1f2328}
.rec-corpo p{margin:.25rem 0 0}.rec-acao b{font-weight:600}
span.nivel-critico{color:var(--st-erro)}span.nivel-ok{color:#0a7d0a}
.saude-nivel{float:right;text-transform:none;letter-spacing:0;font-weight:600}
.medidor{display:block;height:8px;border-radius:4px;background:var(--grade);margin:.45rem 0 .4rem;overflow:hidden}
.medidor-p{display:block;height:100%;border-radius:4px;background:var(--st-ok)}.med-atencao{background:var(--st-reinicio)}.med-critico{background:var(--st-erro)}
@media (max-width:700px){.rec{grid-template-columns:1fr;gap:.4rem}.rec-tag{justify-self:start}}
/* Formulário empilhado (Scripts): rótulo em cima, campo na largura do bloco, dica embaixo. */
form.formulario{display:flex;flex-direction:column;gap:1rem}
ol.roteiro li,.card-cab .muted{overflow-wrap:anywhere;min-width:0}
form.separado{margin-top:1.2rem;padding-top:1rem;border-top:1px solid var(--borda)}
form.formulario .campo{display:flex;flex-direction:column;gap:.3rem;max-width:46rem}
form.formulario .campo>label{font-weight:600;font-size:.88rem}
form.formulario .campo input:not([type=checkbox]):not([type=radio]),form.formulario .campo select{width:100%}
form.formulario .campo .muted{font-size:.82rem}
form.formulario>button{align-self:flex-start}
details.lugar{border-top:1px solid var(--borda);padding:.55rem 0}details.lugar summary{cursor:pointer}details.lugar h3{font-size:.92rem;margin:.8rem 0 .4rem}details.lugar form{margin:0}
.opcoes-linha{display:flex;flex-wrap:wrap;gap:.35rem 1.1rem}.opcoes-linha label{font-weight:400}
.formulario .card{display:flex;flex-direction:column;gap:.8rem}.formulario .card>h2,.formulario .card>h3{margin:0}
form.formulario>p{margin:0}
/* Campanha: os jobs por estado, cada um um filtro. */
.camp-estados{list-style:none;padding:0;margin:0 0 1rem;display:flex;flex-wrap:wrap;gap:.5rem}
.camp-estados .chip{display:inline-flex;align-items:center;gap:.35rem;padding:.25rem .6rem;border:1px solid var(--borda);border-radius:999px;background:#fff;text-decoration:none;color:var(--texto)}
.camp-estados .chip.ativo{border-color:var(--azul);background:#eef5fd}
/* Ligar agora (docs/wake-on-lan.md, Aula 22.2). */
#ligar form{margin:0 0 1rem}td.nivel-ok{color:#0a7d0a}
/* Celular: fica por último para valer sobre as regras de base acima. Os dados em duas
colunas viram uma, o botão comprido quebra a linha em vez de alargar a página. */
@media (max-width:600px){dl.dados{grid-template-columns:minmax(0,1fr);gap:.1rem}dl.dados dt{margin-top:.55rem;font-size:.8rem}dl.dados dt:first-child{margin-top:0}
button{white-space:normal}form.inline{display:flex;flex-wrap:wrap;align-items:center;gap:.4rem;margin:.4rem 0 0}
form.busca input[type=search]{flex:1 1 9rem;min-width:0}}
` + panelUXCSS + discoveryOverviewCSS
