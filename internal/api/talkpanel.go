package api

import (
	"context"
	"errors"
	"fmt"
	"hash/crc32"
	"html/template"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/tasantiago/patchd/internal/panel"
	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/store"
	"github.com/tasantiago/patchd/internal/tela"
)

// A conversa com quem está no computador (docs/conversa.md), no painel: o cartão na página do computador e a página da conversa. Sem JavaScript: as mensagens
// são uma página dentro da página, que o servidor segura até haver novidade.

// talksPerHour: as conversas que um técnico abre numa hora. Cada uma abre uma página na tela de alguém.
const talksPerHour = 30

// canTalk: o agente deste computador leva a conversa à Central.
func (a *api) canTalk(ctx context.Context, id string) (bool, error) {
	caps, err := a.store.MachineCapabilities(ctx, id)
	return slices.Contains(caps, protocol.CapabilityTalk), err
}

// openTalk abre a conversa com a primeira mensagem. target: a conta escolhida, quando há mais de uma. refusal: por que não.
func (a *api) openTalk(ctx context.Context, machineID, by, target, text string) (id int64, refusal string, err error) {
	text = protocol.CleanText(text)
	if err := protocol.CheckTalkText(text); err != nil {
		return 0, "a mensagem: " + err.Error(), nil
	}
	if target != "" && (protocol.SelfServiceUser{Account: target}).Check() != nil {
		return 0, "a conta escolhida não é válida", nil
	}
	able, err := a.canTalk(ctx, machineID)
	if err != nil {
		return 0, "", err
	}
	if !able {
		return 0, "o agente deste computador ainda não tem a conversa (atualize o agente); use o recado na tela", nil
	}
	now := a.now()
	recent, err := a.store.AuditEvents(ctx, store.AuditFilter{Username: by, Action: "conversa.abrir", Since: now.Add(-time.Hour), Limit: talksPerHour})
	if err != nil {
		return 0, "", err
	}
	if len(recent) >= talksPerHour {
		return 0, fmt.Sprintf("você já abriu %d conversas na última hora; espere um pouco", talksPerHour), nil
	}
	if err := a.store.CloseIdleTalks(ctx, now); err != nil {
		return 0, "", err
	}
	id, ok, err := a.store.OpenTalk(ctx, store.Talk{MachineID: machineID, OpenedBy: by, OpenedAt: now, Target: target}, text)
	switch {
	case errors.Is(err, store.ErrTalkOpen):
		return 0, "já há uma conversa aberta neste computador", nil
	case err != nil:
		return 0, "", err
	case !ok:
		return 0, "o computador foi aposentado ou não existe mais", nil
	}
	return id, "", nil
}

const (
	// talkHold: quanto o servidor segura a lista de mensagens sem novidade; e de quanto em quanto confere.
	talkHold  = 20 * time.Second
	talkCheck = time.Second
	// talkRestart: com o servidor reiniciando, em quantos segundos a lista de mensagens volta a perguntar.
	talkRestart = 15
	// talkSlow: sem a página aberta depois disto, a chamada não chegou a ninguém.
	talkSlow = time.Minute
	// talkAway: a página aberta pergunta a cada poucos segundos; sem perguntar há mais que isto, foi fechada.
	talkAway = 45 * time.Second
	// talkCalling: o técnico chamou a atenção há menos que isto; talkBusyFor: por quanto vale o aviso da apresentação, com a conversa já aberta.
	talkCalling = 30 * time.Second
	talkBusyFor = time.Minute
	// talkHistory: as conversas anteriores que a página do computador mostra.
	talkHistory = 5
)

// talkPerson: com quem é a conversa.
func talkPerson(t store.Talk) string {
	switch {
	case t.Account != "" && t.DisplayName != "":
		return t.DisplayName + " (" + t.Account + ")"
	case t.Account != "":
		return t.Account
	}
	return t.Target
}

