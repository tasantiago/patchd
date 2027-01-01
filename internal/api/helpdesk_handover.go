package api

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"

	"github.com/tasantiago/patchd/internal/helpdesk"
	"github.com/tasantiago/patchd/internal/panel"
	"github.com/tasantiago/patchd/internal/store"
	"github.com/tasantiago/patchd/internal/telegram"
)

// Passar pedidos a um colega (docs/pedir-ajuda.md).

// helpColleagueDays: quem atendeu nos últimos dias aparece na lista, mesmo sem conta local nem Telegram.
const helpColleagueDays = 90

// helpColleagues: a quem dá para passar um pedido: as contas locais e as vinculadas ao Telegram que
// atendem, e quem atendeu há pouco (a conta do AD só existe aqui depois de entrar). Sem quem pergunta.
func (a *api) helpColleagues(ctx context.Context, me string) ([]string, error) {
	var out []string
	add := func(name string) {
		if name != "" && !strings.EqualFold(name, me) && !slices.ContainsFunc(out, func(o string) bool { return strings.EqualFold(o, name) }) {
			out = append(out, name)
		}
	}
	attends := func(role string) bool { return role == panel.RoleAdmin || role == panel.RoleSupport }
	users, err := a.store.PanelUsers(ctx)
	if err != nil {
		return nil, err
	}
	local := map[string]bool{} // a conta local que não atende mais não volta pelos outros caminhos
	for _, u := range users {
		if local[strings.ToLower(u.Name)] = attends(u.Role); attends(u.Role) {
			add(u.Name)
		}
	}
	links, err := a.store.TelegramLinks(ctx)
	if err != nil {
		return nil, err
	}
	for _, l := range links {
		if l.Source == panel.SourceLocal {
			continue
		}
		if l.Blocked != "" { // desativada no AD: também não volta por ter atendido há pouco
			if _, known := local[strings.ToLower(l.Username)]; !known {
				local[strings.ToLower(l.Username)] = false
			}
		} else if attends(l.Role) {
			add(l.Username)
		}
	}
	recent, err := a.store.HelpTickets(ctx, store.HelpFilter{Since: a.now().AddDate(0, 0, -helpColleagueDays), Limit: 5000})
	if err != nil {
		return nil, err
	}
	for _, t := range recent {
		if on, known := local[strings.ToLower(t.Assigned)]; !known || on {
			add(t.Assigned)
		}
	}
	slices.SortFunc(out, func(x, y string) int { return strings.Compare(strings.ToLower(x), strings.ToLower(y)) })
	return out, nil
}

// helpPass passa um pedido. people: a lista de helpColleagues. A recusa é para mostrar.
func (a *api) helpPass(ctx context.Context, id int64, by, to, text string, people []string) (t helpdesk.Ticket, refusal string, err error) {
	i := slices.IndexFunc(people, func(p string) bool { return strings.EqualFold(p, to) })
	if to != "" && i < 0 {
		return t, "esta pessoa não está entre as que atendem", nil
	}
	if i >= 0 {
		to = people[i]
	}
	t, _, ok, err := a.store.HelpTicket(ctx, id)
	if err != nil {
		return t, "", err
	}
	if !ok {
		return t, "o pedido não existe mais", nil
	}
	n, ev, err := helpdesk.Pass(t, by, to, text, a.now())
	if err != nil {
		return t, err.Error(), nil
	}
	if err := a.store.SaveHelpTicket(ctx, n, ev); errors.Is(err, helpdesk.ErrConflict) {
		return t, err.Error(), nil
	} else if err != nil {
		return t, "", err
	}
	a.chromeStale()
	a.logger.Info("pedido de ajuda: passado", "pedido", id, "username", by, "para", to)
	return n, "", nil
}

