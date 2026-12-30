package userapp

import (
	"context"
	"fmt"
	"hash/crc32"
	"html/template"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/tasantiago/patchd/internal/localapi"
	"github.com/tasantiago/patchd/internal/protocol"
)

// A conversa com o técnico, antes do acesso remoto (docs/conversa.md). Quem começa é o técnico: a Central pergunta ao agente deste computador se há uma
// esperando, abre a página dela e leva as respostas. A página não depende da loja nem do servidor para abrir.

const (
	tabTalk = "conversa" // o que o clique no aviso abre (TabURL)

	talkPath      = "conversa"
	talkLinesPath = "conversa/mensagens"
	talkSayPath   = "conversa/dizer"
	talkEndPath   = "conversa/encerrar"

	// TalkEvery: de quanto em quanto se pergunta ao agente. A pergunta não sai do computador.
	TalkEvery = 10 * time.Second
	// talkFresh: a leitura desta idade serve a todas as abas; talkHold: quanto a lista espera por novidade.
	talkFresh = 2 * time.Second
	talkHold  = 20 * time.Second
	// talkWatched: a página que perguntou há menos que isto está aberta.
	talkWatched = 30 * time.Second
)

type talkState struct {
	reading sync.Mutex // uma leitura de cada vez, com todas as abas
	readAt  time.Time

	mu      sync.Mutex
	call    *protocol.TalkCall // a que espera, ou a última
	view    *protocol.TalkView // como o servidor a deu por último
	lost    bool               // o servidor não respondeu na última leitura
	over    bool               // acabou, ou é de outra conta
	watched time.Time          // quando uma página perguntou por ela
	told    int64              // a última mensagem que a pessoa viu, ou de que foi avisada
	draft   string             // a mensagem que não foi
	problem string
}

// with: com quem é a conversa aberta; vazio: nenhuma.
func (t *talkState) with() string {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.call == nil || t.over {
		return ""
	}
	return t.call.By
}

func lastLine(v *protocol.TalkView) (l protocol.TalkLine) {
	if v != nil && len(v.Lines) > 0 {
		l = v.Lines[len(v.Lines)-1]
	}
	return l
}

// askTalk faz uma ação na conversa id e guarda a resposta.
func (a *App) askTalk(ctx context.Context, id int64, action, text string) localapi.Response {
	ctx, cancel := context.WithTimeout(ctx, 40*time.Second)
	defer cancel()
	resp, err := a.Call(ctx, localapi.Request{Op: localapi.OpTalk, ID: id, Action: action, Detail: text})
	t := &a.talk
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.call == nil || t.call.ID != id {
		return resp
	}
	t.lost = false
	switch {
	case err == nil && resp.OK && resp.Talk != nil:
		if t.view == nil || resp.Talk.Ended || lastLine(resp.Talk).ID >= lastLine(t.view).ID { // a resposta que se atrasou não apaga a nova
			t.view, t.over = resp.Talk, resp.Talk.Ended
		}
		if action != protocol.TalkPeek && action != protocol.TalkBusy {
			t.told = max(t.told, lastLine(t.view).ID)
		}
	case err == nil && resp.Code == localapi.CodeNoTalk:
		t.over = true
	case action == protocol.TalkRead || action == protocol.TalkPeek:
		t.lost = true
	}
	if err != nil {
		return localapi.Response{Code: localapi.CodeUnavailable, Error: err.Error()}
	}
	return resp
}

// WatchTalk pergunta ao agente, a cada every, se um técnico quer conversar. A conversa nova abre a página; com uma apresentação em tela cheia, só avisa, e
// abre quando ela terminar. Com a página fechada, cada mensagem nova vira um aviso.
func (a *App) WatchTalk(ctx context.Context, every time.Duration, open func(url string), presenting func() bool, out chan<- Notice) {
	tell := func(text string) {
		select {
		case out <- Notice{Talk: text}:
		case <-ctx.Done():
		case <-time.After(5 * time.Second): // o ícone não leu; a página já diz
		}
	}
	t := &a.talk
	pending, busySaid := int64(0), time.Time{}
	wait := every
	for {
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		}
		wait = every
		cctx, cancel := context.WithTimeout(ctx, 30*time.Second)
		resp, err := a.Call(cctx, localapi.Request{Op: localapi.OpTalkCall})
		cancel()
		if err != nil || !resp.OK {
			if err == nil && (resp.Code == localapi.CodeInvalid || resp.Code == localapi.CodeOff) { // o agente anterior
				wait = max(every, 30*every)
			}
			continue
		}
		call := resp.TalkCall
		t.mu.Lock()
		switch {
		case call == nil:
			t.over = true
		case t.call == nil || t.call.ID != call.ID:
			t.call, t.view, t.lost, t.over, t.told, t.draft, t.problem = call, nil, false, false, 0, "", ""
			t.watched, pending, busySaid = time.Time{}, call.ID, time.Time{}
		case t.over && t.view != nil && !t.view.Ended: // o agente reiniciou, e só agora soube dela de novo
			t.over = false
		}
		over, viewing := t.over, time.Since(t.watched) < talkWatched
		t.mu.Unlock()
		if call == nil || over {
			pending = 0
			continue
		}
		who := strings.TrimSpace(clip(call.By, 80))
		switch {
		case pending == call.ID && presenting != nil && presenting():
			if time.Since(busySaid) > time.Minute {
				if busySaid.IsZero() {
					tell(who + ", da equipe de TI, quer falar com você. A conversa abre quando a apresentação terminar.")
				}
				a.askTalk(ctx, call.ID, protocol.TalkBusy, "")
				busySaid = time.Now()
			}
		case pending == call.ID:
			if a.askTalk(ctx, call.ID, protocol.TalkRead, ""); !a.talkOver() { // de outra conta, ou já encerrada: não abre nada
				open(a.TabURL(tabTalk))
				tell(who + ", da equipe de TI, está falando com você. Clique para abrir a conversa.")
			}
			pending = 0
		case !viewing:
			a.askTalk(ctx, call.ID, protocol.TalkPeek, "")
			t.mu.Lock()
			l := lastLine(t.view)
			fresh := l.ID > t.told
			t.told = max(t.told, l.ID)
			t.mu.Unlock()
			if fresh && l.From != protocol.TalkPerson {
				tell(strings.TrimPrefix(who+": ", ": ") + strings.Join(strings.Fields(l.Text), " "))
			}
		}
	}
}

