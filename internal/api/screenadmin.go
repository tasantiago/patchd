package api

import (
	"errors"
	"fmt"
	"html/template"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/tasantiago/patchd/internal/panel"
	"github.com/tasantiago/patchd/internal/store"
	"github.com/tasantiago/patchd/internal/tela"
)

// A senha do administrador local dentro da Tela remota (docs/tela-remota.md): coberta até o técnico pedir. O pedido vai para a auditoria antes de
// ela aparecer, com o motivo da sessão, e a senha é trocada 5 minutos depois. É uma página dentro da página: o vídeo não para quando ela muda.
// Coberta, a senha não está no HTML: o que se vê borrado é um texto fixo.

const (
	// screenAdminShown: quanto a senha fica à mostra; depois, o campo se cobre sozinho.
	screenAdminShown = 2 * time.Minute
	// screenAdminWait: de quanto em quanto o quadro confere a troca em andamento (segundos).
	screenAdminWait = 3
)

type screenAdminView struct {
	ID, Name       string
	Over           bool   // a sessão acabou, ou ainda não foi aceita
	Why            string // por que não há senha a mostrar aqui
	Error          string
	None           bool // o computador ainda não tem uma na guarda
	Failed         string
	Waiting        bool
	Account, Login string
	Off, Unsure    bool
	Password       string
	Typed, Control bool
	Rotate         string // a hora da troca marcada
	Overdue        bool   // a hora já passou: troca assim que der
	Minutes        int
	Refresh        int
}

