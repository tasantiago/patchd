package api

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/tasantiago/patchd/internal/alerts"
	"github.com/tasantiago/patchd/internal/diagnose"
	"github.com/tasantiago/patchd/internal/helpdesk"
	"github.com/tasantiago/patchd/internal/jobs"
	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/store"
	"github.com/tasantiago/patchd/internal/telegram"
)

// Os pedidos de ajuda pelo robô (docs/pedir-ajuda.md): o canal avisa o pedido novo com o botão
// que abre o pedido na conversa privada; lá, /atendimentos mostra a fila. Assumir e devolver à
// fila não pedem o código: só dizem à equipe com quem está, e se desfazem. O que a pessoa lê
// (responder, resolver, reabrir) e o que muda de equipe pedem texto, confirmação e código: um
// Telegram roubado não fala em nome da TI com quem usa os computadores.

const (
	tgHelpShow = "ajuda"      // mostra o pedido (ID)
	tgHelpNow  = "ajuda-ja"   // assumir ou largar, sem código (B: a ação)
	tgHelpText = "ajuda-acao" // as que levam texto e código (B: a ação)

	tgHelpList  = 10
	tgHelpEvent = 5
	tgHelpKey   = "telegram:ajuda:" // o pedido que já foi ao canal
)

// tgNoteWanted: a ação espera um texto antes do código (o motivo, a resposta): o que é, o verbo
// e os limites.
func tgNoteWanted(act tgAction) (what, verb string, least, most int, ok bool) {
	if act.Kind == tgMessageAct {
		return "Recado (aparece na tela da máquina)", "pedir", jobs.MinMessage, jobs.MaxMessage, true
	}
	if act.Kind == tgMachineNote {
		return "Anotação da máquina (só a TI lê)", "anotar", 1, store.MaxNote, true
	}
	if act.Kind != tgHelpText {
		return "", "", 0, 0, false
	}
	switch act.B {
	case helpdesk.Reply:
		what, verb = "Resposta à pessoa", "responder"
	case helpdesk.Resolve:
		what, verb = "O que foi feito (a pessoa lê)", "resolver"
	case helpdesk.Reopen:
		what, verb = "Por que reabrir (a pessoa lê)", "reabrir"
	case helpdesk.Escalate:
		what, verb = "O que já foi feito (só a TI lê)", "encaminhar"
	case helpdesk.Return:
		what, verb = "Por que devolver (só a TI lê)", "devolver"
	default:
		what, verb = "Nota (só a TI lê)", "anotar"
	}
	return what, verb, 2, protocol.MaxHelpNote, true
}

// tgHelpLine: o pedido numa linha da fila.
func tgHelpLine(r helpRow) telegram.HTML {
	h := telegram.Fmt("<b>nº %d</b> · %s · %s", r.ID, r.Category, r.Person)
	if r.Machine != "—" {
		h += telegram.Fmt(" em <b>%s</b>", r.Machine)
	}
	if r.Place != "" {
		h += telegram.Fmt(" (%s)", r.Place)
	}
	if r.N2 {
		h += " · N2"
	}
	if r.Assigned != "" {
		h += telegram.Fmt(" · com %s", r.Assigned)
	}
	return h + telegram.Fmt(" · %s", r.Wait)
}

// tgHelpQueue: /atendimentos.
func (a *api) tgHelpQueue(ctx context.Context, c *telegram.Client, chat int64) {
	list, err := a.store.HelpTickets(ctx, store.HelpFilter{Open: true, Limit: 500})
	var where map[string]equip
	if err == nil {
		where, err = a.equipByID(ctx)
	}
	if err != nil {
		a.logger.Error("Telegram: pedidos de ajuda", "error", err)
		a.tgSend(ctx, c, chat, tgWarn("Não deu para ler os pedidos agora; tente de novo em instantes."), nil)
		return
	}
	if len(list) == 0 {
		msg := telegram.HTML("✅ Nenhum pedido de ajuda aberto.")
		if !a.helpOn() {
			msg += "\n" + tgHint("Os pedidos pela Central estão desligados (Configuração › Parâmetros › Atendimento).")
		}
		a.tgSend(ctx, c, chat, msg, nil)
		return
	}
	slices.SortStableFunc(list, func(x, y helpdesk.Ticket) int {
		return cmp.Or(cmp.Compare(y.State, x.State), x.CreatedAt.Compare(y.CreatedAt))
	})
	st, now := a.tgStateNow(), a.now()
	h := telegram.Fmt("🙋 <b>Pedidos de ajuda abertos</b> (%d)\n", len(list))
	var kb telegram.Keyboard
	for i, t := range list {
		if i == tgHelpList {
			h += telegram.Fmt("\n<i>… e mais %d no painel</i>", len(list)-i)
			break
		}
		r := a.helpRowOf(t, where)
		h += "\n• " + tgHelpLine(r)
		tok := st.put(tgAction{Kind: tgHelpShow, ID: t.ID, Label: fmt.Sprintf("Pedido nº %d", t.ID), Expires: now.Add(tgListTTL)}, now)
		kb = append(kb, []telegram.Button{{Text: telegram.ClipTo(fmt.Sprintf("nº %d · %s", t.ID, r.Person), 60), Data: "m:" + tok}})
	}
	a.tgSend(ctx, c, chat, h, kb)
}