func talkOutcome(t store.Talk) string {
	switch t.Outcome {
	case store.TalkSolved:
		return "resolvida sem acessar"
	case store.TalkToAccess:
		return "seguiu para o acesso remoto"
	case store.TalkByPerson:
		return "encerrada pela pessoa"
	case store.TalkIdled:
		return "encerrada por falta de mensagens"
	case store.TalkClosed:
		return "encerrada por " + t.ClosedBy
	}
	return "aberta"
}

// talkStatus: o que se sabe do outro lado, para o técnico. class: "", "ok" ou "atencao".
func (a *api) talkStatus(t store.Talk) (text, class string) {
	now, who := a.now(), talkPerson(t)
	unanswered := t.NudgedAt != nil && (t.NoticedAt == nil || t.NoticedAt.Before(*t.NudgedAt))
	there := !a.channelOn() || a.channel.Present(t.MachineID)
	switch {
	case !t.Open():
		return "Conversa " + talkOutcome(t) + ".", ""
	case t.SeenAt != nil && t.BusyAt != nil && now.Sub(*t.BusyAt) < talkBusyFor:
		return who + " está com uma apresentação em tela cheia: a conversa não aparece por cima dela.", "atencao"
	case t.SeenAt != nil && unanswered && now.Sub(*t.NudgedAt) < talkCalling:
		return "Chamando a atenção de " + who + "…", ""
	case t.SeenAt != nil && t.PersonAt != nil && now.Sub(*t.PersonAt) > talkAway:
		return who + " não está com a conversa à mostra agora. Uma mensagem nova avisa de novo.", "atencao"
	case t.SeenAt != nil && unanswered:
		return "Sem sinal de " + who + " desde que você chamou a atenção: pode não estar na mesa.", "atencao"
	case t.PersonLines > 0:
		return "Conversando com " + who + ".", "ok"
	case t.SeenAt != nil && t.NoticedAt != nil:
		return who + " viu a conversa. Ainda sem resposta.", "ok"
	case t.SeenAt != nil:
		return "Na tela de " + who + ". Ainda sem resposta.", "ok"
	case t.BusyAt != nil:
		return who + " está com uma apresentação em tela cheia: a conversa abre quando ela terminar.", "atencao"
	case !there:
		return "O computador não responde agora. Se ele ligar na próxima meia hora, a conversa aparece.", "atencao"
	case now.Sub(t.OpenedAt) > talkSlow:
		return "Ainda não apareceu para ninguém: pode não haver ninguém com a sessão aberta, ou a Central estar fechada. O recado na tela não depende dela.", "atencao"
	}
	if who != "" {
		return "Chamando " + who + "…", ""
	}
	return "Chamando quem está no computador…", ""
}

// --- O cartão na página do computador --------------------------------------------------

type talkCard struct {
	MachineID, Error string
	Why              string // por que não dá para conversar
	Open             *talkRow
	People           []userRow // com a sessão ativa
	Max              int
	Past             []talkRow
}

type talkRow struct {
	Href, By, Person, When, Outcome string
	Mine                            bool
}

func (a *api) talkRow(t store.Talk, username string) talkRow {
	return talkRow{Href: fmt.Sprintf("/painel/conversas/%d", t.ID), By: t.OpenedBy, Person: dash(talkPerson(t)), When: a.stamp(t.OpenedAt), Outcome: talkOutcome(t),
		Mine: t.OpenedBy == username}
}

