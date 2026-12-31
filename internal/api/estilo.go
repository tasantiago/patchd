package api

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"strings"
	"sync"

	"github.com/tasantiago/patchd/internal/jobs"
	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/ui"
)

// Folha de estilo do painel num arquivo só (Aula 20.4). Até a 20.3 o CSS ia dentro de cada
// página, e a CSP precisava de style-src 'unsafe-inline': com ela, quem conseguisse pôr
// HTML numa página (o html/template impede, mas é a segunda linha de defesa) mudaria a
// aparência à vontade, ou vazaria dados por seletores de CSS. Agora a CSP pede style-src
// 'self', e o arquivo vem com a versão (o hash do conteúdo) na URL: cache longo, e uma
// versão nova do servidor muda o endereço.

// panelCSS: o tema (layout das aplicações, theme.go) e o que antes ficava em cada tela.
var panelCSS = themeCSS + loginCSS + paramCSS + selfServiceCSS + dashboardCSS + gaugeCSS + liveCSS + standardizationCSS + widthCSS() + numHeadCSS() + questionCSS() + panelGuidanceCSS + appleBusinessCSS + visionOneCSS + screenCSS + screenAdminCSS + ui.TalkCSS + neighborsCSS + telegramCSS + diagCSS + labelsCSS + visitCSS + ui.AskCSS(protocol.HelpAskCategories()) + postureCSS + macsCSS + provisionCSS + timelineCSS + refusedCSS + reviewCSS

// cssVersion: os primeiros 16 hexadecimais do SHA-256 do CSS.
var cssVersion = func() string {
	s := sha256.Sum256([]byte(panelCSS))
	return hex.EncodeToString(s[:8])
}()

// styleLink vai no <head> de todas as páginas do painel.
var styleLink = `<link rel="stylesheet" href="/painel/estilo.css?v=` + cssVersion + `"><link rel="stylesheet" href="/painel/escuro.css" media="screen and (prefers-color-scheme: dark)">`

// DarkKey: o modo escuro do painel e da Central ("1": segue o sistema de cada pessoa).
const DarkKey = "PATCHD_MODO_ESCURO"

// darkCSS: o modo escuro, gerado do próprio CSS do painel (internal/ui/dark.go).
var darkCSS = sync.OnceValue(func() string { return ui.Dark(panelCSS) })

func (a *api) darkOn() bool { return a.params != nil && a.params.Value(DarkKey) == "1" }

// darkFile: GET /painel/escuro.css. Desligado, vai vazio. O navegador confere a cada página (304): a
// mudança do parâmetro vale na hora.
func (a *api) darkFile(w http.ResponseWriter, r *http.Request) {
	css, tag := "", `"desligado"`
	if a.darkOn() {
		css, tag = darkCSS(), `"escuro-`+cssVersion+`"`
	}
	h := w.Header()
	h.Set("Content-Type", "text/css; charset=utf-8")
	h.Set("Cache-Control", "no-cache")
	h.Set("ETag", tag)
	if r.Header.Get("If-None-Match") == tag {
		w.WriteHeader(http.StatusNotModified)
		return
	}
	_, _ = w.Write([]byte(css))
}

// styleFile: GET /painel/estilo.css. Público: a tela de login também usa.
func styleFile(w http.ResponseWriter, r *http.Request) {
	h := w.Header()
	h.Set("Content-Type", "text/css; charset=utf-8")
	h.Set("ETag", `"`+cssVersion+`"`)
	if r.URL.Query().Get("v") == cssVersion {
		h.Set("Cache-Control", "public, max-age=31536000, immutable")
	} else {
		h.Set("Cache-Control", "no-cache")
	}
	if r.Header.Get("If-None-Match") == `"`+cssVersion+`"` {
		w.WriteHeader(http.StatusNotModified)
		return
	}
	_, _ = w.Write([]byte(panelCSS))
}

// widthCSS: as larguras das barras (.w0 a .w100). Eram style="width:N%", e atributo style
// é CSS inline: a CSP sem 'unsafe-inline' o bloqueia.
func widthCSS() string {
	var b strings.Builder
	for i := 0; i <= 100; i++ {
		fmt.Fprintf(&b, ".w%d{width:%d%%}", i, i)
	}
	return b.String() + "\n"
}

