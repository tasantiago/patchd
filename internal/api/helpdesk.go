package api

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"html/template"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/tasantiago/patchd/internal/diagnose"
	"github.com/tasantiago/patchd/internal/helpdesk"
	"github.com/tasantiago/patchd/internal/panel"
	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/selfservice"
	"github.com/tasantiago/patchd/internal/store"
	"github.com/tasantiago/patchd/internal/texto"
)

// Pedidos de ajuda (docs/pedir-ajuda.md). Quem usa o computador pede pela Central; o pedido chega
// com a máquina, a pessoa, o lugar e, se ligado, o diagnóstico feito na hora. A TI atende pela
// fila do painel ou pelo robô, com as regras de internal/helpdesk. Vem desligado: só faz sentido
// com alguém atendendo.

const (
	HelpKey     = "PATCHD_AJUDA"       // o interruptor (Configuração › Parâmetros)
	HelpNoteKey = "PATCHD_AJUDA_AVISO" // o texto fixo da Central ("urgente? ligue no ramal ...")

	HelpOff    = "0"
	HelpOn     = "1"               // com o diagnóstico automático
	HelpNoDiag = "sem-diagnostico" // sem ele

	helpPerPage    = 50
	helpStatsDays  = 30
	helpDiagWindow = 24 * time.Hour // o diagnóstico que ainda fala do pedido
)

func (a *api) helpMode() string {
	if a.params == nil {
		return HelpOff
	}
	return a.params.Value(HelpKey)
}

func (a *api) helpOn() bool { m := a.helpMode(); return m == HelpOn || m == HelpNoDiag }

// --- Do lado de quem usa o computador ----------------------------------------------------