func (a *api) talkCard(r *http.Request, id string, host hostView, support bool) (*talkCard, error) {
	if !support {
		return nil, nil
	}
	s, _ := SessionFrom(r.Context())
	v := &talkCard{MachineID: id, Max: protocol.MaxTalkText}
	if r.URL.Query().Has("conversa-erro") {
		v.Error = "A conversa não foi aberta: " + shortError(r.URL.Query().Get("conversa-erro"), 200) + "."
	}
	l, err := a.store.Talks(r.Context(), store.TalkFilter{MachineID: id, Limit: talkHistory + 1})
	if err != nil {
		return nil, err
	}
	for _, t := range l {
		if row := a.talkRow(t, s.Username); t.Open() && !a.idleTalk(t) {
			v.Open = &row
		} else if len(v.Past) < talkHistory {
			if t.Open() {
				row.Outcome = "encerrada por falta de mensagens"
			}
			v.Past = append(v.Past, row)
		}
	}
	able, err := a.canTalk(r.Context(), id)
	if err != nil {
		return nil, err
	}
	if !able {
		v.Why = "o agente deste computador ainda não tem a conversa"
	}
	for _, u := range host.Users {
		if u.Active {
			v.People = append(v.People, u)
		}
	}
	return v, nil
}

func talkBack(id, problem string) string {
	return machinePath(id) + "?" + url.Values{"conversa-erro": {problem}}.Encode() + "#conversa"
}

// talkOpenAction: POST /painel/maquinas/{id}/conversa (mensagem, conta).
func (a *api) talkOpenAction(w http.ResponseWriter, r *http.Request, s panel.Session) {
	id := r.PathValue("id")
	if !machineIDPattern.MatchString(id) {
		http.NotFound(w, r)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 16<<10)
	if err := r.ParseForm(); err != nil {
		http.Error(w, "formulário inválido", http.StatusBadRequest)
		return
	}
	target := r.PostFormValue("conta")
	talk, refusal, err := a.openTalk(r.Context(), id, s.Username, target, r.PostFormValue("mensagem"))
	if err != nil {
		a.internalError(w, r, "abrir a conversa", err)
		return
	}
	if refusal != "" {
		http.Redirect(w, r, talkBack(id, refusal), http.StatusSeeOther)
		return
	}
	if target == "" {
		target = "quem está na tela"
	}
	a.logger.Info("conversa aberta", "conversa", talk, "machine_id", id, "username", s.Username, "request_id", RequestID(r.Context()))
	a.audit(r, s, "conversa.abrir", id, fmt.Sprintf("conversa %d · com %s", talk, target))
	http.Redirect(w, r, fmt.Sprintf("/painel/conversas/%d", talk), http.StatusSeeOther)
}

// --- A página da conversa --------------------------------------------------------------

type talkPageView struct {
	pageBase
	talkRow
	ID              int64
	MachineID, Name string
	Error           string
	Open            bool
	Accessed        bool
	Max             int
	Screen          *screenCard
}

type talkLineRow struct {
	Class, Who, When, Text string
}

type talkLinesView struct {
	ID            int64
	Status, Class string
	Rows          []talkLineRow
	Next          string // a marca do que esta página mostra; vazia: acabou, não se renova mais
	Wait          int    // em quantos segundos a página se renova
}

// panelTalk lê a conversa do caminho.
func (a *api) panelTalk(w http.ResponseWriter, r *http.Request) (t store.Talk, lines []protocol.TalkLine, ok bool) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		http.NotFound(w, r)
		return t, nil, false
	}
	t, lines, ok, err = a.readTalk(r.Context(), id)
	if err != nil {
		a.internalError(w, r, "ler a conversa", err)
		return t, nil, false
	}
	if !ok {
		http.NotFound(w, r)
		return t, nil, false
	}
	if err := a.accessedNow(r.Context(), &t); err != nil {
		a.internalError(w, r, "anotar o acesso na conversa", err)
		return t, nil, false
	}
	return t, lines, true
}

// accessedNow: com a tela aberta agora, a conversa já seguiu para o acesso, sem esperar o fim dele.
func (a *api) accessedNow(ctx context.Context, t *store.Talk) error {
	if a.screen == nil || t.AccessAt != nil {
		return nil
	}
	for _, i := range a.screen.Open() {
		if i.Talk == t.ID && !i.Started.IsZero() {
			t.AccessAt = &i.Started
			return a.store.TalkAccessed(ctx, t.ID, i.Started)
		}
	}
	return nil
}