// handoverAction: POST /painel/atendimento/{id}/passar (para, texto).
func (a *api) handoverAction(w http.ResponseWriter, r *http.Request, s panel.Session) {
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
	ctx := r.Context()
	back := func(k, v string) {
		http.Redirect(w, r, fmt.Sprintf("/painel/atendimento/%d?%s", id, url.Values{k: {v}}.Encode()), http.StatusSeeOther)
	}
	people, err := a.helpColleagues(ctx, s.Username)
	if err != nil {
		a.internalError(w, r, "ler quem atende", err)
		return
	}
	to, text := r.PostFormValue("para"), r.PostFormValue("texto")
	t, refusal, err := a.helpPass(ctx, id, s.Username, to, text, people)
	if err != nil {
		a.internalError(w, r, "passar o pedido de ajuda", err)
		return
	}
	if refusal != "" {
		back("erro", refusal)
		return
	}
	a.audit(r, s, "ajuda.atender", t.MachineID, helpAuditText(id, helpdesk.Handover, "para "+t.Assigned+" "+text))
	a.tgKickResults()
	back("feito", "1")
}

// tgHelpHandovers diz a quem recebeu, no privado, quais pedidos agora são dele; sem o Telegram dele, no
// canal. Os que a mesma pessoa passou juntos viram uma mensagem só.
func (a *api) tgHelpHandovers(ctx context.Context, c *telegram.Client, chat string, channel bool) error {
	now := a.now()
	evs, err := a.store.HelpEventsOf(ctx, []string{helpdesk.Handover}, now.Add(-tgHelpRecent), 500)
	if err != nil || len(evs) == 0 {
		return err
	}
	keys := make([]string, len(evs))
	for i, e := range evs {
		keys[i] = fmt.Sprintf("%s%d", tgHelpEvKey, e.ID)
	}
	sent, err := a.tgStateNow().sent.Sent(ctx, a.store, keys)
	if err != nil {
		return err
	}
	type group struct {
		by, to, note string
		tickets      []helpdesk.Ticket
		keys         []string
	}
	var groups []group
	for i, e := range evs {
		if sent[keys[i]] {
			continue
		}
		t, _, ok, err := a.store.HelpTicket(ctx, e.TicketID)
		if err != nil {
			return err
		}
		if !ok || !helpdesk.HandedTo(e, t.Assigned) { // já mudou de mãos outra vez, ou encerrou
			if err := a.tgStateNow().sent.Mark(ctx, a.store, []string{keys[i]}, now); err != nil {
				return err
			}
			continue
		}
		_, note, _ := strings.Cut(e.Text, "\n")
		g := slices.IndexFunc(groups, func(g group) bool { return g.by == e.By && g.to == t.Assigned && g.note == note })
		if g < 0 {
			groups = append(groups, group{by: e.By, to: t.Assigned, note: note})
			g = len(groups) - 1
		}
		groups[g].tickets, groups[g].keys = append(groups[g].tickets, t), append(groups[g].keys, keys[i])
	}
	if len(groups) == 0 {
		return nil
	}
	where, err := a.equipByID(ctx)
	if err != nil {
		return err
	}
	links, err := a.store.TelegramLinks(ctx)
	if err != nil {
		return err
	}
	for _, g := range groups {
		what := "um pedido"
		if len(g.tickets) > 1 {
			what = fmt.Sprintf("%d pedidos", len(g.tickets))
		}
		list, kb := a.tgHelpTicketList(g.tickets, where)
		if g.note != "" {
			list += telegram.Fmt("\n\n%s", telegram.ClipTo(strings.Join(strings.Fields(g.note), " "), 300))
		}
		to, err := a.tgPrivateOf(ctx, links, g.to)
		if err != nil {
			return err
		}
		told := false
		if to != 0 {
			_, err := c.SendMessage(ctx, fmt.Sprint(to), telegram.Fmt("🤝 <b>%s passou %s para você</b>\n", g.by, what)+list, kb)
			var ae *telegram.APIError
			if err != nil && (!errors.As(err, &ae) || ae.Code != 400 && ae.Code != 403) {
				return err
			}
			told = err == nil
		}
		if !told && channel {
			if err := a.tgChannelSend(ctx, c, chat, telegram.Fmt("🤝 <b>%s passou %s para %s</b>\n", g.by, what, g.to)+list, kb, false); err != nil {
				return err
			}
		}
		if err := a.tgStateNow().sent.Mark(ctx, a.store, g.keys, now); err != nil {
			return err
		}
	}
	return nil
}