// helpScope: os pedidos "da pessoa" (o mesmo critério das sugestões: a conta sem domínio só vale
// na própria máquina).
func helpScope(machineID, account string, open bool, limit int) store.HelpFilter {
	f := store.HelpFilter{Account: account, Open: open, Limit: limit}
	if !strings.Contains(account, `\`) {
		f.MachineID = machineID
	}
	return f
}

// helpCatalog: a aba Ajuda da Central (nil: desligado).
func (a *api) helpCatalog(ctx context.Context, machineID, account string) (*protocol.SelfServiceHelpState, error) {
	if !a.helpOn() {
		return nil, nil
	}
	list, err := a.store.HelpTickets(ctx, helpScope(machineID, account, false, protocol.MaxHelpShown))
	if err != nil {
		return nil, err
	}
	out := &protocol.SelfServiceHelpState{Note: strings.TrimSpace(a.params.Value(HelpNoteKey))}
	ids := make([]int64, len(list))
	for i, t := range list {
		ids[i] = t.ID
	}
	evs, err := a.store.HelpEvents(ctx, ids)
	if err != nil {
		return nil, err
	}
	reply, talk := map[int64]string{}, map[int64][]protocol.SelfServiceHelpLine{}
	for _, e := range evs {
		if !e.Public || e.Text == "" {
			continue
		}
		l := protocol.SelfServiceHelpLine{At: e.At, Text: e.Text}
		if !helpdesk.FromUser(e.Kind) {
			l.By, reply[e.TicketID] = e.By, e.Text
		}
		talk[e.TicketID] = append(talk[e.TicketID], l)
	}
	for _, t := range list {
		v := protocol.SelfServiceHelpView{ID: t.ID, Category: t.Category, Text: t.Text, State: t.State, By: t.Assigned,
			Reply: reply[t.ID], CreatedAt: t.CreatedAt, UpdatedAt: t.UpdatedAt, ClosedAt: t.ClosedAt}
		if v.CanReply = helpdesk.UserCanAnswer(t, a.now()); v.CanReply {
			l, most := talk[t.ID], protocol.MaxHelpTalk
			if !protocol.HelpOpen(t.State) {
				most = 2 // no encerrado basta a solução (a loja toda tem limite de tamanho)
			}
			v.Talk = l[max(0, len(l)-most):]
		}
		v.CanPhoto = a.helpPhotoOn() && protocol.HelpOpen(t.State)
		v.CanRate = helpdesk.CanRate(t, a.now())
		out.Tickets = append(out.Tickets, v)
	}
	return out, nil
}

func helpRefused(msg string) protocol.SelfServiceResponse {
	return protocol.SelfServiceResponse{Status: protocol.SelfServiceRefused, Message: msg}
}

// selfServiceHelp: POST /api/v1/agent/selfservice/help, o pedido novo.
func (a *api) selfServiceHelp(w http.ResponseWriter, r *http.Request, id string) {
	var h protocol.SelfServiceHelp
	if !decodeJSON(w, r, &h) {
		return
	}
	h.Clean()
	if err := h.Check(); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_help", err.Error())
		return
	}
	ctx := r.Context()
	if !a.helpOn() {
		writeJSON(w, http.StatusOK, helpRefused("A equipe de TI não recebe pedidos de ajuda por aqui."))
		return
	}
	// Um por vez, da conferência à gravação: com o clique duplo, os dois passariam pela conferência.
	a.helpNew.Lock()
	unlock := sync.OnceFunc(a.helpNew.Unlock)
	defer unlock()
	mine, err := a.store.HelpTickets(ctx, helpScope(id, h.Account, true, protocol.MaxOpenHelp))
	var here []helpdesk.Ticket
	if err == nil {
		here, err = a.store.HelpTickets(ctx, store.HelpFilter{MachineID: id, Open: true, Limit: protocol.MaxOpenHelpPerMachine})
	}
	if err != nil {
		a.internalError(w, r, "ler os pedidos de ajuda", err)
		return
	}
	switch {
	case slices.ContainsFunc(mine, func(t helpdesk.Ticket) bool { return t.Category == h.Category && t.Text == h.Text }):
		writeJSON(w, http.StatusOK, helpRefused("Você já mandou este pedido. A equipe de TI vai responder aqui."))
		return
	case len(mine) >= protocol.MaxOpenHelp || len(here) >= protocol.MaxOpenHelpPerMachine:
		writeJSON(w, http.StatusOK, helpRefused(fmt.Sprintf("Já há %d pedidos de ajuda abertos. Espere a equipe de TI responder, ou encerre um deles.", max(len(mine), len(here)))))
		return
	}
	person := ""
	if people, err := a.store.UserDisplayNames(ctx); err == nil {
		person = people[store.DisplayNameKey(id, h.Account)]
	}
	n, err := a.store.CreateHelpTicket(ctx, helpdesk.Ticket{MachineID: id, Account: h.Account, Person: person, Category: h.Category, Text: h.Text, Contact: h.Contact,
		CreatedAt: a.now()})
	unlock()
	if err != nil {
		a.internalError(w, r, "guardar o pedido de ajuda", err)
		return
	}
	a.logger.Info("pedido de ajuda", "pedido", n, "machine_id", id, "assunto", h.Category, "request_id", RequestID(ctx))
	a.auditAs(r, h.Account, "autoatendimento", "ajuda.pedir", id, fmt.Sprintf("pedido %d · %s", n, protocol.HelpCategoryLabel(h.Category)))
	a.chromeStale()
	if a.helpMode() == HelpOn { // o diagnóstico já vai pronto; sem ele, o pedido vale igual
		if rec, _, refusal, err := a.requestDiagnosis(ctx, id, fmt.Sprintf("pedido de ajuda nº %d", n)); err != nil {
			a.logger.Warn("pedido de ajuda: diagnóstico não pedido", "pedido", n, "error", err)
		} else if refusal == "" && rec.ID > 0 {
			a.logger.Info("job criado pelo pedido de ajuda", "job_id", rec.ID, "machine_id", id, "type", rec.Type, "pedido", n)
		}
	}
	a.tgKickResults()
	msg := fmt.Sprintf("Pedido nº %d enviado à equipe de TI. A resposta aparece aqui, e o ícone perto do relógio avisa.", n)
	if h.Category == helpdesk.Suspicious {
		msg = fmt.Sprintf("Pedido nº %d enviado à equipe de TI, na frente dos outros. Enquanto isso: não clique em mais nada, não digite sua senha e não desligue o computador.", n)
	}
	writeJSON(w, http.StatusOK, protocol.SelfServiceResponse{Status: protocol.SelfServiceHelpOpened, HelpID: n, Message: msg})
}

// selfServiceHelpClose: POST /api/v1/agent/selfservice/help/close, "já resolveu".
func (a *api) selfServiceHelpClose(w http.ResponseWriter, r *http.Request, id string) {
	var c protocol.SelfServiceHelpClose
	if !decodeJSON(w, r, &c) {
		return
	}
	if err := c.SelfServiceUser.Check(); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_user", err.Error())
		return
	}
	t, _, ok := a.ownHelp(w, r, id, c.ID, c.Account)
	if !ok {
		return
	}
	if c.Rating != "" {
		a.helpRated(w, r, id, t, c)
		return
	}
	n, ev, err := helpdesk.CancelByUser(t, a.now())
	if err != nil {
		writeJSON(w, http.StatusOK, helpRefused("Este pedido já foi encerrado."))
		return
	}
	if err := a.store.SaveHelpTicket(r.Context(), n, ev); errors.Is(err, helpdesk.ErrConflict) {
		writeJSON(w, http.StatusOK, helpRefused("O pedido acabou de mudar: confira e tente de novo."))
		return
	} else if err != nil {
		a.internalError(w, r, "encerrar o pedido de ajuda", err)
		return
	}
	a.auditAs(r, c.Account, "autoatendimento", "ajuda.encerrar", id, fmt.Sprintf("pedido %d", t.ID))
	a.chromeStale()
	writeJSON(w, http.StatusOK, protocol.SelfServiceResponse{Status: protocol.SelfServiceHelpCancelled, HelpID: t.ID, Message: fmt.Sprintf("Pedido nº %d encerrado. Obrigado por avisar.", t.ID)})
}

// helpRated guarda o que a pessoa achou do atendimento.
func (a *api) helpRated(w http.ResponseWriter, r *http.Request, machineID string, t helpdesk.Ticket, c protocol.SelfServiceHelpClose) {
	n, ev, err := helpdesk.RateByUser(t, c.Rating, c.Text, a.now())
	if err != nil {
		msg := err.Error()
		writeJSON(w, http.StatusOK, helpRefused(strings.ToUpper(msg[:1])+msg[1:]+"."))
		return
	}
	if err := a.store.SaveHelpTicket(r.Context(), n, ev); errors.Is(err, helpdesk.ErrConflict) {
		writeJSON(w, http.StatusOK, helpRefused("O pedido acabou de mudar: confira e tente de novo."))
		return
	} else if err != nil {
		a.internalError(w, r, "guardar a avaliação do atendimento", err)
		return
	}
	a.auditAs(r, c.Account, "autoatendimento", "ajuda.avaliar", machineID, fmt.Sprintf("pedido %d: %s", t.ID, c.Rating))
	msg := "Obrigado! A equipe de TI vai ver a sua avaliação."
	if c.Rating == protocol.HelpBad {
		msg = "Obrigado por dizer. Se o problema continua, use “Não resolveu?” no mesmo pedido, e ele volta para a TI."
	}
	writeJSON(w, http.StatusOK, protocol.SelfServiceResponse{Status: protocol.SelfServiceHelpRated, HelpID: t.ID, Message: msg})
}

// ownHelp lê o pedido, se for da própria pessoa (a conta sem domínio, só o desta máquina). Senão,
// já respondeu.
func (a *api) ownHelp(w http.ResponseWriter, r *http.Request, machineID string, id int64, account string) (helpdesk.Ticket, []helpdesk.Event, bool) {
	t, evs, ok, err := a.store.HelpTicket(r.Context(), id)
	if err != nil {
		a.internalError(w, r, "ler o pedido de ajuda", err)
		return t, nil, false
	}
	if !ok || !strings.EqualFold(t.Account, account) || !strings.Contains(account, `\`) && t.MachineID != machineID {
		writeJSON(w, http.StatusOK, helpRefused("Este pedido não existe."))
		return t, nil, false
	}
	return t, evs, true
}

// selfServiceHelpReply: POST /api/v1/agent/selfservice/help/reply: quem pediu responde, ou diz que
// não resolveu.
func (a *api) selfServiceHelpReply(w http.ResponseWriter, r *http.Request, id string) {
	var c protocol.SelfServiceHelpReply
	if !decodeJSON(w, r, &c) {
		return
	}
	c.Clean()
	if err := c.Check(); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_help", err.Error())
		return
	}
	t, evs, ok := a.ownHelp(w, r, id, c.ID, c.Account)
	if !ok {
		return
	}
	n, ev, err := helpdesk.AnswerByUser(t, c.Text, a.now())
	if err != nil {
		writeJSON(w, http.StatusOK, helpRefused("Não foi enviado: "+err.Error()+"."))
		return
	}
	if !a.helpOn() && ev.Kind == helpdesk.Unsolved {
		writeJSON(w, http.StatusOK, helpRefused("A equipe de TI não recebe mais pedidos de ajuda por aqui."))
		return
	}
	mine, last := 0, ""
	for _, e := range evs {
		if e.Kind == helpdesk.Answer || e.Kind == helpdesk.Unsolved {
			mine, last = mine+1, e.Text
		} else if e.Public {
			last = ""
		}
	}
	switch {
	case last == ev.Text:
		writeJSON(w, http.StatusOK, helpRefused("Esta mensagem já foi enviada."))
		return
	case mine >= protocol.MaxHelpAnswers:
		writeJSON(w, http.StatusOK, helpRefused("Este pedido já tem mensagens demais: fale com a equipe de TI pelo telefone."))
		return
	}
	if err := a.store.SaveHelpTicket(r.Context(), n, ev); errors.Is(err, helpdesk.ErrConflict) {
		writeJSON(w, http.StatusOK, helpRefused("O pedido acabou de mudar: confira e tente de novo."))
		return
	} else if err != nil {
		a.internalError(w, r, "guardar a resposta do pedido de ajuda", err)
		return
	}
	a.logger.Info("pedido de ajuda: a pessoa respondeu", "pedido", t.ID, "machine_id", id, "tipo", ev.Kind, "request_id", RequestID(r.Context()))
	a.auditAs(r, c.Account, "autoatendimento", "ajuda.responder", id, fmt.Sprintf("pedido %d · %s", t.ID, helpdesk.Past(ev.Kind)))
	a.chromeStale()
	a.tgKickResults()
	msg := fmt.Sprintf("Mensagem enviada no pedido nº %d.", t.ID)
	if ev.Kind == helpdesk.Unsolved {
		msg = fmt.Sprintf("O pedido nº %d voltou para a equipe de TI.", t.ID)
	}
	writeJSON(w, http.StatusOK, protocol.SelfServiceResponse{Status: protocol.SelfServiceHelpAnswered, HelpID: t.ID, Message: msg})
}

// --- Do lado da TI -----------------------------------------------------------------------

// helpAct faz a ação de by no pedido, com as regras de internal/helpdesk. refusal: por que não.
func (a *api) helpAct(ctx context.Context, id int64, action, by, text string) (t helpdesk.Ticket, refusal string, err error) {
	t, _, ok, err := a.store.HelpTicket(ctx, id)
	if err != nil {
		return t, "", err
	}
	if !ok {
		return t, "o pedido não existe mais", nil
	}
	n, ev, err := helpdesk.Apply(t, action, by, text, a.now())
	if err != nil {
		return t, err.Error(), nil
	}
	if err := a.store.SaveHelpTicket(ctx, n, ev); errors.Is(err, helpdesk.ErrConflict) {
		return t, err.Error(), nil
	} else if err != nil {
		return t, "", err
	}
	a.chromeStale()
	a.logger.Info("pedido de ajuda: "+action, "pedido", id, "machine_id", t.MachineID, "username", by)
	return n, "", nil
}

func helpAuditText(id int64, action, text string) string {
	s := fmt.Sprintf("pedido %d · %s", id, helpdesk.Past(action))
	if text = strings.Join(strings.Fields(text), " "); text != "" {
		s += " · " + texto.Clip(text, 200)
	}
	return s
}

type helpRow struct {
	ID                                                     int64
	Href, Machine, MachineHref, Person, Account, Place     string
	Category, Text, State, StateLabel, Class, Assigned, By string
	When, Wait                                             string
	N2, Late, Answered                                     bool   // Answered: a pessoa respondeu e espera
	Suspicious                                             bool   // possível golpe ou vírus
	Phone                                                  string // quem da TI abriu, por quem ligou
	MachineID                                              string
	Return                                                 string // o retorno combinado; ReturnDue: chegou a hora
	ReturnDue                                              bool
	Rating                                                 string // 👍 ou 👎; vazio: a pessoa não disse
}

type helpPageView struct {
	pageBase
	On                bool
	Tab, Q            string
	Tabs              []programTab
	Rows              []helpRow
	Shown, Prev, Next string
	Waiting, Doing    int
	Answered          int    // em atendimento, com resposta da pessoa
	Median            string // o tempo até alguém assumir, em 30 dias
	Done              int
	Categories        []helpCount
	Clusters          []clusterView // parecem um problema só
	Notices           int           // avisos valendo
	Outages           []outageView  // lugares sem contato agora
	Repeats           []helpRepeat  // computadores com muitos pedidos
	Pick              bool          // com a caixa de marcar, para responder a vários; PickHref liga e desliga
	PassHref          string        // passar os que estão comigo
	PickHref          string
}

type helpCount struct {
	Label string
	N     int
}

// helpLate: ninguém assumiu em uma hora.
const helpLate = time.Hour

func helpClass(state string) string {
	switch state {
	case protocol.HelpNew:
		return "adiado"
	case protocol.HelpAttending:
		return "entregue"
	case protocol.HelpDone:
		return "concluido"
	}
	return "expirado"
}

func (a *api) helpRowOf(t helpdesk.Ticket, where map[string]equip) helpRow {
	e, ok := where[t.MachineID]
	r := helpRow{ID: t.ID, Href: fmt.Sprintf("/painel/atendimento/%d", t.ID), Machine: "—", Person: cmp.Or(t.Person, t.Account), Account: t.Account,
		Category: protocol.HelpCategoryLabel(t.Category), Text: texto.Clip(strings.Join(strings.Fields(t.Text), " "), 160), State: t.State, StateLabel: helpdesk.StateLabel(t.State),
		Class: helpClass(t.State), Assigned: t.Assigned, When: a.stamp(t.CreatedAt), Wait: ago(a.now().Sub(t.CreatedAt)), N2: t.Level == 2, Suspicious: t.Category == helpdesk.Suspicious, Phone: t.OpenedBy, MachineID: t.MachineID,
		Late: t.State == protocol.HelpNew && a.now().Sub(t.CreatedAt) > helpLate}
	if t.MachineID != "" {
		r.Machine, r.MachineHref = short(t.MachineID), machinePath(t.MachineID)
	}
	if ok {
		r.Machine, r.Place = cmp.Or(e.Name, r.Machine), e.localText()
	}
	r.Rating = map[string]string{protocol.HelpGood: "👍", protocol.HelpBad: "👎"}[t.Rating]
	if t.ReturnAt != nil {
		r.Return, r.ReturnDue = callbackText(*t.ReturnAt, a.now(), a.panelLocation()), helpdesk.Due(t, a.now())
	}
	return r
}

func (a *api) equipByID(ctx context.Context) (map[string]equip, error) {
	all, err := a.fleetEquip(ctx)
	if err != nil {
		return nil, err
	}
	out := make(map[string]equip, len(all))
	for _, e := range all {
		out[e.ID] = e
	}
	return out, nil
}

// helpMedian: o tempo até alguém assumir, dos pedidos que alguém assumiu.
func helpMedian(list []helpdesk.Ticket) (time.Duration, bool) {
	var d []time.Duration
	for _, t := range list {
		if t.AssignedAt != nil && t.OpenedBy == "" { // na ligação, não houve espera
			d = append(d, t.AssignedAt.Sub(t.CreatedAt))
		}
	}
	if len(d) == 0 {
		return 0, false
	}
	slices.Sort(d)
	return d[len(d)/2], true
}

// helpAnswered: em quais dos pedidos abertos a última mensagem é da pessoa.
func (a *api) helpAnswered(ctx context.Context, open []helpdesk.Ticket) (map[int64]bool, error) {
	ids := make([]int64, len(open))
	for i, t := range open {
		ids[i] = t.ID
	}
	evs, err := a.store.HelpEvents(ctx, ids)
	if err != nil {
		return nil, err
	}
	by := map[int64][]helpdesk.Event{}
	for _, e := range evs {
		by[e.TicketID] = append(by[e.TicketID], e)
	}
	out := map[int64]bool{}
	for id, l := range by {
		if helpdesk.Answered(l) {
			out[id] = true
		}
	}
	return out, nil
}

// sortHelp: a fila na ordem de quem espera a TI: algo suspeito sem ninguém, a hora do retorno combinado, os
// outros sem ninguém, com resposta da pessoa, o resto e, no fim, os com retorno para depois; em cada grupo,
// o mais antigo primeiro.
func sortHelp(open []helpdesk.Ticket, answered map[int64]bool, now time.Time) {
	rank := func(t helpdesk.Ticket) int {
		switch {
		case t.State == protocol.HelpNew && t.Category == helpdesk.Suspicious:
			return 0 // possível golpe: cada minuto conta
		case helpdesk.Due(t, now):
			return 1
		case t.State == protocol.HelpNew:
			return 2
		case answered[t.ID]:
			return 3
		case helpdesk.Waits(t, now):
			return 5
		}
		return 4
	}
	slices.SortStableFunc(open, func(x, y helpdesk.Ticket) int {
		return cmp.Or(cmp.Compare(rank(x), rank(y)), x.CreatedAt.Compare(y.CreatedAt))
	})
}

// helpPage: GET /painel/atendimento?ver=abertos|meus|n2|encerrados&q=&pagina=.
func (a *api) helpQueuePage(w http.ResponseWriter, r *http.Request) {
	ctx, q := r.Context(), r.URL.Query()
	v := helpPageView{pageBase: a.base(r, "Pedidos de ajuda", "atendimento"), On: a.helpOn(), Tab: q.Get("ver"), Q: texto.Clip(strings.TrimSpace(q.Get("q")), maxSearchLen)}
	open, err := a.store.HelpTickets(ctx, store.HelpFilter{Open: true, Limit: 1000})
	var recent, closed []helpdesk.Ticket
	if err == nil {
		recent, err = a.store.HelpTickets(ctx, store.HelpFilter{Since: a.now().AddDate(0, 0, -helpStatsDays), Limit: 5000})
	}
	if err == nil && v.Tab == "encerrados" {
		closed, err = a.store.HelpTickets(ctx, store.HelpFilter{Closed: true, Limit: 1000})
	}
	var where map[string]equip
	if err == nil {
		where, err = a.equipByID(ctx)
	}
	if err != nil {
		a.internalError(w, r, "ler os pedidos de ajuda", err)
		return
	}
	answered, err := a.helpAnswered(ctx, open)
	if err != nil {
		a.internalError(w, r, "ler as respostas dos pedidos", err)
		return
	}
	sortHelp(open, answered, a.now())
	mine := func(t helpdesk.Ticket) bool { return strings.EqualFold(t.Assigned, v.Session.Username) }
	nMine, nN2, nReturn := 0, 0, 0
	for _, t := range open {
		if t.State == protocol.HelpNew {
			v.Waiting++
		} else {
			v.Doing++
			if answered[t.ID] {
				v.Answered++
			}
		}
		if mine(t) {
			nMine++
		}
		if t.Level == 2 {
			nN2++
		}
		if t.ReturnAt != nil {
			nReturn++
		}
	}
	list := open
	switch v.Tab {
	case "meus":
		list = slices.DeleteFunc(slices.Clone(open), func(t helpdesk.Ticket) bool { return !mine(t) })
	case "n2":
		list = slices.DeleteFunc(slices.Clone(open), func(t helpdesk.Ticket) bool { return t.Level != 2 })
	case "retornos":
		list = slices.DeleteFunc(slices.Clone(open), func(t helpdesk.Ticket) bool { return t.ReturnAt == nil })
		slices.SortStableFunc(list, func(x, y helpdesk.Ticket) int { return x.ReturnAt.Compare(*y.ReturnAt) })
	case "encerrados":
		list = closed
	default:
		v.Tab = "abertos"
	}
	cats := map[string]int{}
	for _, t := range recent {
		cats[t.Category]++
		if t.State == protocol.HelpDone {
			v.Done++
		}
	}
	for _, c := range protocol.HelpCategories {
		if cats[c.ID] > 0 {
			v.Categories = append(v.Categories, helpCount{c.Label, cats[c.ID]})
		}
	}
	slices.SortStableFunc(v.Categories, func(x, y helpCount) int { return cmp.Compare(y.N, x.N) })
	v.Median = "—"
	if d, ok := helpMedian(recent); ok {
		v.Median = span(d)
	}
	link := func(tab string, page int) string {
		u := url.Values{"ver": {tab}}
		if v.Q != "" {
			u.Set("q", v.Q)
		}
		if page > 1 {
			u.Set("pagina", strconv.Itoa(page))
		}
		return "/painel/atendimento?" + u.Encode()
	}
	for _, t := range []struct {
		id, label string
		n         int
	}{{"abertos", "Abertos", len(open)}, {"meus", "Comigo", nMine}, {"n2", "N2", nN2}, {"retornos", "Retornos", nReturn}, {"encerrados", "Encerrados", -1}} {
		v.Tabs = append(v.Tabs, programTab{Label: t.label, Href: link(t.id, 1), Count: t.n, Active: v.Tab == t.id})
	}
	v.Outages = a.outagesNow("")
	v.Repeats = a.helpRepeats(recent, where)
	v.Clusters = clusterViews(a.helpClusters(recent, where), where)
	if l, err := a.store.ActiveUserNotices(ctx, a.now()); err == nil {
		v.Notices = len(l)
	}
	needle := foldText(v.Q)
	var rows []helpRow
	for _, t := range list {
		row := a.helpRowOf(t, where)
		row.Answered = answered[t.ID]
		if needle != "" && !strings.Contains(foldText(strings.Join([]string{strconv.FormatInt(t.ID, 10), row.Machine, t.Person, t.Account, row.Place, row.Category, t.Text, t.Assigned}, "\n")), needle) {
			continue
		}
		rows = append(rows, row)
	}
	page, pages := pageOf(q.Get("pagina"), len(rows), helpPerPage)
	from, to := (page-1)*helpPerPage, min(page*helpPerPage, len(rows))
	if v.Rows = rows[from:to]; len(rows) > 0 {
		v.Shown = fmt.Sprintf("%d–%d de %d", from+1, to, len(rows))
	}
	if page > 1 {
		v.Prev = link(v.Tab, page-1)
	}
	if page < pages {
		v.Next = link(v.Tab, page+1)
	}
	if v.Pick = v.Support && v.Tab != "encerrados" && q.Get("marcar") != ""; v.Pick {
		v.PickHref = link(v.Tab, page)
	} else if v.Support && v.Tab != "encerrados" && len(rows) > 1 {
		u, _ := url.Parse(link(v.Tab, page))
		p := u.Query()
		p.Set("marcar", "1")
		v.PickHref = u.Path + "?" + p.Encode() + "#lista"
	}
	if v.Tab == "meus" && v.Support && nMine > 0 && !v.Pick {
		var ids []int64
		for _, t := range open {
			if mine(t) {
				ids = append(ids, t.ID)
			}
		}
		if people, err := a.helpColleagues(r.Context(), v.Session.Username); err == nil && len(people) > 0 {
			v.PassHref = batchHref(ids) + "&acao=" + helpdesk.Handover
		}
	}
	if n, _ := strconv.Atoi(q.Get("lote")); n > 0 && n <= maxBatch {
		v.Flash = fmt.Sprintf("Feito em %d pedido(s).", n)
	}
	if v.Tab != "encerrados" && v.Q == "" && !v.Pick { // a página que se atualiza sozinha perderia as marcas
		v.Refresh = 60 // a fila fica aberta na tela de quem atende
	}
	a.render(w, r, http.StatusOK, "atendimento", v)
}

type helpEventRow struct {
	When, By, What, Text string
	Public, User         bool
}

type helpFact struct{ Label, Value string }

type helpTicketView struct {
	pageBase
	T                 helpRow
	Text, Contact     string
	Closed            string
	Events            []helpEventRow
	Actions           []helpActionView
	Facts             []helpFact
	Diag, DiagLevel   string // o resumo do diagnóstico feito para o pedido
	DiagTop           []diagnose.Finding
	DiagWait, DiagOld bool
	Others            []helpRow // outros pedidos desta máquina
	Notes             string
	MaxText           int
	Guide             helpGuideView
	Canned            []helpdesk.Canned
	Draft             string          // a resposta pronta escolhida
	Outages           []outageView    // o lugar do computador está sem contato
	Lessons           []helpLessonRow // como parecidos foram resolvidos
	Guides            []ticketGuide   // os guias que combinam com o pedido
	Photos            []helpPhotoRow  // as fotos da tela que a pessoa mandou
	Back              callbackView    // o retorno combinado
	TempAdmin         tempAdminView   // docs/admin-temporario.md
	Before            []beforeRow     // o que mudou no computador pouco antes
	Colleagues        []string        // a quem dá para passar o pedido
}

type helpActionView struct {
	ID, Label string
	Text      bool // tem caixa de texto
	Must      bool
}

// helpDiagnosis: o diagnóstico mais novo feito para (ou depois de) o pedido.
func (a *api) helpDiagnosis(ctx context.Context, t helpdesk.Ticket) (summary, level string, top []diagnose.Finding, err error) {
	if t.MachineID == "" {
		return "", "", nil, nil
	}
	list, err := a.store.Diagnostics(ctx, t.MachineID)
	if err != nil {
		return "", "", nil, err
	}
	for i, d := range list {
		if d.ReceivedAt.Before(t.CreatedAt) || d.ReceivedAt.Sub(t.CreatedAt) > helpDiagWindow {
			continue
		}
		c, err := a.diagnosisContext(ctx, t.MachineID)
		if err != nil {
			return "", "", nil, err
		}
		c.Now = d.Data.CollectedAt
		if i > 0 {
			c.Disks, c.RebootPending = nil, false
		}
		all := diagnose.Judge(d.Data, c)
		for _, f := range all {
			if f.Level == diagnose.LevelError || f.Level == diagnose.LevelWarn {
				top = append(top, f)
			}
		}
		summary, level = diagnose.Summary(all)
		return summary, level, top, nil
	}
	return "", "", nil, nil
}

// helpFacts: o que o N1 perguntaria por telefone.
func (a *api) helpFacts(ctx context.Context, t helpdesk.Ticket, e equip, known bool) []helpFact {
	if !known {
		return nil
	}
	var out []helpFact
	add := func(l, v string) {
		if v != "" {
			out = append(out, helpFact{l, v})
		}
	}
	// O que não deu para ler é dito: num texto que vai para o chamado, a linha que falta parece "não há nada".
	var missing []string
	read := func(what string, err error) bool {
		if err != nil {
			missing = append(missing, what)
			a.logger.Warn("dados do computador para o atendimento: não deu para ler", "o_que", what, "machine_id", t.MachineID, "error", err)
		}
		return err == nil
	}
	_, state := a.presence(e)
	add("Situação", state)
	if tried, err := a.selfFixTriedText(ctx, t); read("o que a pessoa já tentou", err) {
		add("A pessoa já tentou", tried)
	}
	if strings.Contains(t.Account, `\`) {
		l, err := a.store.MachinesOfAccount(ctx, t.Account)
		if m, ok := selfservice.Previous(l, t.MachineID, a.now().UTC()); read("o computador anterior", err) && ok { // é novo para a pessoa
			name := short(m.MachineID)
			if inv, ok, err := a.store.LatestInventory(ctx, m.MachineID); err == nil && ok {
				name = cmp.Or(inv.OS.Hostname, name)
			}
			add("Computador anterior", fmt.Sprintf("%s, até %s", name, m.Last.Format("02/01/2006")))
		}
	}
	add("Sistema", e.OS)
	add("IP", e.IP)
	add("Local", e.localText())
	if t.Category == "impressora" {
		if near, err := a.ticketPrinters(ctx, t.MachineID); read("as impressoras de perto", err) {
			add("Impressoras de perto", near)
		}
	}
	var us []string
	for _, u := range e.Users {
		us = append(us, cmp.Or(u.DisplayName, u.Account))
	}
	add("Conectado agora", strings.Join(us, ", "))
	add("Modelo", texto.Model(e.Manufacturer, e.Model))
	if h, ok, err := a.store.HostState(ctx, t.MachineID); read("o espaço em disco", err) && ok && h.State != nil {
		for _, d := range h.State.Disks {
			if d.TotalBytes > 0 && float64(d.FreeBytes) < 0.1*float64(d.TotalBytes) {
				add("Disco quase cheio", fmt.Sprintf("%s com %s livres", d.Mount, bytesLabel(d.FreeBytes)))
			}
		}
	}
	if s, ok, err := a.store.LatestScan(ctx, t.MachineID); read("o último início", err) && ok && s.Reboot != nil && s.Reboot.LastBoot != nil {
		add("Último início", a.stamp(*s.Reboot.LastBoot))
	}
	if a.compliance != nil {
		if d, ok, err := a.compliance.Detail(ctx, t.MachineID); read("as atualizações", err) && ok {
			add("Atualizações", complianceWord(d.State))
		}
	}
	if l, err := a.machineForbidden(ctx, t.MachineID); read("os programas não autorizados", err) {
		var n []string
		for _, f := range l {
			if !f.Allowed {
				n = append(n, f.Name)
			}
		}
		add("Não autorizado", strings.Join(n, ", "))
	}
	add("Não deu para ler agora", strings.Join(missing, ", "))
	return out
}

func helpID(r *http.Request) (int64, bool) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	return id, err == nil && id > 0
}

// helpTicketPage: GET /painel/atendimento/{id}.
func (a *api) helpTicketPage(w http.ResponseWriter, r *http.Request) {
	id, ok := helpID(r)
	if !ok {
		http.NotFound(w, r)
		return
	}
	ctx := r.Context()
	t, evs, ok, err := a.store.HelpTicket(ctx, id)
	if err != nil {
		a.internalError(w, r, "ler o pedido de ajuda", err)
		return
	}
	if !ok {
		http.NotFound(w, r)
		return
	}
	where, err := a.equipByID(ctx)
	if err != nil {
		a.internalError(w, r, "ler o pedido de ajuda", err)
		return
	}
	v := helpTicketView{pageBase: a.base(r, fmt.Sprintf("Pedido nº %d", id), "atendimento"), T: a.helpRowOf(t, where), Text: t.Text, Contact: t.Contact, MaxText: protocol.MaxHelpNote}
	if t.ClosedAt != nil {
		v.Closed = a.stamp(*t.ClosedAt)
	}
	for _, e := range evs {
		v.Events = append(v.Events, helpEventRow{When: a.stamp(e.At), By: e.By, What: helpdesk.Past(e.Kind), Text: e.Text, Public: e.Public,
			User: helpdesk.FromUser(e.Kind)})
	}
	if v.Photos, err = a.helpPhotoRows(ctx, t.ID); err != nil {
		a.internalError(w, r, "ler as fotos do pedido", err)
		return
	}
	if v.Support {
		for _, x := range helpdesk.Actions {
			if helpdesk.Can(t, x.ID) && (x.ID != helpdesk.Take || !strings.EqualFold(t.Assigned, v.Session.Username)) {
				v.Actions = append(v.Actions, helpActionView{ID: x.ID, Label: x.Label, Text: x.Text, Must: x.Text})
			}
		}
	}
	if t.MachineID != "" {
		v.Outages = a.outagesNow(t.MachineID)
	}
	e, known := where[t.MachineID]
	v.Facts = a.helpFacts(ctx, t, e, known)
	if v.Diag, v.DiagLevel, v.DiagTop, err = a.helpDiagnosis(ctx, t); err != nil {
		a.internalError(w, r, "ler o diagnóstico do pedido", err)
		return
	}
	if v.Diag == "" && t.MachineID != "" && protocol.HelpOpen(t.State) {
		n, err := a.openJob(ctx, t.MachineID, "diagnostico")
		if err != nil {
			a.internalError(w, r, "ler o diagnóstico do pedido", err)
			return
		}
		// Quem atende pode estar escrevendo: a página só se recarrega sozinha sem o formulário.
		if v.DiagWait = n > 0; v.DiagWait && len(v.Actions) == 0 {
			v.Refresh = diagnosisRefresh
		}
	}
	if protocol.HelpOpen(t.State) {
		if v.Guide, _, err = a.helpGuide(ctx, t, v.Support); err != nil {
			a.internalError(w, r, "montar o roteiro do pedido", err)
			return
		}
	}
	if protocol.HelpOpen(t.State) {
		lessons, err := a.helpLessons(ctx, t)
		if err != nil {
			a.internalError(w, r, "ler como pedidos parecidos foram resolvidos", err)
			return
		}
		v.Lessons = a.lessonRows(t.ID, lessons)
		if v.Guides, err = a.ticketGuides(ctx, t); err != nil {
			a.internalError(w, r, "ler os guias", err)
			return
		}
		if n, err := strconv.ParseInt(r.URL.Query().Get("guia"), 10, 64); err == nil && len(v.Actions) > 0 {
			if i := slices.IndexFunc(v.Guides, func(g ticketGuide) bool { return g.ID == n }); i >= 0 {
				v.Draft = guideReply(cmp.Or(t.Person, t.Account), v.Guides[i].Title)
			}
		}
		if n, err := strconv.ParseInt(r.URL.Query().Get("como"), 10, 64); err == nil && len(v.Actions) > 0 {
			if i := slices.IndexFunc(lessons, func(l helpdesk.Lesson) bool { return l.ID == n }); i >= 0 {
				v.Draft = lessons[i].Fix
			}
		}
	}
	v.Back = a.callbackViewOf(t)
	if v.Support && protocol.HelpOpen(t.State) {
		if v.Colleagues, err = a.helpColleagues(ctx, v.Session.Username); err != nil {
			a.internalError(w, r, "ler quem atende", err)
			return
		}
		v.Colleagues = slices.DeleteFunc(v.Colleagues, func(p string) bool { return strings.EqualFold(p, t.Assigned) })
	}
	if v.Support && protocol.HelpOpen(t.State) {
		if v.Before, err = a.changedBefore(ctx, t); err != nil {
			a.internalError(w, r, "ler o que mudou no computador", err)
			return
		}
	}
	if v.TempAdmin, err = a.tempAdminFor(ctx, t, v.Admin); err != nil {
		a.internalError(w, r, "ler o administrador por tempo limitado", err)
		return
	}
	if e := r.URL.Query().Get("admin-tempo-erro"); e != "" {
		v.TempAdmin.Error = shortError(e, 250)
	}
	if len(v.Actions) > 0 {
		if v.Canned, _, err = a.helpCanned(ctx); err != nil {
			a.internalError(w, r, "ler as respostas prontas", err)
			return
		}
		if n, err := strconv.ParseInt(r.URL.Query().Get("resposta"), 10, 64); err == nil {
			if i := slices.IndexFunc(v.Canned, func(c helpdesk.Canned) bool { return c.ID == n }); i >= 0 {
				v.Draft = v.Canned[i].Fill(cmp.Or(t.Person, t.Account))
			}
		}
	}
	if t.MachineID != "" {
		others, err := a.store.HelpTickets(ctx, store.HelpFilter{MachineID: t.MachineID, Limit: 11})
		if err != nil {
			a.internalError(w, r, "ler os pedidos de ajuda", err)
			return
		}
		for _, o := range others {
			if o.ID != t.ID {
				v.Others = append(v.Others, a.helpRowOf(o, where))
			}
		}
	}
	q := r.URL.Query()
	if q.Get("erro") != "" {
		v.Error = "Nada mudou: " + shortError(q.Get("erro"), 200) + "."
	} else if q.Get("feito") != "" && len(evs) > 0 {
		v.Flash = "Feito: você " + helpdesk.Past(evs[len(evs)-1].Kind) + "."
	}
	a.render(w, r, http.StatusOK, "atendimento-pedido", v)
}

// helpAction: POST /painel/atendimento/{id}/acao (acao, texto).
func (a *api) helpAction(w http.ResponseWriter, r *http.Request, s panel.Session) {
	id, ok := helpID(r)
	if !ok {
		http.NotFound(w, r)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 32<<10)
	if err := r.ParseForm(); err != nil {
		http.Error(w, "formulário inválido", http.StatusBadRequest)
		return
	}
	action, text := r.PostFormValue("acao"), r.PostFormValue("texto")
	back := fmt.Sprintf("/painel/atendimento/%d", id)
	t, refusal, err := a.helpAct(r.Context(), id, action, s.Username, text)
	if err != nil {
		a.internalError(w, r, "atender o pedido de ajuda", err)
		return
	}
	if refusal != "" {
		http.Redirect(w, r, back+"?"+url.Values{"erro": {refusal}}.Encode(), http.StatusSeeOther)
		return
	}
	a.audit(r, s, "ajuda.atender", t.MachineID, helpAuditText(id, action, text))
	http.Redirect(w, r, back+"?feito=1", http.StatusSeeOther)
}

// machineHelp: os pedidos abertos da máquina, para o topo da página dela.
func (a *api) machineHelp(ctx context.Context, id string) ([]helpRow, error) {
	l, err := a.store.HelpTickets(ctx, store.HelpFilter{MachineID: id, Open: true, Limit: 5})
	if err != nil {
		return nil, err
	}
	var out []helpRow
	for _, t := range l {
		out = append(out, a.helpRowOf(t, nil))
	}
	return out, nil
}

var _ = template.Must(pages.New("atendimento").Parse(`{{template "topo" .}}
<h1>Pedidos de ajuda</h1>
{{if not .On}}<p class="aviso atencao">Os pedidos de ajuda pela Central estão <b>desligados</b>: a aba Ajuda não aparece para quem usa os computadores.{{if .Admin}} Ligue em <a href="/painel/configuracao?aba=parametros">Configuração › Parâmetros › Atendimento</a>, quando houver quem atenda.{{end}}</p>{{end}}
{{template "sistemas-fora" .Badges.Down}}{{template "quedas" .Outages}}{{range .Clusters}}<p class="aviso atencao">🧩 <b>Parece um problema só:</b> {{.Text}} ({{range $i, $id := .IDs}}{{if $i}}, {{end}}<a href="/painel/atendimento/{{$id}}">nº {{$id}}</a>{{end}}{{if .More}} e mais {{.More}}{{end}}).{{if $.Support}} <a href="{{.Batch}}">Responder a todos</a>{{end}}{{if $.Admin}}{{if $.Support}} · {{end}}<a href="{{.Href}}">Avisar quem usa os computadores</a>{{end}}</p>{{end}}
<p class="acoes">{{if and .Support .Tickets}}<a class="btn" href="/painel/atendimento/novo">Pedido por telefone</a> {{end}}<a class="btn sec" href="/painel/avisos">Avisos para quem usa os computadores{{if .Notices}} ({{.Notices}} valendo){{end}}</a> <a class="btn sec" href="/painel/atendimento/guias">Como fazer: os guias da Central</a> <a class="btn sec" href="/painel/atendimento/impressoras">Impressoras</a> <a class="btn sec" href="/painel/atendimento/numeros">Números do atendimento</a></p>
<ul class="kpis"><li><span class="kpi"><span class="kpi-rot">Esperando alguém assumir</span><span class="kpi-val {{cor "nivel-atencao" .Waiting}}">{{.Waiting}}</span></span></li>
<li><span class="kpi"><span class="kpi-rot">Em atendimento</span><span class="kpi-val">{{.Doing}}</span>{{if .Answered}}<span class="kpi-sub nivel-atencao">{{.Answered}} com resposta da pessoa</span>{{end}}</span></li>
<li><span class="kpi"><span class="kpi-rot">Até alguém assumir</span><span class="kpi-val">{{.Median}}</span><span class="kpi-sub">o tempo do meio, em 30 dias</span></span></li>
<li><span class="kpi"><span class="kpi-rot">Resolvidos em 30 dias</span><span class="kpi-val">{{.Done}}</span></span></li></ul>
<nav class="abas" aria-label="quais pedidos">{{range .Tabs}}<a href="{{.Href}}"{{if .Active}} class="ativa" aria-current="page"{{end}}>{{.Label}}{{if ge .Count 0}} <span class="cont">{{.Count}}</span>{{end}}</a>{{end}}</nav>
<div class="card" id="lista"><form class="busca" method="get" action="/painel/atendimento"><input type="hidden" name="ver" value="{{.Tab}}"><input type="search" name="q" value="{{.Q}}" maxlength="100" placeholder="número, pessoa, computador, assunto" aria-label="buscar pedido"><button type="submit">Buscar</button></form>
{{if .Rows}}{{if .Pick}}<form method="get" action="/painel/atendimento/lote">{{end}}<div class="tabela"><table><thead><tr>{{if .Pick}}<th></th>{{end}}<th>Pedido</th><th>Quem</th><th>O que está acontecendo</th><th>Situação</th><th>Aberto</th></tr></thead><tbody>
{{range .Rows}}<tr>{{if $.Pick}}<td><input type="checkbox" name="id" value="{{.ID}}" aria-label="marcar o pedido nº {{.ID}}"></td>{{end}}<td class="nowrap"><a href="{{.Href}}"><b>nº {{.ID}}</b></a>{{if .N2}} <span class="nivel-pill atencao">N2</span>{{end}}{{if .Suspicious}}<br><span class="nivel-pill grave">suspeito</span>{{end}}</td>
<td>{{.Person}}<br><small class="muted">{{if .MachineHref}}<a href="{{.MachineHref}}">{{.Machine}}</a>{{else}}{{.Machine}}{{end}}{{if .Place}} · {{.Place}}{{end}}</small></td>
<td><b>{{.Category}}</b><br><a href="{{.Href}}">{{.Text}}</a></td>
<td><span class="job {{.Class}}">{{.StateLabel}}</span>{{if .Rating}} <span title="o que a pessoa achou do atendimento">{{.Rating}}</span>{{end}}{{if .Assigned}}<br><small class="muted">com {{.Assigned}}</small>{{end}}{{if .Answered}}<br><span class="nivel-pill atencao">a pessoa respondeu</span>{{end}}{{if .Return}}<br>{{if .ReturnDue}}<span class="nivel-pill grave">retornar agora</span>{{else}}<small class="muted">retorno {{.Return}}</small>{{end}}{{end}}</td><td class="nowrap">{{.When}}<br><span class="{{if .Late}}nivel-erro{{else}}muted{{end}}">{{.Wait}}</span></td></tr>{{end}}</tbody></table></div>{{if .Pick}}<p class="acoes"><button type="submit">Responder aos marcados</button> <a class="btn sec" href="{{.PickHref}}">Cancelar</a></p></form>{{else if or .PickHref .PassHref}}<p class="acoes">{{if .PickHref}}<a class="btn sec" href="{{.PickHref}}">Responder a vários de uma vez</a> {{end}}{{if .PassHref}}<a class="btn sec" href="{{.PassHref}}">Passar os meus para um colega</a>{{end}}</p>{{end}}
<nav class="paginas" aria-label="páginas"><span class="muted">{{.Shown}}</span>{{if .Prev}}<a href="{{.Prev}}">‹ anterior</a>{{end}}{{if .Next}}<a href="{{.Next}}">próxima ›</a>{{end}}</nav>
{{else}}<p class="vazio"><strong>Nenhum pedido aqui</strong>{{if .Q}}Nada com “{{.Q}}”.{{else}}Quando alguém pedir ajuda pela Central, aparece nesta lista.{{end}}</p>{{end}}</div>
{{if .Categories}}<div class="card"><div class="card-cab"><h2>Do que mais pedem</h2><span class="muted">30 dias</span></div><div class="tabela"><table><tbody>{{range .Categories}}<tr><td>{{.Label}}</td><td class="num">{{.N}}</td></tr>{{end}}</tbody></table></div></div>{{end}}
{{if .Repeats}}<div class="card"><div class="card-cab"><h2>Computadores que mais pedem</h2><span class="muted">3 pedidos ou mais em 30 dias: vale olhar a causa</span></div><div class="tabela"><table><tbody>{{range .Repeats}}<tr><td><a href="{{.Href}}">{{.Machine}}</a></td><td>{{.Place}}</td><td>{{.What}}</td><td class="num">{{.N}}</td></tr>{{end}}</tbody></table></div></div>{{end}}
{{template "fim"}}`))

var _ = template.Must(pages.New("atendimento-pedido").Parse(`{{template "topo" .}}
<h1>Pedido nº {{.T.ID}} <span class="muted">· {{.T.Category}}</span></h1>
<p><span class="job {{.T.Class}}">{{.T.StateLabel}}</span>{{if .T.N2}} <span class="nivel-pill atencao">N2</span>{{end}}{{if .T.Assigned}} <span class="muted">com {{.T.Assigned}}</span>{{end}} <span class="muted">· aberto {{.T.When}} ({{.T.Wait}}){{if .T.Phone}}, por telefone, com {{.T.Phone}}{{end}}{{if .Closed}} · encerrado {{.Closed}}{{end}}{{with .T.Rating}} · a pessoa avaliou: {{.}}{{end}}</span></p>
{{template "sistemas-fora" .Badges.Down}}{{template "quedas" .Outages}}
{{if .Back.When}}<p class="aviso {{if .Back.Due}}erro{{else}}ok{{end}}" role="status">⏰ {{if .Back.Due}}<b>Hora do retorno combinado</b> (era {{.Back.When}}){{else}}Retorno combinado para <b>{{.Back.When}}</b>{{end}}{{if .Contact}} · {{.Contact}}{{end}}</p>{{end}}
<div class="card"><div class="card-cab"><h2>{{.T.Person}}</h2><span class="muted">{{.T.Account}}{{if .Contact}} · <b>{{.Contact}}</b>{{end}}</span></div><p class="help-texto">{{.Text}}</p>
{{if .Photos}}{{if .Support}}<ul class="fotos">{{range .Photos}}<li><a href="{{.Href}}"><img src="{{.Href}}" width="{{.W}}" height="{{.H}}" alt="Foto da tela mandada {{.When}}" loading="lazy"></a><small class="muted">foto da tela · {{.When}}</small></li>{{end}}</ul>{{else}}<p class="muted">{{len .Photos}} foto(s) da tela, só para quem atende.</p>{{end}}{{end}}</div>
{{if .Actions}}<div class="card" id="atender"><div class="card-cab"><h2>Atender</h2></div>
<form method="post" action="/painel/atendimento/{{.T.ID}}/acao" class="formulario"><div class="campo"><label for="at-texto">Texto</label><textarea id="at-texto" name="texto" rows="3" maxlength="{{.MaxText}}" placeholder="a resposta à pessoa, a nota para a equipe ou o que foi feito"{{if .Draft}} autofocus{{end}}>{{.Draft}}</textarea><small class="muted">Responder e Resolver aparecem para a pessoa na Central; anotar e encaminhar, só para a TI.</small></div>
<div class="acoes help-acoes">{{range .Actions}}<button type="submit" name="acao" value="{{.ID}}"{{if and (ne .ID "assumir") (ne .ID "resolver")}} class="sec"{{end}}>{{.Label}}</button>{{end}}</div></form>
{{if .Canned}}<p class="prontas"><span class="muted">Respostas prontas:</span> {{range .Canned}}<a class="pronta" href="/painel/atendimento/{{$.T.ID}}?resposta={{.ID}}#atender">{{.Title}}</a> {{end}}<a class="muted" href="/painel/atendimento/respostas">{{if .Admin}}editar{{else}}ver todas{{end}}</a></p>{{end}}
<details class="retorno"{{if .Back.Due}} open{{end}}><summary>Combinar um retorno</summary><form method="post" action="/painel/atendimento/{{.T.ID}}/retorno" class="formulario"><p class="muted">Até a hora marcada, o pedido fica no fim da fila, com você. Na hora, volta para o começo, e o robô lembra. A pessoa vê a data na Central.</p>
<div class="campo"><label for="ret-texto">O que ficou combinado</label><input id="ret-texto" name="texto" maxlength="500" placeholder="opcional: a pessoa vê"></div>
<div class="acoes help-acoes">{{range .Back.Opts}}<button class="sec" type="submit" name="em" value="{{.ID}}">{{.Label}}</button>{{end}}{{if .Back.When}}<button class="sec" type="submit" name="em" value="tirar">Desmarcar</button>{{end}}</div>
<div class="acoes help-acoes"><label for="ret-hora">ou em</label><input id="ret-hora" type="datetime-local" name="hora" value="{{.Back.Next}}"><button class="sec" type="submit" name="em" value="hora">Marcar</button><small class="muted">{{.Back.TZ}}</small></div></form></details>
{{if .Colleagues}}<details class="retorno"><summary>Passar para um colega</summary><form method="post" action="/painel/atendimento/{{.T.ID}}/passar" class="formulario"><p class="muted">O pedido sai da sua lista e entra na dele, com o histórico e o retorno combinado. O robô avisa.</p>
<div class="campo"><label for="pas-para">Para quem</label><select id="pas-para" name="para" required><option value="">escolha</option>{{range .Colleagues}}<option>{{.}}</option>{{end}}</select></div>
<div class="campo"><label for="pas-texto">O que ele precisa saber</label><input id="pas-texto" name="texto" maxlength="500" placeholder="opcional: só a TI vê"></div><p class="acoes"><button type="submit">Passar</button></p></form></details>{{end}}</div>{{end}}
{{with .Guide}}{{if or .Steps .Fixes .Fix.Waiting .Fix.Last}}<div class="card{{if $.T.Suspicious}} alerta-golpe{{end}}" id="roteiro"><div class="card-cab"><h2>Por onde começar</h2><span class="muted">{{$.T.Category}}</span></div>
{{if .Steps}}<ol class="roteiro">{{range .Steps}}<li>{{.}}</li>{{end}}</ol>{{end}}
{{if .Fix.Waiting}}<p class="aviso ok" role="status">{{.Fix.Waiting}}. Esperando a máquina.</p>{{end}}{{if .Fix.Last}}<p class="aviso {{.Fix.Level}}">{{.Fix.Last}}</p>{{end}}
{{if .Fixes}}<ul class="correcoes">{{range .Fixes}}<li><form method="post" action="{{$.T.MachineHref}}/corrigir"><input type="hidden" name="correcao" value="{{.ID}}"><input type="hidden" name="pedido" value="{{$.T.ID}}"><button class="sec" type="submit">{{.Label}}</button></form><span>{{.Hint}}{{if .Effect}} <b>{{.Effect}}</b>{{end}}</span></li>{{end}}</ul>{{end}}
{{if and $.T.MachineHref $.Support}}<p class="acoes"><a class="btn sec" href="{{$.T.MachineHref}}?aba=tempo">O que mudou neste computador</a></p>{{end}}</div>{{end}}{{end}}
{{if .Guides}}<div class="card" id="guias"><div class="card-cab"><h2>Guias que combinam</h2><a href="/painel/atendimento/guias">todos</a></div><ul class="guias">{{range .Guides}}<li><details><summary><b>{{.Title}}</b>{{if $.Actions}} · <a href="{{.Use}}">indicar à pessoa</a>{{end}}</summary><p class="help-texto">{{.Text}}</p></details></li>{{end}}</ul></div>{{end}}
{{if .Lessons}}<div class="card" id="ja-resolvido"><div class="card-cab"><h2>Já resolvido assim</h2><span class="muted">pedidos parecidos, do último ano</span></div>
<ul class="achados">{{range .Lessons}}<li class="ok"><b>{{.Fix}}</b>{{if gt .Times 1}} <span class="cont">{{.Times}} vezes</span>{{end}}<span class="faz">{{if .Same}}neste computador · {{end}}<a href="{{.Href}}">nº {{.ID}}</a>, {{.When}}{{if .By}}, {{.By}}{{end}}{{if $.Actions}} · <a href="{{.Use}}">usar este texto</a>{{end}}</span></li>{{end}}</ul></div>{{end}}
{{if .Before}}<div class="card" id="mudou"><div class="card-cab"><h2>O que mudou pouco antes</h2><a href="{{.T.MachineHref}}?aba=tempo">linha do tempo</a></div><ul class="achados">{{range .Before}}<li class="{{if .Cited}}atencao{{else}}info{{end}}">{{.Icon}} <b>{{.Title}}</b> <span class="muted">{{.When}}</span>{{if .Cited}} <span class="nivel-pill atencao">citado no pedido</span>{{end}}{{if .Text}}<span class="faz">{{.Text}}</span>{{end}}</li>{{end}}</ul></div>{{end}}
{{template "admin-tempo" .TempAdmin}}
{{if or .Diag .DiagWait}}<div class="card"><div class="card-cab"><h2>Diagnóstico do computador</h2>{{if .T.MachineHref}}<a href="{{.T.MachineHref}}?aba=diagnostico">abrir</a>{{end}}</div>
{{if .Diag}}<p class="diag-topo"><span class="diag-resumo nivel-{{.DiagLevel}}">{{.Diag}}</span></p>{{if .DiagTop}}<ul class="achados">{{range .DiagTop}}<li class="{{.Level}}"><b>{{.Title}}</b>{{if .Detail}}: {{.Detail}}{{end}}{{if .Do}}<span class="faz">{{.Do}}</span>{{end}}</li>{{end}}</ul>{{end}}
{{else}}<p class="muted">Pedido junto com a ajuda; a máquina responde no próximo contato. {{if .Refresh}}Esta página se atualiza sozinha.{{else}}<a href="/painel/atendimento/{{.T.ID}}">Atualizar a página</a>{{end}}</p>{{end}}</div>{{end}}
{{if .Facts}}<div class="card"><div class="card-cab"><h2><a href="{{.T.MachineHref}}">{{.T.Machine}}</a></h2><span class="muted">como está agora</span></div><dl class="dados">{{range .Facts}}<dt>{{.Label}}</dt><dd>{{.Value}}</dd>{{end}}</dl>
<p class="acoes"><a class="btn sec" href="{{.T.MachineHref}}?aba=diagnostico">Diagnóstico e correções</a> <a class="btn sec" href="{{.T.MachineHref}}?aba=seguranca">Segurança</a> <a class="btn sec" href="{{.T.MachineHref}}?aba=software">Programas</a> <a class="btn sec" href="/painel/comparar?a={{.T.MachineID}}">Comparar com outro</a></p></div>
{{else}}<p class="muted">O computador deste pedido não está mais no parque.</p>{{end}}
<div class="card"><div class="card-cab"><h2>Histórico</h2></div><ol class="help-hist">{{range .Events}}<li{{if .User}} class="pessoa"{{end}}><span class="muted">{{.When}}</span> <b>{{.By}}</b> {{.What}}{{if and .Text (not .Public)}} <span class="nivel-pill sem_dado">só a TI vê</span>{{end}}{{if .Text}}<p class="help-texto">{{.Text}}</p>{{end}}</li>{{end}}</ol>{{if and .Admin (eq .T.State "resolvido")}}<p class="acoes"><a class="btn sec" href="/painel/atendimento/guias?de={{.T.ID}}#guia">Fazer um guia com esta solução</a></p>{{end}}</div>
{{if .Others}}<div class="card"><div class="card-cab"><h2>Outros pedidos deste computador</h2></div><div class="tabela"><table><tbody>{{range .Others}}<tr><td class="nowrap"><a href="{{.Href}}">nº {{.ID}}</a></td><td>{{.When}}</td><td>{{.Person}}</td><td class="col-texto">{{.Category}}: {{.Text}}</td><td><span class="job {{.Class}}">{{.StateLabel}}</span></td></tr>{{end}}</tbody></table></div></div>{{end}}
{{template "fim"}}`))