func (a *App) talkOver() bool {
	a.talk.mu.Lock()
	defer a.talk.mu.Unlock()
	return a.talk.over
}

// readTalk renova a conversa aberta, sem perguntar de novo quando outra aba acabou de fazer isso.
func (a *App) readTalk(ctx context.Context) {
	t := &a.talk
	t.reading.Lock()
	defer t.reading.Unlock()
	t.mu.Lock()
	call, over := t.call, t.over
	if call != nil && !over {
		t.watched = time.Now()
	}
	t.mu.Unlock()
	if call == nil || over || time.Since(t.readAt) < talkFresh {
		return
	}
	a.askTalk(ctx, call.ID, protocol.TalkRead, "")
	t.readAt = time.Now()
}

type talkRow struct{ Class, Who, When, Text string }

type talkPageData struct {
	Title, Base, By, Problem, Draft, Status, StatusClass, Next string
	Dark, Open                                                 bool
	Max                                                        int
	Rows                                                       []talkRow
}

func (a *App) talkData() talkPageData {
	d := talkPageData{Title: Title, Base: a.base(), Max: protocol.MaxTalkText}
	if c, _ := a.recall(); c.Catalog != nil {
		d.Dark = c.Catalog.Dark
	}
	t := &a.talk
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.call == nil {
		d.Status = "Não há conversa com a equipe de TI agora."
		return d
	}
	d.By, d.Open, d.Problem, d.Draft = t.call.By, !t.over, t.problem, t.draft
	last := int64(0)
	if t.view != nil {
		for _, l := range t.view.Lines {
			row := talkRow{Who: l.By, When: l.At.In(a.loc()).Format("15:04"), Text: l.Text}
			switch last = l.ID; l.From {
			case protocol.TalkPerson:
				row.Class, row.Who = "eu", "Você"
			case protocol.TalkNote:
				row.Class, row.Who = "aviso-papo", ""
			}
			d.Rows = append(d.Rows, row)
		}
	}
	switch {
	case t.over && t.view != nil && t.view.Ended && t.view.EndedBy == protocol.TalkPerson:
		d.Status = "Você encerrou a conversa. Pode fechar esta página."
	case t.over && t.view != nil && t.view.Ended && t.view.EndedBy == "":
		d.Status = "A conversa foi encerrada por falta de mensagens. Pode fechar esta página."
	case t.over:
		d.Status = "A conversa acabou. Pode fechar esta página."
	case t.lost:
		d.Status, d.StatusClass = "Sem contato com o servidor da TI agora. Esta página tenta de novo sozinha.", "atencao"
	default:
		d.Status, d.StatusClass = "Conversando com "+t.call.By+", da equipe de TI.", "ok"
	}
	if d.Open {
		d.Next = fmt.Sprintf("%d-%08x", last, crc32.ChecksumIEEE([]byte(d.Status)))
	}
	return d
}