// numHeadCols: até que coluna o título acompanha o alinhamento dos números (a tabela mais
// larga do painel, a de Equipamentos, tem 15).
const numHeadCols = 24

// numHeadCSS: o título de uma coluna de números fica à direita, em cima dos números. As
// células de número são td.num (à direita, com algarismos da mesma largura); o título era
// sempre à esquerda, e numa coluna larga ficava longe do valor, parecendo de outra coluna. A
// regra olha a tabela como ela saiu (:has), uma por posição de coluna: vale para toda tabela,
// com ou sem as colunas que só o admin vê, sem marcar título por título nos modelos.
func numHeadCSS() string {
	var sel []string
	for i := 1; i <= numHeadCols; i++ {
		sel = append(sel, fmt.Sprintf("table:has(tbody td.num:nth-child(%d)) thead th:nth-child(%d)", i, i))
	}
	return strings.Join(sel, ",") + "{text-align:right}\n"
}

// questionCSS: o formulário de Perguntas ao parque. A dica embaixo do campo é a da pergunta
// escolhida, e o "nome do valor" só aparece na de registro: sem JavaScript, a regra olha a
// opção marcada (:has). Num navegador sem :has, todas as dicas ficam à vista, como antes.
func questionCSS() string {
	sel := func(sensor string) string {
		return fmt.Sprintf(`form.pergunta:has(#sensor option[value="%s"]:checked)`, sensor)
	}
	var hints []string
	for _, s := range jobs.Sensors {
		hints = append(hints, sel(s)+" .dica-"+s)
	}
	var perUser []string
	for _, s := range jobs.Sensors {
		if jobs.UserSensor(s) {
			perUser = append(perUser, sel(s)+" .so-usuario")
		}
	}
	return `
form.pergunta .dica{display:block}form.pergunta .dica b{color:var(--texto);font-weight:600}form.pergunta .dica code{overflow-wrap:anywhere}
form.pergunta p.acoes{display:flex;flex-wrap:wrap;align-items:center;gap:.4rem .75rem}form.pergunta p.acoes .muted{flex:1 1 16rem;min-width:0;font-size:.82rem}
form.pergunta .so-usuario{max-width:46rem;font-size:.82rem}
code.quebra{overflow-wrap:anywhere;word-break:break-all}
td.item-nome{min-width:12rem}td.item-nome code.item-id{display:block;margin-top:.15rem;font-size:.74rem;color:var(--muted);overflow-wrap:anywhere;word-break:break-all;background:none;padding:0}
p.vazio+h2,div.card+h2{margin-top:1.6rem}
@supports selector(:has(a)){form.pergunta .dica,form.pergunta .so-registro,form.pergunta .so-usuario{display:none}
` + strings.Join(hints, ",") + `{display:block}
` + sel(jobs.SensorRegistry) + ` .so-registro{display:flex}
` + strings.Join(perUser, ",") + `{display:block}}
`
}

// loginCSS: a tela de login e a de volta do RHBK (Aula 11.3; era o pageStyle).
const loginCSS = `
body.entrar{min-height:100vh;position:relative;isolation:isolate;background:var(--fundo);padding-bottom:2rem}
body.entrar::before{content:"";position:absolute;inset:0 0 auto;height:clamp(16rem,39vh,24rem);z-index:-1;
background:radial-gradient(ellipse at 50% 125%,#2e63be,transparent 72%),linear-gradient(125deg,#10213b,#18396a)}
.entrar-marca{display:flex;align-items:center;justify-content:center;gap:.85rem;padding:clamp(2.5rem,10vh,6rem) 1.25rem 1.85rem;
color:#fff;font-weight:700;font-size:1.65rem;letter-spacing:-.02em;overflow-wrap:anywhere;line-height:1.2}
.entrar-marca img{max-width:5rem;max-height:5rem;object-fit:contain}
.entrar-marca .escudo{display:grid;place-items:center;flex:none;width:3rem;height:3rem;border-radius:14px;background:#3067ed;box-shadow:inset 0 1px 1px #ffffff40}
.entrar-marca .escudo svg{width:1.85rem;height:1.85rem}
main.entrar{max-width:26rem;margin:0 auto;padding:0 1rem}
main.entrar h1{margin:0 0 1.25rem;font-size:1.45rem;letter-spacing:-.025em;font-weight:700}
main.entrar .card{padding:clamp(1.25rem,5vw,2rem);border-radius:18px;box-shadow:0 16px 42px #0b214a15,0 3px 8px #10213b0a}
main.entrar label{display:block;margin-top:1rem;font-weight:600}
main.entrar textarea{font:inherit;padding:.5rem .7rem;border:1px solid var(--borda);resize:vertical}
main.entrar input,main.entrar textarea{display:block;width:100%;min-height:2.75rem;margin-top:.4rem;font-size:1rem;font-weight:400}
main.entrar button{margin-top:1.45rem;width:100%;padding:.65rem;min-height:2.75rem}
main.entrar small{display:block;margin-top:.3rem;color:var(--muted)}
a.sso{display:block;text-align:center;padding:.65rem;border:1px solid var(--azul);border-radius:8px;text-decoration:none;color:var(--azul);font-weight:600}
a.sso:hover{background:#eef5fd}.ou{display:flex;align-items:center;gap:.65rem;justify-content:center;color:var(--muted);margin:1rem 0 0;font-size:.82rem}
.ou::before,.ou::after{content:"";flex:1;height:1px;background:var(--borda)}
main.entrar.volta{padding-top:4rem}
`

