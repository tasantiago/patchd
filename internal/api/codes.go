package api

import (
	"context"
	"html/template"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/tasantiago/patchd/internal/errcode"
	"github.com/tasantiago/patchd/internal/telegram"
	"github.com/tasantiago/patchd/internal/texto"
)

// "O que quer dizer este erro?" (docs/codigos.md): o código que aparece na tela, em português, com o que fazer.
// O dicionário vem com o patchd: nada é procurado na internet. Todos os perfis veem.

const (
	codesURL      = "/painel/erros"
	maxCodeText   = 300 // cabe a mensagem inteira
	codeSeenDays  = 30
	codeSeenLimit = 3 * time.Second // o significado não espera a conta do parque
	tgCodes       = 3
)

func codeURL(q string) string { return codesURL + "?" + url.Values{"q": {q}}.Encode() }

// codeLink: a explicação do código que há num resultado; vazio: não há um conhecido.
func codeLink(detail string) string {
	if c := errcode.In(detail); c != "" {
		return codeURL(c)
	}
	return ""
}

type codeRow struct {
	errcode.Entry
	FixLabel string
	Seen     int // em quantas máquinas apareceu nas tarefas dos últimos 30 dias
}

// codesOf procura os códigos do texto, com o que o parque já viu deles.
func (a *api) codesOf(ctx context.Context, text string) []codeRow {
	var out []codeRow
	since := a.now().Add(-codeSeenDays * 24 * time.Hour)
	ctx, cancel := context.WithTimeout(ctx, codeSeenLimit)
	defer cancel()
	seen, failed := map[string]int{}, false
	for _, e := range errcode.Lookup(text) {
		r := codeRow{Entry: e}
		if e.Fix != "" {
			r.FixLabel = quickFixLabel(e.Fix)
		}
		// O número pequeno, o "HTTP 503" e o "evento 41" não dizem nada num resultado de tarefa.
		if _, done := seen[e.Code]; !done && !failed && e.Value > 255 && !strings.Contains(e.Code, " ") {
			n, err := a.store.MachinesWithError(ctx, e.Code, since)
			if failed = err != nil; failed {
				a.logger.Warn("códigos de erro: não deu para contar as máquinas", "error", err)
			}
			seen[e.Code] = n
		}
		r.Seen = seen[e.Code]
		out = append(out, r)
	}
	return out
}

type codesView struct {
	pageBase
	Q        string
	Rows     []codeRow
	Sections []errcode.Section
	Days     int
}

// codesPage: GET /painel/erros (q: o código, ou a mensagem inteira).
func (a *api) codesPage(w http.ResponseWriter, r *http.Request) {
	v := codesView{pageBase: a.base(r, "O que quer dizer este erro?", "erros"), Q: strings.TrimSpace(texto.Clip(r.URL.Query().Get("q"), maxCodeText)), Days: codeSeenDays}
	if v.Q != "" {
		v.Rows = a.codesOf(r.Context(), v.Q)
	}
	if len(v.Rows) == 0 {
		v.Sections = errcode.All()
	}
	a.render(w, r, http.StatusOK, "erros", v)
}

func init() {
	template.Must(pages.New("erros").Parse(`{{template "topo" .}}
<h1>O que quer dizer este erro?</h1>
<p class="muted">Cole o código, ou a mensagem inteira: do Windows, de um instalador, da impressora, da VPN, do navegador ou de uma tela azul.</p>
<form class="busca" method="get" action="/painel/erros"><label for="er-q" class="sr">Código ou mensagem de erro</label><input id="er-q" type="search" name="q" value="{{.Q}}" maxlength="300" placeholder="Ex.: 0x0000011b ao imprimir" autocomplete="off" spellcheck="false"><button type="submit">Procurar</button></form>
{{range .Rows}}<div class="card"><div class="card-cab"><h2><code>{{.Code}}</code></h2><span class="muted">{{.Where}}</span></div>
<p class="erro-diz">{{.Means}}</p><dl class="dados"><dt>O que fazer</dt><dd>{{.Do}}{{if .FixLabel}}<br><span class="muted">Correção rápida, no diagnóstico do computador: <b>{{.FixLabel}}</b>.</span>{{end}}</dd>
{{if .You}}<dt>O que dizer à pessoa</dt><dd>{{.You}}</dd>{{end}}{{if .Seen}}<dt>Nas tarefas</dt><dd>Apareceu em {{if eq .Seen 1}}um computador{{else}}{{.Seen}} computadores{{end}} nos últimos {{$.Days}} dias.</dd>{{end}}
{{if and .Name (ne .Name .Code)}}<dt>Nome oficial</dt><dd><code>{{.Name}}</code></dd>{{end}}</dl></div>
{{else}}{{if .Q}}<p class="vazio"><strong>Nenhum código em “{{.Q}}”.</strong> Copie o código como aparece na tela, com o 0x na frente, se houver.</p>{{end}}{{end}}
{{if .Sections}}<h2>O dicionário inteiro</h2>{{range .Sections}}<details class="card dicionario"><summary><b>{{.Name}}</b> <span class="muted">{{len .List}} códigos</span></summary><div class="tabela"><table><tbody>{{range .List}}<tr><td class="nowrap"><a href="/painel/erros?q={{.Code}}"><code>{{.Code}}</code></a></td><td class="col-texto">{{.Means}}</td></tr>{{end}}</tbody></table></div></details>{{end}}
{{else}}<p><a href="/painel/erros">Ver o dicionário inteiro</a></p>{{end}}
{{template "fim" .}}`))
}

// tgCodeCommand: /erro CÓDIGO, ou a mensagem inteira.
func (a *api) tgCodeCommand(ctx context.Context, c *telegram.Client, chat int64, arg string) {
	arg = strings.TrimSpace(texto.Clip(arg, maxCodeText))
	if arg == "" {
		a.tgSend(ctx, c, chat, "🔎 <b>O que quer dizer este erro?</b>\nMande /erro e o código, ou a mensagem inteira. Ex.: "+telegram.Code("/erro 0x0000011b"), nil)
		return
	}
	rows := a.codesOf(ctx, arg)
	if len(rows) == 0 {
		a.tgSend(ctx, c, chat, telegram.Fmt("Nenhum código em “%s”. Copie como aparece na tela, com o 0x na frente, se houver.", arg), nil)
		return
	}
	var h telegram.HTML
	for i, r := range rows[:min(len(rows), tgCodes)] {
		if i > 0 {
			h += "\n\n"
		}
		h += "🔎 " + telegram.Code(r.Code) + telegram.Fmt(" · %s\n<b>%s</b>\n🔧 %s", r.Where, r.Means, r.Do)
		if r.FixLabel != "" {
			h += telegram.Fmt("\n⚡ Correção rápida, em /maquina: <b>%s</b>", r.FixLabel)
		}
		if r.You != "" {
			h += telegram.Fmt("\n🗣 À pessoa: %s", r.You)
		}
		if r.Seen > 0 {
			h += telegram.Fmt("\n📊 Nas tarefas de %d computador(es) em %d dias", r.Seen, codeSeenDays)
		}
	}
	a.tgSend(ctx, c, chat, h, nil)
}