// talkPage: GET /painel/conversas/{id}.
func (a *api) talkPage(w http.ResponseWriter, r *http.Request, s panel.Session) {
	t, _, ok := a.panelTalk(w, r)
	if !ok {
		return
	}
	name := t.Hostname
	if name == "" {
		name = short(t.MachineID)
	}
	v := talkPageView{pageBase: a.baseFor(r.Context(), s, "Conversa · "+name, "inventario"), talkRow: a.talkRow(t, s.Username), ID: t.ID, MachineID: t.MachineID, Name: name,
		Open: t.Open(), Accessed: t.AccessAt != nil, Max: protocol.MaxTalkText}
	if v.Open && v.Mine {
		inv, _, err := a.store.LatestInventory(r.Context(), t.MachineID)
		if err != nil {
			a.internalError(w, r, "ler a máquina", err)
			return
		}
		if v.Screen, err = a.screenView(r, t.MachineID, inv.OS.Name, v.Admin); err != nil {
			a.internalError(w, r, "ler a tela remota", err)
			return
		}
		if v.Screen != nil {
			v.Screen.Talk = t.ID
		}
	}
	if q := r.URL.Query().Get("erro"); q != "" {
		v.Error = "A mensagem não foi enviada: " + shortError(q, 200) + "."
	}
	if r.URL.Query().Has("espere") {
		v.Error = fmt.Sprintf("A atenção da pessoa já foi chamada há pouco. Espere %d segundos entre uma vez e outra.", int(store.TalkNudgeEvery.Seconds()))
	}
	a.renderFraming(w, r, "conversa", v)
}

// renderFraming: a página que mostra uma lista de mensagens dentro dela.
func (a *api) renderFraming(w http.ResponseWriter, r *http.Request, name string, data any) {
	a.renderWith(w, r, http.StatusOK, name, data, func(h http.Header) {
		h.Set("Content-Security-Policy", h.Get("Content-Security-Policy")+"; frame-src 'self'")
	})
}

func (a *api) talkLines(t store.Talk, lines []protocol.TalkLine) talkLinesView {
	v := talkLinesView{ID: t.ID, Wait: 1}
	v.Status, v.Class = a.talkStatus(t)
	last := int64(0)
	for _, l := range lines {
		row := talkLineRow{When: a.clock(l.At), Text: l.Text, Who: l.By}
		switch last = l.ID; l.From {
		case protocol.TalkIT:
			row.Class = "eu"
		case protocol.TalkNote:
			row.Class, row.Who = "aviso-papo", ""
		case protocol.TalkPerson:
			if t.DisplayName != "" {
				row.Who = t.DisplayName
			}
		}
		v.Rows = append(v.Rows, row)
	}
	if t.Open() {
		v.Next = fmt.Sprintf("%d-%08x", last, crc32.ChecksumIEEE([]byte(v.Status)))
	}
	return v
}

// talkLinesPage: GET /painel/conversas/{id}/mensagens?visto=. Com a mesma marca do que a página já mostra, espera até haver novidade.
func (a *api) talkLinesPage(w http.ResponseWriter, r *http.Request, s panel.Session) {
	seen, until := r.URL.Query().Get("visto"), time.Now().Add(talkHold)
	for {
		t, lines, ok := a.panelTalk(w, r)
		if !ok {
			return
		}
		v := a.talkLines(t, lines)
		stopping := false
		select {
		case <-a.stopping():
			stopping, v.Wait = true, talkRestart
		default:
		}
		if v.Next == "" || v.Next != seen || stopping || !time.Now().Before(until) {
			a.renderWith(w, r, http.StatusOK, "conversa-mensagens", v, func(h http.Header) {
				h.Set("X-Frame-Options", "SAMEORIGIN")
				h.Set("Content-Security-Policy", strings.Replace(h.Get("Content-Security-Policy"), "frame-ancestors 'none'", "frame-ancestors 'self'", 1))
			})
			return
		}
		select {
		case <-r.Context().Done():
			return
		case <-a.stopping():
		case <-time.After(talkCheck):
		}
	}
}

