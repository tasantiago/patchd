package api

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/tasantiago/patchd/internal/helpdesk"
	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/store"
	"github.com/tasantiago/patchd/internal/telegram"
)

// "Meu dia" (docs/telegram.md): de manhã, quem atende recebe no privado os próprios pedidos, na ordem em
// que pedem alguma coisa. /meus mostra o mesmo a qualquer hora.

const (
	// TelegramMyDayKey: os horários do "meu dia", em dias úteis.
	TelegramMyDayKey     = "PATCHD_TELEGRAM_MEUDIA"
	TelegramMyDayDefault = "08:00"
	tgMyDayKey           = "telegram:meudia:"
)

// myDay: os pedidos de username, prontos para a mensagem, e quantos são.
func (a *api) myDay(username string, open []helpdesk.Ticket, answered map[int64]bool, where map[string]equip) (h telegram.HTML, kb telegram.Keyboard, mine int) {
	now, loc := a.now(), a.tgLocation()
	var due, today, reply, rest, later []helpdesk.Ticket
	waiting := 0
	for _, t := range open {
		if t.State == protocol.HelpNew {
			waiting++
		}
		if !strings.EqualFold(t.Assigned, username) {
			continue
		}
		mine++
		switch {
		case helpdesk.Due(t, now):
			due = append(due, t)
		case answered[t.ID]:
			reply = append(reply, t)
		case helpdesk.Waits(t, now) && t.ReturnAt.In(loc).Format(time.DateOnly) == now.In(loc).Format(time.DateOnly):
			today = append(today, t)
		case helpdesk.Waits(t, now):
			later = append(later, t)
		default:
			rest = append(rest, t)
		}
	}
	slices.SortStableFunc(today, func(x, y helpdesk.Ticket) int { return x.ReturnAt.Compare(*y.ReturnAt) })
	shown := 0
	section := func(title telegram.HTML, list []helpdesk.Ticket) {
		if len(list) == 0 {
			return
		}
		h += "\n\n" + title
		for i, t := range list {
			if shown == tgHelpList {
				h += telegram.Fmt("\n<i>… e mais %d</i>", len(list)-i)
				return
			}
			shown++
			r := a.helpRowOf(t, where)
			r.Assigned = "" // é tudo dele: não repete o nome
			h += "\n• " + tgHelpLine(r)
			if t.ReturnAt != nil {
				h += telegram.Fmt(" · <b>%s</b>", callbackText(*t.ReturnAt, now, loc))
			}
			kb = append(kb, a.tgHelpOpenButton(t.ID, telegram.ClipTo(fmt.Sprintf("nº %d · %s", t.ID, r.Person), 60), tgListTTL)...)
		}
	}
	section("⏰ <b>Hora do retorno combinado</b>", due)
	section("💬 <b>A pessoa respondeu</b>", reply)
	section("📅 <b>Retornos de hoje</b>", today)
	section("🔧 <b>Em andamento</b>", rest)
	if len(later) > 0 {
		h += telegram.Fmt("\n\n🗓 %d com retorno marcado para outro dia", len(later))
	}
	if waiting > 0 {
		h += telegram.Fmt("\n\n🙋 <b>%d</b> na fila sem ninguém: /atendimentos", waiting)
	}
	return h, kb, mine
}

func (a *api) myDayData(ctx context.Context) (open []helpdesk.Ticket, answered map[int64]bool, where map[string]equip, err error) {
	if open, err = a.store.HelpTickets(ctx, store.HelpFilter{Open: true, Limit: 1000}); err != nil {
		return nil, nil, nil, err
	}
	if answered, err = a.helpAnswered(ctx, open); err != nil {
		return nil, nil, nil, err
	}
	sortHelp(open, answered, a.now())
	where, err = a.equipByID(ctx)
	return open, answered, where, err
}

// tgMineCommand: /meus.
func (a *api) tgMineCommand(ctx context.Context, c *telegram.Client, chat int64, username string) {
	open, answered, where, err := a.myDayData(ctx)
	if err != nil {
		a.logger.Error("Telegram: ler os pedidos de quem atende", "error", err, "username", username)
		a.tgSend(ctx, c, chat, tgWarn("Não deu para ler os pedidos agora; tente de novo em instantes."), nil)
		return
	}
	h, kb, mine := a.myDay(username, open, answered, where)
	if mine == 0 {
		a.tgSend(ctx, c, chat, "✨ <b>Nenhum pedido com você</b>"+h, nil)
		return
	}
	a.tgSend(ctx, c, chat, telegram.Fmt("📌 <b>Com você: %d</b>", mine)+h, kb)
}

// tgMyDay manda o "meu dia", uma vez por pessoa e por horário. Quem não tem pedido não recebe nada.
func (a *api) tgMyDay(ctx context.Context, c *telegram.Client) error {
	if !a.helpOn() {
		return nil
	}
	loc := a.tgLocation()
	now := a.now().In(loc)
	if d := now.Weekday(); d == time.Saturday || d == time.Sunday {
		return nil
	}
	mins, err := ParseTelegramDigest(a.tgParam(TelegramMyDayKey))
	if err != nil {
		return nil // o valor é conferido ao gravar; um inválido é o mesmo que desligado
	}
	for _, m := range mins {
		slot := time.Date(now.Year(), now.Month(), now.Day(), m/60, m%60, 0, 0, loc)
		if now.Before(slot) || now.Sub(slot) > tgDigestLate {
			continue
		}
		links, err := a.store.TelegramLinks(ctx)
		if err != nil {
			return err
		}
		links = slices.DeleteFunc(links, func(l store.TelegramLink) bool { return l.TelegramID == 0 })
		if len(links) == 0 {
			return nil
		}
		keys := make([]string, len(links))
		for i, l := range links {
			keys[i] = fmt.Sprintf("%s%d:%s", tgMyDayKey, l.TelegramID, slot.Format("2006-01-02T15:04"))
		}
		sent, err := a.tgStateNow().sent.Sent(ctx, a.store, keys)
		if err != nil {
			return err
		}
		if !slices.ContainsFunc(keys, func(k string) bool { return !sent[k] }) {
			continue
		}
		open, answered, where, err := a.myDayData(ctx)
		if err != nil {
			return err
		}
		for i, l := range links {
			if sent[keys[i]] {
				continue
			}
			to, err := a.tgPrivateOf(ctx, links[i:i+1], l.Username) // só a conta que vale hoje
			if err != nil {
				return err
			}
			if h, kb, mine := a.myDay(l.Username, open, answered, where); to != 0 && mine > 0 {
				_, err := c.SendMessage(ctx, fmt.Sprint(to), telegram.Fmt("☀️ <b>%s, %s. Com você: %d</b>", greeting(slot.Hour()), l.Username, mine)+h, kb)
				var ae *telegram.APIError
				if err != nil && (!errors.As(err, &ae) || ae.Code != 400 && ae.Code != 403) { // 400 e 403: a conversa não existe mais
					return err
				}
			}
			if err := a.tgStateNow().sent.Mark(ctx, a.store, keys[i:i+1], a.now()); err != nil {
				return err
			}
		}
	}
	return nil
}

func greeting(hour int) string {
	switch {
	case hour < 12:
		return "Bom dia"
	case hour < 18:
		return "Boa tarde"
	}
	return "Boa noite"
}