// paramCSS: Configuração › Parâmetros (Aula 19.2).
const paramCSS = `
.param{display:grid;grid-template-columns:minmax(12rem,16rem) minmax(0,1fr);gap:.4rem 1.2rem;padding:.9rem 0;border-top:1px solid var(--borda)}.param:first-of-type{border-top:0;padding-top:.2rem}
.param label{font-weight:600}.param .campo{display:flex;flex-wrap:wrap;align-items:center;gap:.5rem}.param .campo input[type=text]{flex:1 1 18rem;max-width:32rem}.param .campo input[type=number]{width:8rem}
.param .info{grid-column:2;font-size:.82rem;color:var(--muted);display:flex;flex-direction:column;gap:.15rem}.param .origem b{color:var(--texto);font-weight:500}
.fonte{display:inline-block;padding:0 .45rem;border-radius:999px;font-size:.72rem;font-weight:600;margin-right:.3rem}.fonte.tela{background:#eef0fd;color:var(--destaque)}.fonte.env{background:#eef1f4;color:#4b5563}.fonte.padrao{background:#f6f7f9;color:var(--muted)}
.param.problema{background:#fdf6f6}.param .erro-campo{color:var(--vermelho);font-size:.85rem}.param button.link{background:none;border:0;color:var(--azul);padding:0;font-size:.82rem;text-decoration:underline}
.param input:disabled,.param select:disabled{background:#f3f4f6;color:var(--muted);cursor:not-allowed}.param-salvar{display:flex;flex-wrap:wrap;gap:.7rem;align-items:center;margin-top:.6rem}.param label.caixa{font-weight:400;display:inline-flex;gap:.35rem;align-items:center;margin-right:.8rem}@media (max-width:700px){.param{grid-template-columns:1fr}.param .info{grid-column:1}}
`

// selfServiceCSS: a oferta em lote do autoatendimento e a decisão dos pedidos (Aulas 17.x).
const selfServiceCSS = `
.ss-lote{display:flex;flex-wrap:wrap;gap:.6rem 1rem;align-items:center;border:1px solid var(--borda);border-radius:var(--raio);padding:.7rem .9rem;margin:.9rem 0 0}.ss-lote legend{font-weight:600;padding:0 .3rem}.ss-lote label{display:flex;gap:.35rem;align-items:center}.ss-lote input[type=text]{width:16rem}tr.ss-erro td{background:#fdf2f2}.ss-erro-msg{color:var(--vermelho);font-size:.85rem;margin-top:.25rem}.ss-salvar{display:flex;gap:.6rem;align-items:center;margin:.9rem 0 0}
.decisao{display:flex;flex-wrap:wrap;gap:.4rem;align-items:center}.decisao form{display:flex;gap:.3rem;margin:0}.decisao input{width:13rem}
form.resposta-sugestao{display:flex;flex-direction:column;align-items:flex-start;gap:.3rem;margin:0;width:15rem}form.resposta-sugestao input{width:100%;box-sizing:border-box}
.texto-sugestao{white-space:pre-line;overflow-wrap:anywhere;min-width:10rem;max-width:22rem}#sugestoes td{overflow-wrap:break-word}#sugestoes td .muted.texto-sugestao{display:inline-block;min-width:9rem}
`