// talkForm lê o formulário e a conversa do caminho.
func (a *api) talkForm(w http.ResponseWriter, r *http.Request) (store.Talk, bool) {
	r.Body = http.MaxBytesReader(w, r.Body, 16<<10)
	if err := r.ParseForm(); err != nil {
		http.Error(w, "formulário inválido", http.StatusBadRequest)
		return store.Talk{}, false
	}
	t, _, ok := a.panelTalk(w, r)
	return t, ok
}

func talkProblem(id int64, problem string) string {
	return fmt.Sprintf("/painel/conversas/%d?", id) + url.Values{"erro": {problem}}.Encode()
}

// talkSayAction: POST /painel/conversas/{id}/dizer (mensagem).
func (a *api) talkSayAction(w http.ResponseWriter, r *http.Request, s panel.Session) {
	t, ok := a.talkForm(w, r)
	if !ok {
		return
	}
	text := protocol.CleanText(r.PostFormValue("mensagem"))
	problem := ""
	switch err := protocol.CheckTalkText(text); {
	case t.OpenedBy != s.Username:
		problem = "quem está conversando é " + t.OpenedBy
	case err != nil:
		problem = err.Error()
	default:
		said, err := a.store.SayTalk(r.Context(), t.ID, protocol.TalkLine{At: a.now(), From: protocol.TalkIT, By: s.Username, Text: text})
		if err != nil {
			a.internalError(w, r, "guardar a mensagem da conversa", err)
			return
		}
		if !said {
			problem = "a conversa já acabou, ou tem mensagens demais"
		}
	}
	if problem != "" {
		http.Redirect(w, r, talkProblem(t.ID, problem), http.StatusSeeOther)
		return
	}
	http.Redirect(w, r, fmt.Sprintf("/painel/conversas/%d", t.ID), http.StatusSeeOther)
}

// talkNudgeAction: POST /painel/conversas/{id}/chamar. A Central da pessoa toca e acende a moldura em todos os monitores (no Windows), ou reabre a página.
func (a *api) talkNudgeAction(w http.ResponseWriter, r *http.Request, s panel.Session) {
	t, ok := a.talkForm(w, r)
	if !ok {
		return
	}
	back := fmt.Sprintf("/painel/conversas/%d", t.ID)
	if t.OpenedBy != s.Username {
		http.Redirect(w, r, talkProblem(t.ID, "quem está conversando é "+t.OpenedBy), http.StatusSeeOther)
		return
	}
	done, err := a.store.NudgeTalk(r.Context(), t.ID, a.now())
	if err != nil {
		a.internalError(w, r, "chamar a atenção na conversa", err)
		return
	}
	if done {
		a.audit(r, s, "conversa.chamar", t.MachineID, fmt.Sprintf("conversa %d · com %s", t.ID, dash(talkPerson(t))))
	} else if t.Open() {
		back += "?espere=1"
	}
	http.Redirect(w, r, back, http.StatusSeeOther)
}

// talkEndAction: POST /painel/conversas/{id}/encerrar (como). Qualquer pessoa do atendimento encerra: quem abriu pode ter saído.
func (a *api) talkEndAction(w http.ResponseWriter, r *http.Request, s panel.Session) {
	t, ok := a.talkForm(w, r)
	if !ok {
		return
	}
	how := store.TalkClosed
	if r.PostFormValue("como") == store.TalkSolved {
		how = store.TalkSolved
	}
	if err := a.endTalk(r, s, t, how); err != nil {
		a.internalError(w, r, "encerrar a conversa", err)
		return
	}
	http.Redirect(w, r, fmt.Sprintf("/painel/conversas/%d", t.ID), http.StatusSeeOther)
}