// screenAdminView monta o quadro. kept: a senha que ele oferece.
func (a *api) screenAdminView(r *http.Request, info tela.Info) (v screenAdminView, kept keptAdmin, err error) {
	v = screenAdminView{ID: info.ID, Control: info.Control, Over: info.State != tela.StateActive, Minutes: int(localAdminAfterScreen / time.Minute)}
	if v.Over {
		return v, kept, nil
	}
	if kept, err = a.keptLocalAdmin(r.Context(), info.MachineID); err != nil {
		return v, kept, err
	}
	l := kept.valid
	if v.Why = kept.why; v.Why != "" {
		return v, kept, nil
	}
	v.None = l.ID == 0 || l.EscrowKeyID != a.escrow.id
	if v.None {
		l = store.LocalAdminPassword{MachineID: info.MachineID, Account: kept.account}
	}
	v.Account, v.Off = a.localAdminAccount(r.Context(), l)
	if v.Login = v.Account; l.Account == "" {
		v.Login = `.\` + v.Account
	}
	v.Unsure = l.State == store.BIOSUncertain || kept.last.State == store.BIOSUncertain
	if kept.last.State == store.BIOSFailed {
		v.Failed = shortError(kept.last.Result, 200)
	}
	if kept.waiting {
		v.Waiting, v.Refresh = true, screenAdminWait
		return v, kept, nil
	}
	if l.RotateAt != nil {
		left := l.RotateAt.Sub(a.now())
		v.Rotate, v.Overdue = a.clock(*l.RotateAt), left <= 0
		v.Refresh = int(max(left, 0)/time.Second) + int(localAdminRevealedEvery/time.Second) // para mostrar a troca quando ela começar
	}
	return v, kept, nil
}

func (a *api) renderScreenAdmin(w http.ResponseWriter, r *http.Request, v screenAdminView) {
	a.renderWith(w, r, http.StatusOK, "tela-senha", v, func(h http.Header) {
		h.Set("X-Frame-Options", "SAMEORIGIN")
		h.Set("Content-Security-Policy", strings.Replace(h.Get("Content-Security-Policy"), "frame-ancestors 'none'", "frame-ancestors 'self'", 1))
	})
}

func screenAdminBack(id string, q url.Values) string {
	to := "/painel/tela/" + id + "/senha"
	if len(q) > 0 {
		to += "?" + q.Encode()
	}
	return to
}

// screenAdminPage: GET /painel/tela/{sessao}/senha. O quadro, com a senha coberta.
func (a *api) screenAdminPage(w http.ResponseWriter, r *http.Request, s panel.Session) {
	info, ok := a.screenSession(w, r, s)
	if !ok {
		return
	}
	v, _, err := a.screenAdminView(r, info)
	if err != nil {
		a.internalError(w, r, "ler a senha do administrador local", err)
		return
	}
	v.Error, v.Typed = shortError(r.URL.Query().Get("erro"), 250), r.URL.Query().Has("digitada")
	a.renderScreenAdmin(w, r, v)
}

// screenAdminReveal: o que exibir e digitar têm em comum. ok falso: a resposta já foi dada.
func (a *api) screenAdminReveal(w http.ResponseWriter, r *http.Request, s panel.Session, info tela.Info, how string) (pw string, ok bool) {
	v, kept, err := a.screenAdminView(r, info)
	if err != nil {
		a.internalError(w, r, "ler a senha do administrador local", err)
		return "", false
	}
	if v.Over || v.Why != "" || v.None || v.Waiting { // o quadro diz por quê
		http.Redirect(w, r, screenAdminBack(info.ID, nil), http.StatusSeeOther)
		return "", false
	}
	reason := fmt.Sprintf("%s (%s na Tela remota, job %d; troca em %d minutos)", info.Reason, how, info.JobID, v.Minutes)
	pw, refusal, err := a.revealLocalAdmin(r, s, kept.valid, reason, localAdminAfterScreen)
	if err != nil {
		a.internalError(w, r, "revelar a senha do administrador local", err)
		return "", false
	}
	if refusal != "" {
		http.Redirect(w, r, screenAdminBack(info.ID, url.Values{"erro": {refusal}}), http.StatusSeeOther)
		return "", false
	}
	return pw, true
}

// screenAdminShowAction: POST /painel/tela/{sessao}/senha/exibir. A resposta traz a senha; sozinha, ela volta a ficar coberta.
func (a *api) screenAdminShowAction(w http.ResponseWriter, r *http.Request, s panel.Session) {
	info, ok := a.screenSession(w, r, s)
	if !ok {
		return
	}
	pw, ok := a.screenAdminReveal(w, r, s, info, "exibida")
	if !ok {
		return
	}
	v, _, err := a.screenAdminView(r, info) // de novo: agora com a hora da troca
	if err != nil {
		a.internalError(w, r, "ler a senha do administrador local", err)
		return
	}
	v.Password = pw
	if hide := int(screenAdminShown / time.Second); v.Refresh == 0 || v.Refresh > hide {
		v.Refresh = hide
	}
	a.renderScreenAdmin(w, r, v)
}

// screenAdminTypeAction: POST /painel/tela/{sessao}/senha/digitar. A senha vai para onde está o cursor na máquina, sem passar pelos olhos do técnico.
// Vale como revelação: se o campo não esconde o que se digita, alguém a viu.
func (a *api) screenAdminTypeAction(w http.ResponseWriter, r *http.Request, s panel.Session) {
	info, ok := a.screenSession(w, r, s)
	if !ok {
		return
	}
	if !info.Control {
		http.Error(w, "a sessão é só para ver", http.StatusForbidden)
		return
	}
	pw, ok := a.screenAdminReveal(w, r, s, info, "digitada")
	if !ok {
		return
	}
	q := url.Values{"digitada": {"1"}}
	switch err := a.screen.Text(info.ID, s.Username, pw); {
	case errors.Is(err, tela.ErrQueueFull):
		q = url.Values{"erro": {"a senha não foi digitada: a máquina está atrasada. Espere um pouco e tente de novo"}}
	case err != nil: // a sessão acabou agora; o quadro diz
		q = nil
	}
	http.Redirect(w, r, screenAdminBack(info.ID, q), http.StatusSeeOther)
}

// screenAdminRotateAction: POST /painel/tela/{sessao}/senha/trocar. Cria a primeira, ou troca já a que foi usada.
func (a *api) screenAdminRotateAction(w http.ResponseWriter, r *http.Request, s panel.Session) {
	info, ok := a.screenSession(w, r, s)
	if !ok {
		return
	}
	if info.State != tela.StateActive {
		http.Redirect(w, r, screenAdminBack(info.ID, nil), http.StatusSeeOther)
		return
	}
	job, refusal, err := a.rotateLocalAdmin(r.Context(), info.MachineID, s.Username, "", true)
	if err != nil {
		a.internalError(w, r, "trocar a senha do administrador local", err)
		return
	}
	var q url.Values
	if refusal != "" {
		q = url.Values{"erro": {refusal}}
	} else {
		a.audit(r, s, "admin_local.trocar", info.MachineID, fmt.Sprintf("job %d, pedida na Tela remota", job))
	}
	http.Redirect(w, r, screenAdminBack(info.ID, q), http.StatusSeeOther)
}

var _ = template.Must(pages.New("tela-senha").Parse(`<!doctype html>
<html lang="pt-BR"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1"><title>Senha do administrador deste computador</title>
{{if .Refresh}}<meta http-equiv="refresh" content="{{.Refresh}};url=/painel/tela/{{.ID}}/senha">{{end}}` + styleLink + `</head>
<body class="tela-senha-corpo">{{if .Over}}<p class="muted">A senha do administrador aparece aqui enquanto a sessão está aberta.</p>
{{else if .Why}}<p class="muted">Senha do administrador indisponível: {{.Why}}.</p>
{{else}}<div class="tela-senha-linha"><span class="tela-senha-conta"><small>Administrador deste computador</small><code>{{.Login}}</code></span>
{{if .Waiting}}<span class="tela-senha-espera" role="status">Trocando a senha no computador… O quadro se atualiza sozinho.</span>
{{else if .None}}<form method="post" action="/painel/tela/{{.ID}}/senha/trocar"><button type="submit">Criar uma senha só deste computador</button></form>
{{else}}{{if .Password}}<code class="tela-senha-valor">{{.Password}}</code><a class="btn" href="/painel/tela/{{.ID}}/senha">Esconder</a>
{{else}}<form method="post" action="/painel/tela/{{.ID}}/senha/exibir"><button class="tela-senha-coberta" type="submit" aria-label="Exibir a senha do administrador (fica registrado quem pediu)"><span aria-hidden="true">Xk4m-Rw7p-Hn2t-Vb9c</span><b>Clique para exibir</b></button></form>{{end}}
{{if .Control}}<form method="post" action="/painel/tela/{{.ID}}/senha/digitar"><button class="sec" type="submit" title="Clique antes no campo da senha, na tela da máquina">Digitar na máquina</button></form>{{end}}
{{if .Rotate}}<form method="post" action="/painel/tela/{{.ID}}/senha/trocar"><button class="sec" type="submit">Trocar já</button></form>{{end}}{{end}}</div>
{{if .Error}}<p class="tela-senha-erro" role="alert">{{.Error}}.</p>{{end}}
{{if .Waiting}}{{else if .None}}<p>{{if .Failed}}A última tentativa falhou: {{.Failed}}. {{end}}Ainda não há senha guardada. Ao criar, a senha de hoje desta conta deixa de valer: confira antes se algum serviço a usa.</p>
{{else}}{{if .Typed}}<p class="tela-senha-ok" role="status"><b>Digitada onde está o cursor.</b> Se nada apareceu, clique no campo da senha, na imagem, e repita.</p>{{end}}
{{if .Off}}<p class="tela-senha-erro">Esta conta está desligada no computador: a senha não entra enquanto ela não for ligada.</p>{{end}}
{{if .Unsure}}<p class="tela-senha-erro">A última troca não foi confirmada pelo computador: se esta senha não entrar, troque-a{{if not .Rotate}} na aba Segurança do computador{{end}}.</p>{{end}}
<p>{{if .Overdue}}A senha já foi vista e será trocada assim que o computador responder.{{else if .Rotate}}Registrado na auditoria. Esta senha será trocada às <b>{{.Rotate}}</b>.{{else}}Ao exibir ou digitar, fica registrado quem pediu, e a senha é trocada sozinha {{.Minutes}} minutos depois.{{end}}{{if .Password}} Os hífens fazem parte dela.{{end}}</p>{{end}}{{end}}</body></html>`))

const screenAdminCSS = `
.tela-senha{display:block;width:100%;height:8rem;margin:.6rem 0;border:1px solid var(--borda);border-radius:var(--raio);background:#fff}
.tela-senha-corpo{margin:0;padding:.6rem .9rem;background:#fff;color:var(--texto);font-size:.9rem}.tela-senha-corpo p{margin:.45rem 0 0;color:#4f5a6b;font-size:.85rem}
.tela-senha-corpo p.tela-senha-erro{color:#ae283d}.tela-senha-corpo p.tela-senha-ok{color:#1f6b47}
.tela-senha-linha{display:flex;gap:.6rem 1rem;align-items:center;flex-wrap:wrap}.tela-senha-linha form{margin:0}
.tela-senha-conta small{display:block;color:#5b6472;font-size:.78rem}.tela-senha-conta code{user-select:all}
.tela-senha-valor{padding:.45rem .8rem;border:1px dashed #22754e;border-radius:8px;background:#eaf6f0;color:#14492f;font-size:1.1rem;letter-spacing:.04em;user-select:all}
.tela-senha-corpo button.tela-senha-coberta{position:relative;padding:.45rem .8rem;border:1px dashed #9aa7ba;border-radius:8px;background:#f1f4f9;color:#33415c;font-family:ui-monospace,Consolas,monospace;font-size:1.1rem;letter-spacing:.04em;overflow:hidden}
.tela-senha-coberta span{filter:blur(6px);user-select:none}
.tela-senha-coberta b{position:absolute;inset:0;display:grid;place-items:center;font:600 .85rem system-ui,sans-serif;letter-spacing:0;color:#1d2b45}
@media (max-width:50rem){.tela-senha{height:13rem}}
`