// talkPages: a página da conversa e, dentro dela, a lista de mensagens, que espera até haver novidade.
func (a *App) talkPages(w http.ResponseWriter, r *http.Request, sub string) {
	h := w.Header()
	h.Set("Content-Type", "text/html; charset=utf-8")
	csp := h.Get("Content-Security-Policy")
	if sub == talkPath {
		h.Set("Content-Security-Policy", csp+"; frame-src 'self'")
		_ = talkTmpl.ExecuteTemplate(w, "conversa", a.talkData())
		return
	}
	h.Set("Content-Security-Policy", strings.Replace(csp, "frame-ancestors 'none'", "frame-ancestors 'self'", 1))
	h.Set("X-Frame-Options", "SAMEORIGIN")
	a.mu.Lock()
	life := a.life
	a.mu.Unlock()
	if life == nil {
		life = r.Context()
	}
	until := time.Now().Add(talkHold)
	for {
		a.readTalk(r.Context())
		d := a.talkData()
		if d.Next == "" || d.Next != r.URL.Query().Get("visto") || !time.Now().Before(until) {
			_ = talkTmpl.ExecuteTemplate(w, "mensagens", d)
			return
		}
		select {
		case <-r.Context().Done():
			return
		case <-life.Done():
			return
		case <-time.After(talkFresh / 4):
		}
	}
}

// talkAction: a mensagem da pessoa, ou "encerrar".
func (a *App) talkAction(w http.ResponseWriter, r *http.Request, sub string) {
	r.Body = http.MaxBytesReader(w, r.Body, 16<<10)
	if err := r.ParseForm(); err != nil {
		http.Error(w, "formulário inválido", http.StatusBadRequest)
		return
	}
	t := &a.talk
	t.mu.Lock()
	call, over := t.call, t.over
	t.problem, t.draft = "", ""
	t.mu.Unlock()
	if call != nil && !over {
		action, text := protocol.TalkEnd, ""
		if sub == talkSayPath {
			action, text = protocol.TalkSay, protocol.CleanText(r.PostFormValue("mensagem"))
		}
		problem := ""
		if err := protocol.CheckTalkText(text); action == protocol.TalkSay && err != nil {
			problem = err.Error()
		} else if resp := a.askTalk(r.Context(), call.ID, action, text); !resp.OK && resp.Code != localapi.CodeNoTalk {
			problem = userError(resp)
		}
		if problem != "" {
			t.mu.Lock()
			t.problem, t.draft = "Não foi: "+strings.TrimSuffix(problem, ".")+".", text
			t.mu.Unlock()
		}
	}
	http.Redirect(w, r, (&url.URL{Path: a.base() + talkPath}).String(), http.StatusSeeOther)
}

const talkCSS = `
.papo-pagina{display:block;background:var(--fundo)}
.papo-pagina main{max-width:46rem}
.papo-escreve input{font:inherit;min-height:2.75rem;padding:.55rem .8rem;border:1px solid var(--borda);border-radius:9px;background:#fff;color:var(--texto)}
.papo-lembrete{color:var(--muted);font-size:.9rem}
`

const talkHead = `<!doctype html>
<html lang="pt-BR"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1">`

const talkStyle = `<link rel="stylesheet" href="{{.Base}}estilo.css">{{if .Dark}}<link rel="stylesheet" href="{{.Base}}escuro.css" media="(prefers-color-scheme: dark)">{{end}}</head>`

var talkTmpl = template.Must(template.Must(template.New("conversa").Parse(talkHead + `<title>Conversa com a TI · {{.Title}}</title>` + talkStyle + `
<body class="papo-pagina"><main id="conteudo">
<h1>{{if .By}}{{.By}}, da equipe de TI, está falando com você{{else}}Conversa com a TI{{end}}</h1>
{{if .By}}<p class="papo-lembrete">Escreva aqui embaixo. <b>A TI nunca pede a sua senha</b>: não a escreva em lugar nenhum. Se o técnico precisar ver a sua tela, o computador pergunta antes, e você decide.</p>{{end}}
{{with .Problem}}<p class="aviso erro" role="alert">{{.}}</p>{{end}}
<iframe class="papo-quadro" src="{{.Base}}conversa/mensagens" title="Mensagens da conversa"></iframe>
{{if .Open}}<form class="papo-escreve" method="post" action="{{.Base}}conversa/dizer"><label class="sr" for="dizer">Sua mensagem</label><input id="dizer" name="mensagem" value="{{.Draft}}" maxlength="{{.Max}}" required autocomplete="off" autofocus placeholder="Escreva e aperte Enter"><button type="submit">Enviar</button></form>
<div class="papo-fim"><form method="post" action="{{.Base}}conversa/encerrar"><button class="sec" type="submit">Encerrar a conversa</button></form></div>
{{else}}<p><a href="{{.Base}}">Abrir a {{.Title}}</a></p>{{end}}
</main></body></html>`)).New("mensagens").Parse(talkHead + `<title>Mensagens da conversa</title>
{{if .Next}}<meta http-equiv="refresh" content="1;url={{.Base}}conversa/mensagens?visto={{.Next}}">{{end}}` + talkStyle + `
<body class="papo-corpo"><p class="papo-estado{{if .StatusClass}} {{.StatusClass}}{{end}}" role="status">{{.Status}}</p>
<div class="papo-rolo"><ul class="papo" aria-live="polite">{{range .Rows}}<li{{if .Class}} class="{{.Class}}"{{end}}>{{.Text}}<small>{{if .Who}}{{.Who}} · {{end}}{{.When}}</small></li>{{end}}</ul></div></body></html>`))