// screenTalk: a conversa em que a Tela remota foi pedida (conversa). asked falso: não foi numa conversa aberta desta pessoa com este computador.
func (a *api) screenTalk(r *http.Request, s panel.Session, machineID string) (t store.Talk, asked bool, err error) {
	id, _ := strconv.ParseInt(r.PostFormValue("conversa"), 10, 64)
	if id <= 0 {
		return t, false, nil
	}
	t, _, ok, err := a.readTalk(r.Context(), id)
	if err != nil || !ok || !t.Open() || t.OpenedBy != s.Username || t.MachineID != machineID {
		return store.Talk{}, false, err
	}
	return t, true, nil
}

// noteTalk escreve na conversa o que o servidor fez. A falha não impede o que foi feito.
func (a *api) noteTalk(ctx context.Context, id int64, text string) {
	if _, err := a.store.SayTalk(ctx, id, protocol.TalkLine{At: a.now(), From: protocol.TalkNote, Text: text}); err != nil {
		a.logger.Error("conversa: aviso não gravado", "conversa", id, "error", err)
	}
}

// screenTalkEnded: a sessão da Tela remota pedida na conversa acabou, ou não foi aceita.
func (a *api) screenTalkEnded(ctx context.Context, i tela.Info) {
	text := "O pedido para ver a tela acabou sem abrir."
	switch {
	case !i.Started.IsZero():
		text = "O acesso à tela terminou."
		if err := a.store.TalkAccessed(ctx, i.Talk, i.Started); err != nil {
			a.logger.Error("conversa: acesso não anotado", "conversa", i.Talk, "error", err)
		}
	case i.State == tela.StateRefused:
		text = "O pedido para ver a tela não foi autorizado."
	}
	a.noteTalk(ctx, i.Talk, text)
}

func (a *api) endTalk(r *http.Request, s panel.Session, t store.Talk, how string) error {
	closed, err := a.store.CloseTalk(r.Context(), t.ID, s.Username, how, a.now())
	if err != nil || !closed {
		return err
	}
	if t.Outcome, t.ClosedBy = how, s.Username; t.AccessAt != nil {
		t.Outcome = store.TalkToAccess
	}
	a.audit(r, s, "conversa.encerrar", t.MachineID, fmt.Sprintf("conversa %d · com %s · %s · %d mensagem(ns) da pessoa", t.ID, dash(talkPerson(t)), talkOutcome(t), t.PersonLines))
	return nil
}

var _ = template.Must(pages.New("conversa-cartao").Parse(`{{with .}}<div class="card" id="conversa"><div class="card-cab"><h2>Conversar com a pessoa</h2><span class="muted">antes de acessar: para resolver por aqui, ou explicar por que precisa ver a tela</span></div>
{{if .Error}}<p class="aviso erro" role="alert">{{.Error}}</p>{{end}}
{{if .Open}}{{if .Open.Mine}}<p class="aviso ok" role="status">Você tem uma conversa aberta aqui. <a class="btn primario" href="{{.Open.Href}}">Ir para a conversa</a></p>
{{else}}<p class="muted">{{.Open.By}} está conversando com {{.Open.Person}} desde {{.Open.When}}. <a href="{{.Open.Href}}">Acompanhar</a></p>{{end}}
{{else if .Why}}<p class="muted">Indisponível: {{.Why}}. Para avisar sem resposta, use o <a href="/painel/maquinas/{{.MachineID}}?aba=diagnostico#recado">recado na tela</a>.</p>
{{else}}<details{{if .Error}} open{{end}}><summary>Começar uma conversa</summary>
<form class="formulario" method="post" action="/painel/maquinas/{{.MachineID}}/conversa">
{{if gt (len .People) 1}}<div class="campo"><label for="cv-conta">Com quem</label><select id="cv-conta" name="conta">{{range .People}}<option value="{{.Account}}">{{or .Name .Account}} · {{.Session}}</option>{{end}}</select></div>
{{else if .People}}{{with index .People 0}}<p class="muted">Na última coleta, com a sessão aberta: <b>{{or .Name .Account}}</b> ({{.Session}}).</p>{{end}}
{{else}}<p class="muted">Na última coleta, não havia ninguém com a sessão aberta. A conversa aparece para quem estiver na tela.</p>{{end}}
<div class="campo"><label for="cv-msg">Primeira mensagem</label><textarea id="cv-msg" name="mensagem" rows="2" maxlength="{{.Max}}" required placeholder="Ex.: Bom dia! Sou da TI e recebi o chamado 1234, da impressora. Posso ajudar por aqui?"></textarea></div>
<div class="acoes"><button type="submit">Abrir a conversa</button> <span class="muted">A página abre na tela da pessoa, com o seu usuário.</span></div></form></details>{{end}}
{{if .Past}}<details><summary>Conversas dos últimos 30 dias</summary><ul>{{range .Past}}<li><a href="{{.Href}}">{{.When}}</a> · {{.By}} com {{.Person}} <span class="muted">· {{.Outcome}}</span></li>{{end}}</ul></details>{{end}}
</div>{{end}}`))

