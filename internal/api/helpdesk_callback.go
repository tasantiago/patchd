package api

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"time"

	"github.com/tasantiago/patchd/internal/helpdesk"
	"github.com/tasantiago/patchd/internal/panel"
	"github.com/tasantiago/patchd/internal/store"
	"github.com/tasantiago/patchd/internal/telegram"
)

// O retorno combinado (docs/pedir-ajuda.md).

// callbackTimes: os botões do retorno. A hora exata vai no campo.
var callbackTimes = []struct{ ID, Label string }{{"30min", "Em 30 min"}, {"1h", "Em 1 hora"}, {"3h", "Em 3 horas"}, {"amanha", "Amanhã, 9h"}, {"segunda", "Segunda, 9h"}}

// callbackAt: a hora escolhida, no fuso do painel.
func callbackAt(choice, exact string, now time.Time, loc *time.Location) (time.Time, error) {
	n := now.In(loc)
	nine := func(days int) time.Time { return time.Date(n.Year(), n.Month(), n.Day()+days, 9, 0, 0, 0, loc) }
	switch choice {
	case "30min":
		return n.Add(30 * time.Minute), nil
	case "1h":
		return n.Add(time.Hour), nil
	case "3h":
		return n.Add(3 * time.Hour), nil
	case "amanha":
		return nine(1), nil
	case "segunda":
		return nine((int(time.Monday)-int(n.Weekday())+6)%7 + 1), nil
	case "tirar":
		return time.Time{}, nil
	case "hora":
		at, err := time.ParseInLocation(scheduleInput, exact, loc)
		if err != nil {
			return at, errors.New("escolha o dia e a hora do retorno")
		}
		return at, nil
	}
	return time.Time{}, errors.New("escolha quando será o retorno")
}

// callbackText: a hora como se lê: "hoje às 14:00", "amanhã às 09:00", "28/12 às 09:00".
func callbackText(at, now time.Time, loc *time.Location) string {
	at, now = at.In(loc), now.In(loc)
	day := at.Format("02/01")
	switch at.Format(time.DateOnly) {
	case now.Format(time.DateOnly):
		day = "hoje"
	case now.AddDate(0, 0, 1).Format(time.DateOnly):
		day = "amanhã"
	}
	return day + " às " + at.Format("15:04")
}

// callbackAction: POST /painel/atendimento/{id}/retorno (em, hora, texto).
func (a *api) callbackAction(w http.ResponseWriter, r *http.Request, s panel.Session) {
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
	ctx, now, loc := r.Context(), a.now(), a.panelLocation()
	back := func(k, v string) {
		http.Redirect(w, r, fmt.Sprintf("/painel/atendimento/%d?%s", id, url.Values{k: {v}}.Encode()), http.StatusSeeOther)
	}
	at, err := callbackAt(r.PostFormValue("em"), r.PostFormValue("hora"), now, loc)
	if err != nil {
		back("erro", err.Error())
		return
	}
	t, _, ok, err := a.store.HelpTicket(ctx, id)
	if err != nil {
		a.internalError(w, r, "ler o pedido de ajuda", err)
		return
	}
	if !ok {
		http.NotFound(w, r)
		return
	}
	// No histórico, a data inteira: "hoje" e "amanhã" envelhecem.
	n, ev, err := helpdesk.Schedule(t, s.Username, at, at.In(loc).Format("02/01/2006 às 15:04"), r.PostFormValue("texto"), now)
	if err != nil {
		back("erro", err.Error())
		return
	}
	if err := a.store.SaveHelpTicket(ctx, n, ev); errors.Is(err, helpdesk.ErrConflict) {
		back("erro", err.Error())
		return
	} else if err != nil {
		a.internalError(w, r, "guardar o retorno combinado", err)
		return
	}
	a.chromeStale()
	a.logger.Info("pedido de ajuda: retorno", "pedido", id, "quando", at, "username", s.Username, "request_id", RequestID(ctx))
	a.audit(r, s, "ajuda.atender", t.MachineID, helpAuditText(id, helpdesk.Callback, ev.Text))
	back("feito", "1")
}

// tgHelpCallbacks lembra quem combinou, na hora: no privado; sem o Telegram dele, no canal. Uma vez por
// horário marcado. O que venceu há mais de um dia (o servidor parado) já aparece no começo da fila.
func (a *api) tgHelpCallbacks(ctx context.Context, c *telegram.Client, chat string, channel bool) error {
	now := a.now()
	open, err := a.store.HelpTickets(ctx, store.HelpFilter{Open: true, Limit: 1000})
	if err != nil {
		return err
	}
	open = slices.DeleteFunc(open, func(t helpdesk.Ticket) bool {
		return !helpdesk.Due(t, now) || now.Sub(*t.ReturnAt) > 24*time.Hour
	})
	if len(open) == 0 {
		return nil
	}
	keys := make([]string, len(open))
	for i, t := range open {
		keys[i] = fmt.Sprintf("%s%d:%d", tgHelpReturnKey, t.ID, t.ReturnAt.Unix())
	}
	sent, err := a.tgStateNow().sent.Sent(ctx, a.store, keys)
	if err != nil {
		return err
	}
	var where map[string]equip
	var links []store.TelegramLink
	for i, t := range open {
		if sent[keys[i]] {
			continue
		}
		if where == nil {
			if where, err = a.equipByID(ctx); err != nil {
				return err
			}
			if links, err = a.store.TelegramLinks(ctx); err != nil {
				return err
			}
		}
		r := a.helpRowOf(t, where)
		text := telegram.HTML("⏰ <b>Hora do retorno combinado</b>\n") + tgHelpLine(r)
		if t.Contact != "" {
			text += telegram.Fmt("\nContato: <b>%s</b>", t.Contact)
		}
		to, err := a.tgPrivateOf(ctx, links, t.Assigned)
		if err != nil {
			return err
		}
		told := false
		if to != 0 {
			_, err := c.SendMessage(ctx, fmt.Sprint(to), text, a.tgHelpOpenButton(t.ID, "Abrir o pedido", tgListTTL))
			var ae *telegram.APIError
			if err != nil && (!errors.As(err, &ae) || ae.Code != 400 && ae.Code != 403) {
				return err
			}
			told = err == nil
		}
		if !told && channel {
			if err := a.tgChannelSend(ctx, c, chat, text, a.tgHelpOpenButton(t.ID, "Abrir o pedido", tgChannelTTL), false); err != nil {
				return err
			}
		}
		if err := a.tgStateNow().sent.Mark(ctx, a.store, []string{keys[i]}, now); err != nil {
			return err
		}
	}
	return nil
}

// callbackView: o retorno no pedido.
type callbackView struct {
	When string // vazio: não há
	Due  bool
	Next string // a sugestão do campo
	TZ   string
	Opts []struct{ ID, Label string }
}

func (a *api) callbackViewOf(t helpdesk.Ticket) callbackView {
	now, loc := a.now(), a.panelLocation()
	next, _ := callbackAt("amanha", "", now, loc)
	v := callbackView{Next: next.Format(scheduleInput), TZ: cmp.Or(loc.String(), "UTC"), Opts: callbackTimes, Due: helpdesk.Due(t, now)}
	if t.ReturnAt != nil {
		v.When = callbackText(*t.ReturnAt, now, loc)
	}
	return v
}