// tgHelpTicket: o pedido inteiro, com o computador, o diagnóstico e o que dá para fazer.
func (a *api) tgHelpTicket(ctx context.Context, c *telegram.Client, chat int64, who string, id int64) {
	fail := func(err error) {
		a.logger.Error("Telegram: pedido de ajuda", "error", err, "pedido", id)
		a.tgSend(ctx, c, chat, tgWarn("Não deu para ler o pedido agora; tente de novo em instantes."), nil)
	}
	t, evs, ok, err := a.store.HelpTicket(ctx, id)
	if err != nil {
		fail(err)
		return
	}
	if !ok {
		a.tgSend(ctx, c, chat, tgWarn("O pedido não existe mais."), nil)
		return
	}
	where, err := a.equipByID(ctx)
	if err != nil {
		fail(err)
		return
	}
	r := a.helpRowOf(t, where)
	h := telegram.Fmt("🙋 <b>Pedido nº %d</b> · %s\n<b>%s</b>", t.ID, r.StateLabel, r.Category)
	if r.N2 {
		h += " · N2"
	}
	if t.Assigned != "" {
		h += telegram.Fmt(" · com %s", t.Assigned)
	}
	h += telegram.Fmt("\n👤 %s", r.Person)
	if r.Person != t.Account {
		h += telegram.Fmt(" (%s)", t.Account)
	}
	if t.Contact != "" {
		h += telegram.Fmt("\n☎️ %s", t.Contact)
	}
	h += telegram.Fmt("\n🕐 %s (%s)\n\n%s", r.When, r.Wait, telegram.ClipTo(t.Text, 900))
	e, known := where[t.MachineID]
	if facts := a.helpFacts(ctx, t, e, known); len(facts) > 0 {
		h += telegram.Fmt("\n\n🖥 <b>%s</b>", r.Machine)
		for _, f := range facts {
			h += telegram.Fmt("\n%s: %s", f.Label, telegram.ClipTo(f.Value, 120))
		}
	}
	if sum, level, top, err := a.helpDiagnosis(ctx, t); err != nil {
		fail(err)
		return
	} else if sum != "" {
		icon := map[string]string{diagnose.LevelError: "🔴", diagnose.LevelWarn: "🟡"}[level]
		h += telegram.Fmt("\n\n🩺 %s <b>%s</b>", cmp.Or(icon, "🟢"), sum)
		for i, f := range top {
			if i == tgHelpEvent {
				break
			}
			h += telegram.Fmt("\n• %s", f.Title)
		}
	}
	var hist []string
	for _, x := range evs {
		if x.Kind != helpdesk.Opened {
			line := fmt.Sprintf("%s %s", x.By, helpdesk.Past(x.Kind))
			if x.Text != "" {
				line += ": " + telegram.ClipTo(strings.Join(strings.Fields(x.Text), " "), 200)
			}
			hist = append(hist, line)
		}
	}
	if n := len(hist); n > 0 {
		h += "\n\n<b>Histórico</b>"
		for _, x := range hist[max(0, n-tgHelpEvent):] {
			h += telegram.Fmt("\n• %s", x)
		}
	}
	if a.publicURL != "" {
		h += "\n\n🔗 " + telegram.Link(strings.TrimRight(a.publicURL, "/")+r.Href, "Abrir no painel")
	}
	st, now := a.tgStateNow(), a.now()
	exp := now.Add(tgListTTL)
	var kb telegram.Keyboard
	for _, x := range helpdesk.Actions {
		if !helpdesk.Can(t, x.ID) || x.ID == helpdesk.Take && strings.EqualFold(t.Assigned, who) {
			continue
		}
		act := tgAction{Kind: tgHelpText, B: x.ID, ID: t.ID, Expires: exp, Label: fmt.Sprintf("%s: pedido nº %d, de %s\n%s", x.Label, t.ID, r.Person, r.Category)}
		op := "a:"
		if !x.Text {
			act.Kind, op = tgHelpNow, "m:"
		}
		icon := map[string]string{helpdesk.Take: "✋ ", helpdesk.Reply: "💬 ", helpdesk.Resolve: "✅ ", helpdesk.Note: "📝 ", helpdesk.Escalate: "⬆️ "}[x.ID]
		kb = append(kb, []telegram.Button{{Text: icon + x.Label, Data: op + st.put(act, now)}})
	}
	if known {
		tok := st.put(tgAction{Kind: tgShow, A: t.MachineID, Label: r.Machine, Expires: exp}, now)
		kb = append(kb, []telegram.Button{{Text: "🖥 Abrir o computador", Data: "m:" + tok}})
	}
	a.tgSend(ctx, c, chat, h, kb)
}