var _ = template.Must(pages.New("conversa").Parse(`{{template "topo" .}}
<p><a href="/painel/maquinas/{{.MachineID}}#conversa">← {{.Name}}</a></p>
<h1>Conversa <span class="muted">· {{.Name}}</span></h1>
<p class="muted">Aberta por {{.By}} em {{.When}}. A pessoa vê o usuário de quem escreve e pode encerrar. O texto fica guardado por 30 dias.</p>
{{if .Error}}<p class="aviso erro" role="alert">{{.Error}}</p>{{end}}
<iframe class="papo-quadro" src="/painel/conversas/{{.ID}}/mensagens" title="Mensagens da conversa"></iframe>
{{if .Open}}{{if .Mine}}<form class="papo-escreve" method="post" action="/painel/conversas/{{.ID}}/dizer"><label class="sr" for="cv-dizer">Mensagem</label><input id="cv-dizer" name="mensagem" maxlength="{{.Max}}" required autocomplete="off" autofocus placeholder="Escreva e aperte Enter"><button type="submit">Enviar</button> <a href="/painel/conversas/{{.ID}}">Atualizar</a></form>
{{else}}<p class="muted">Só {{.By}} escreve nesta conversa.</p>{{end}}
<div class="papo-fim">{{if .Mine}}<form method="post" action="/painel/conversas/{{.ID}}/chamar"><button class="sec" type="submit" title="Toca, e acende a borda de todos os monitores da pessoa">Chamar a atenção</button></form>{{end}}
{{if not .Accessed}}<form method="post" action="/painel/conversas/{{.ID}}/encerrar"><input type="hidden" name="como" value="resolvida"><button type="submit">Resolvido sem acessar</button></form>{{end}}
<form method="post" action="/painel/conversas/{{.ID}}/encerrar"><button class="sec" type="submit">Terminar a conversa</button></form></div>
{{template "tela-remota" .Screen}}
{{else}}<p><a class="btn" href="/painel/maquinas/{{.MachineID}}#conversa">Voltar ao computador</a></p>{{end}}
{{template "fim"}}`))

var _ = template.Must(pages.New("conversa-mensagens").Parse(`<!doctype html>
<html lang="pt-BR"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1"><title>Mensagens da conversa</title>
{{if .Next}}<meta http-equiv="refresh" content="{{.Wait}};url=/painel/conversas/{{.ID}}/mensagens?visto={{.Next}}">{{end}}` + styleLink + `</head>
<body class="papo-corpo"><p class="papo-estado{{if .Class}} {{.Class}}{{end}}" role="status">{{.Status}}</p>
<div class="papo-rolo"><ul class="papo" aria-live="polite">{{range .Rows}}<li{{if .Class}} class="{{.Class}}"{{end}}>{{.Text}}<small>{{if .Who}}{{.Who}} · {{end}}{{.When}}</small></li>{{end}}</ul></div></body></html>`))