// tgHelpNowExecute: assumir ou devolver à fila, na hora; depois mostra o pedido como ficou.
func (a *api) tgHelpNowExecute(ctx context.Context, c *telegram.Client, l store.TelegramLink, chat int64, act tgAction) {
	if act.B != helpdesk.Take && act.B != helpdesk.Release {
		return // só as que não levam texto dispensam o código
	}
	t, refusal, err := a.helpAct(ctx, act.ID, act.B, l.Username, "")
	switch {
	case err != nil:
		a.logger.Error("Telegram: atender o pedido", "error", err, "pedido", act.ID)
		a.tgSend(ctx, c, chat, tgWarn("Erro ao gravar; nada mudou. Tente no painel."), nil)
		return
	case refusal != "":
		a.tgSend(ctx, c, chat, tgWarn("Nada mudou: "+refusal+"."), nil)
	default:
		a.auditTelegram(ctx, l.Username, l.Source, "ajuda.atender", t.MachineID, helpAuditText(act.ID, act.B, "")+" · "+tgViaTelegram)
	}
	a.tgHelpTicket(ctx, c, chat, l.Username, act.ID)
}

// tgHelpExecute: a ação com texto, já confirmada pelo código.
func (a *api) tgHelpExecute(ctx context.Context, l store.TelegramLink, act tgAction) string {
	t, refusal, err := a.helpAct(ctx, act.ID, act.B, l.Username, act.Note)
	switch {
	case err != nil:
		a.logger.Error("Telegram: atender o pedido", "error", err, "pedido", act.ID)
		return "Erro ao gravar; nada mudou. Tente no painel."
	case refusal != "":
		return "Nada mudou: " + refusal + "."
	}
	a.auditTelegram(ctx, l.Username, l.Source, "ajuda.atender", t.MachineID, helpAuditText(act.ID, act.B, act.Note)+" · "+tgViaTelegram)
	return fmt.Sprintf("Feito: %s %s o pedido nº %d.", l.Username, strings.TrimSuffix(helpdesk.Past(act.B), " ao N2"), act.ID)
}

// tgHelpChannel põe no canal os pedidos de ajuda novos, uma vez cada, com o botão que abre o
// pedido na conversa privada. Chamada sob a trava da passada (resultsMu).
func (a *api) tgHelpChannel(ctx context.Context, c *telegram.Client, chat string) error {
	if chat == "" || !a.tgChannelWants(alerts.KindHelp) {
		return nil
	}
	open, err := a.store.HelpTickets(ctx, store.HelpFilter{Open: true, Since: a.now().Add(-24 * time.Hour), Limit: 200})
	if err != nil || len(open) == 0 {
		return err
	}
	keys := make([]string, len(open))
	for i, t := range open {
		keys[i] = fmt.Sprintf("%s%d", tgHelpKey, t.ID)
	}
	sent, err := a.store.NotificationsSent(ctx, keys)
	if err != nil {
		return err
	}
	var where map[string]equip
	st, now := a.tgStateNow(), a.now()
	for i := len(open) - 1; i >= 0; i-- { // o mais antigo primeiro
		t := open[i]
		if sent[keys[i]] {
			continue
		}
		if t.State != protocol.HelpNew { // alguém já assumiu pelo painel
			if err := a.store.MarkNotificationsSent(ctx, []string{keys[i]}, now); err != nil {
				return err
			}
			continue
		}
		if where == nil {
			if where, err = a.equipByID(ctx); err != nil {
				return err
			}
		}
		r := a.helpRowOf(t, where)
		tok := st.put(tgAction{Kind: tgHelpShow, ID: t.ID, Label: fmt.Sprintf("Pedido nº %d", t.ID), Expires: now.Add(tgChannelTTL)}, now)
		text := "🙋 <b>Pedido de ajuda</b>\n" + tgHelpLine(r) + telegram.Fmt("\n\n%s", telegram.ClipTo(strings.Join(strings.Fields(t.Text), " "), 300))
		_, err := c.SendMessage(ctx, chat, text, telegram.Keyboard{{{Text: "Abrir e assumir", Data: "m:" + tok}}})
		a.tgNoteChannel(err)
		if err != nil {
			return err
		}
		if err := a.store.MarkNotificationsSent(ctx, []string{keys[i]}, now); err != nil {
			return err
		}
	}
	return nil
}
