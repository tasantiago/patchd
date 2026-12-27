package api

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/tasantiago/patchd/internal/alerts"
	"github.com/tasantiago/patchd/internal/diagnose"
	"github.com/tasantiago/patchd/internal/helpdesk"
	"github.com/tasantiago/patchd/internal/jobs"
	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/provision"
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
	// tgHelpEvKey: a linha do histórico já avisada (a resposta da pessoa, o encaminhado ao N2).
	tgHelpEvKey = "telegram:ajuda-linha:"
	// tgHelpLateKey: o lembrete do pedido que ninguém assumiu em helpLate.
	tgHelpLateKey = "telegram:ajuda-espera:"
	// tgHelpReturnKey: o lembrete do retorno combinado.
	tgHelpReturnKey = "telegram:ajuda-retorno:"
	tgHelpRecent    = 24 * time.Hour
)

// tgNoteWanted: a ação espera um texto antes do código (o motivo, a resposta): o que é, o verbo
// e os limites.
func tgNoteWanted(act tgAction) (what, verb string, least, most int, ok bool) {
	if act.Kind == tgMessageAct {
		return "Recado (aparece na tela da máquina)", "pedir", jobs.MinMessage, jobs.MaxMessage, true
	}
	if act.Kind == tgIsolate {
		return "Motivo do isolamento", "pedir", minIsolationReason, store.MaxIsolationReason, true
	}
	if act.Kind == tgMachineNote {
		return "Anotação da máquina (só a TI lê)", "anotar", 1, store.MaxNote, true
	}
	if act.Kind == tgPhoneNew {
		return "O que está acontecendo, com as palavras da pessoa", "abrir o pedido", protocol.MinHelpText, protocol.MaxHelpText, true
	}
	if act.Kind == tgMissingOpen {
		return "Onde, quando e quem avisou", "marcar", minCloseNote, store.MaxMissingNote, true
	}
	if act.Kind == tgMissingClose {
		return "O que aconteceu", "encerrar", minCloseNote, store.MaxMissingNote, true
	}
	if act.Kind == tgProvRevoke {
		return "Por que desfazer", "desfazer a autorização", minCloseNote, store.MaxMissingNote, true
	}
	if act.Kind == tgProvDeliver {
		return "Quem recebeu", "registrar a entrega", 3, provision.MaxReceiver, true
	}
	if act.Kind == tgNoticeNew {
		return "Aviso (todos leem na Central)", "publicar", protocol.MinNoticeText, protocol.MaxNoticeText, true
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
	switch {
	case r.ReturnDue:
		h += " · <b>retornar agora</b>"
	case r.Return != "":
		h += telegram.Fmt(" · retorno %s", r.Return)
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
	var answered map[int64]bool
	if err == nil {
		answered, err = a.helpAnswered(ctx, list)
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
	sortHelp(list, answered, a.now())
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
		if answered[t.ID] {
			h += " · 💬 <b>respondeu</b>"
		}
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
	if protocol.HelpOpen(t.State) {
		before, err := a.changedBefore(ctx, t)
		if err != nil {
			fail(err)
			return
		}
		h += tgBefore(before)
		lessons, err := a.helpLessons(ctx, t)
		if err != nil {
			fail(err)
			return
		}
		for i, x := range lessons[:min(len(lessons), 2)] {
			if i == 0 {
				h += "\n\n💡 <b>Já resolvido assim</b>"
			}
			h += telegram.Fmt("\n• %s <i>(nº %d, %s)</i>", telegram.ClipTo(x.Fix, 200), x.ID, cmp.Or(x.By, "TI"))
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
	if p, ok := helpdesk.PlaybookFor(t.Category); ok && known && protocol.HelpOpen(t.State) {
		list, err := a.quickFixesOf(ctx, t.MachineID)
		if err != nil {
			fail(err)
			return
		}
		for _, id := range p.Fixes[:min(len(p.Fixes), 2)] {
			if i := slices.IndexFunc(list, func(q jobs.QuickFix) bool { return q.ID == id }); i >= 0 {
				kb = append(kb, a.tgFixButton(e, list[i]))
			}
		}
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
	open, err := a.store.HelpTickets(ctx, store.HelpFilter{Open: true, Since: a.now().Add(-tgHelpRecent), Limit: 500})
	if err != nil || len(open) == 0 {
		return err
	}
	keys := make([]string, len(open))
	for i, t := range open {
		keys[i] = fmt.Sprintf("%s%d", tgHelpKey, t.ID)
	}
	sent, err := a.tgStateNow().sent.Sent(ctx, a.store, keys)
	if err != nil {
		return err
	}
	now := a.now()
	var fresh []helpdesk.Ticket
	var freshKeys, taken []string
	for i := len(open) - 1; i >= 0; i-- { // o mais antigo primeiro
		switch t := open[i]; {
		case sent[keys[i]]:
		case t.State != protocol.HelpNew: // alguém já assumiu pelo painel
			taken = append(taken, keys[i])
		default:
			fresh, freshKeys = append(fresh, t), append(freshKeys, keys[i])
		}
	}
	if len(taken) > 0 {
		if err := a.tgStateNow().sent.Mark(ctx, a.store, taken, now); err != nil {
			return err
		}
	}
	if len(fresh) == 0 {
		return nil
	}
	where, err := a.equipByID(ctx)
	if err != nil {
		return err
	}
	// Uma pane traz dezenas de pedidos de uma vez: um por mensagem afogaria o canal, e o Telegram
	// recusa mais de 20 por minuto num grupo.
	if len(fresh) > tgHelpBurst {
		if err := a.tgHelpBurstSend(ctx, c, chat, fresh, where); err != nil {
			return err
		}
		return a.tgStateNow().sent.Mark(ctx, a.store, freshKeys, now)
	}
	for i, t := range fresh {
		r := a.helpRowOf(t, where)
		head := telegram.HTML("🙋 <b>Pedido de ajuda</b>\n")
		if r.Suspicious { // possível golpe: toca mesmo no horário de silêncio
			head = "🚨 <b>Pedido de ajuda: algo suspeito</b>\n"
		}
		text := head + tgHelpLine(r) + telegram.Fmt("\n\n%s", telegram.ClipTo(strings.Join(strings.Fields(t.Text), " "), 300))
		if err := a.tgChannelSend(ctx, c, chat, text, a.tgHelpOpenButton(t.ID, "Abrir e assumir", tgChannelTTL), r.Suspicious); err != nil {
			return err
		}
		if err := a.tgStateNow().sent.Mark(ctx, a.store, []string{freshKeys[i]}, now); err != nil {
			return err
		}
	}
	return nil
}

// tgHelpBurst: até quantos pedidos novos, numa passada, saem um por mensagem.
const tgHelpBurst = 4

// tgHelpBurstSend junta muitos pedidos novos numa mensagem: quantos de cada assunto e os primeiros,
// com os suspeitos na frente.
func (a *api) tgHelpBurstSend(ctx context.Context, c *telegram.Client, chat string, fresh []helpdesk.Ticket, where map[string]equip) error {
	suspicious := func(t helpdesk.Ticket) bool { return t.Category == helpdesk.Suspicious }
	slices.SortStableFunc(fresh, func(x, y helpdesk.Ticket) int { return btoi(suspicious(y)) - btoi(suspicious(x)) })
	h := telegram.Fmt("🙋 <b>%d pedidos de ajuda novos</b>\n", len(fresh))
	if suspicious(fresh[0]) {
		h = telegram.Fmt("🚨 <b>%d pedidos de ajuda novos, com algo suspeito</b>\n", len(fresh))
	}
	count := map[string]int{}
	for _, t := range fresh {
		count[t.Category]++
	}
	var parts []string
	for _, k := range protocol.HelpCategories {
		if n := count[k.ID]; n > 0 {
			parts = append(parts, fmt.Sprintf("%s: %d", k.Label, n))
		}
	}
	list, kb := a.tgHelpTicketList(fresh, where)
	return a.tgChannelSend(ctx, c, chat, h+telegram.Fmt("<i>%s</i>\n", strings.Join(parts, " · "))+list, kb, suspicious(fresh[0]))
}

// tgHelpTicketList: os primeiros pedidos, cada um com o botão que o abre.
func (a *api) tgHelpTicketList(list []helpdesk.Ticket, where map[string]equip) (h telegram.HTML, kb telegram.Keyboard) {
	for i, t := range list {
		if i == tgHelpList {
			return h + telegram.Fmt("\n<i>… e mais %d no painel</i>", len(list)-i), kb
		}
		r := a.helpRowOf(t, where)
		h += "\n• " + tgHelpLine(r)
		kb = append(kb, a.tgHelpOpenButton(t.ID, telegram.ClipTo(fmt.Sprintf("nº %d · %s", t.ID, r.Person), 60), tgChannelTTL)...)
	}
	return h, kb
}

// tgHelpOpenButton: o botão que abre o pedido na conversa privada.
func (a *api) tgHelpOpenButton(id int64, label string, ttl time.Duration) telegram.Keyboard {
	now := a.now()
	tok := a.tgStateNow().put(tgAction{Kind: tgHelpShow, ID: id, Label: fmt.Sprintf("Pedido nº %d", id), Expires: now.Add(ttl)}, now)
	return telegram.Keyboard{{{Text: label, Data: "m:" + tok}}}
}

// tgPrivateOf: a conversa privada de quem atende, se a conta tem o Telegram vinculado e vale hoje.
func (a *api) tgPrivateOf(ctx context.Context, links []store.TelegramLink, username string) (int64, error) {
	for _, l := range links {
		if username == "" || !strings.EqualFold(l.Username, username) || l.TelegramID == 0 {
			continue
		}
		if _, refusal, err := a.tgAccount(ctx, l.TelegramID); err != nil {
			return 0, err
		} else if refusal == "" {
			return l.TelegramID, nil
		}
	}
	return 0, nil
}

// tgHelpNews avisa o que mudou nos pedidos: a resposta de quem pediu, no privado de quem atende
// (sem o Telegram dele, no canal); o encaminhado ao N2 e o que ninguém assumiu em uma hora, no
// canal. Uma vez cada. Chamada sob a trava da passada (resultsMu).
func (a *api) tgHelpNews(ctx context.Context, c *telegram.Client, chat string) error {
	channel := chat != "" && a.tgChannelWants(alerts.KindHelp)
	now := a.now()
	evs, err := a.store.HelpEventsOf(ctx, []string{helpdesk.Answer, helpdesk.Photo, helpdesk.Unsolved, helpdesk.Cancel, helpdesk.Escalate, helpdesk.Rated}, now.Add(-tgHelpRecent), 500)
	if err != nil {
		return err
	}
	keys := make([]string, len(evs))
	for i, e := range evs {
		keys[i] = fmt.Sprintf("%s%d", tgHelpEvKey, e.ID)
	}
	sent := map[string]bool{}
	if len(keys) > 0 {
		if sent, err = a.tgStateNow().sent.Sent(ctx, a.store, keys); err != nil {
			return err
		}
	}
	var where map[string]equip
	var links []store.TelegramLink
	load := func() (err error) {
		if where == nil {
			if where, err = a.equipByID(ctx); err == nil {
				links, err = a.store.TelegramLinks(ctx)
			}
		}
		return err
	}
	for i, e := range evs {
		if sent[keys[i]] {
			continue
		}
		t, _, ok, err := a.store.HelpTicket(ctx, e.TicketID)
		if err != nil {
			return err
		}
		if ok {
			if err := load(); err != nil {
				return err
			}
			if err := a.tgHelpEvent(ctx, c, chat, channel, t, e, where, links); err != nil {
				return err
			}
		}
		if err := a.tgStateNow().sent.Mark(ctx, a.store, []string{keys[i]}, now); err != nil {
			return err
		}
	}
	if err := a.tgHelpHandovers(ctx, c, chat, channel); err != nil {
		return err
	}
	if err := a.tgHelpCallbacks(ctx, c, chat, channel); err != nil {
		return err
	}
	if !channel {
		return nil
	}
	if err := a.tgHelpClusters(ctx, c, chat); err != nil {
		return err
	}
	return a.tgHelpLate(ctx, c, chat)
}

// tgHelpEvent manda o aviso de uma linha do histórico, se ainda interessa a alguém.
func (a *api) tgHelpEvent(ctx context.Context, c *telegram.Client, chat string, channel bool, t helpdesk.Ticket, e helpdesk.Event, where map[string]equip, links []store.TelegramLink) error {
	r := a.helpRowOf(t, where)
	quote := telegram.Fmt("\n\n%s", telegram.ClipTo(strings.Join(strings.Fields(e.Text), " "), 300))
	if e.Kind == helpdesk.Escalate {
		if !channel || t.Level != 2 || t.State != protocol.HelpNew { // já voltou, já assumiram
			return nil
		}
		text := "⬆️ <b>Encaminhado ao N2</b>\n" + tgHelpLine(r) + quote + telegram.Fmt("\n<i>%s</i>", e.By)
		return a.tgChannelSend(ctx, c, chat, text, a.tgHelpOpenButton(t.ID, "Abrir e assumir", tgChannelTTL), false)
	}
	if e.Kind == helpdesk.Rated && t.Rating != protocol.HelpBad {
		return nil // o elogio fica no pedido e nos números
	}
	head := telegram.HTML("💬 <b>A pessoa respondeu</b>")
	switch e.Kind {
	case helpdesk.Photo: // a imagem não vai para o Telegram: mostra o trabalho de alguém
		head, quote = "🖼 <b>A pessoa mandou uma foto da tela</b>", "\n\nVeja no painel, na página do pedido."
	case helpdesk.Rated:
		head = "👎 <b>A pessoa não gostou do atendimento</b>"
	case helpdesk.Unsolved:
		head = "↩️ <b>Não resolveu: o pedido voltou</b>"
	case helpdesk.Cancel:
		head, quote = "✅ <b>A pessoa encerrou: já resolveu</b>", ""
	}
	to, err := a.tgPrivateOf(ctx, links, t.Assigned)
	if err != nil {
		return err
	}
	if to != 0 {
		_, err := c.SendMessage(ctx, fmt.Sprint(to), head+"\n"+tgHelpLine(r)+quote, a.tgHelpOpenButton(t.ID, "Abrir o pedido", tgListTTL))
		var ae *telegram.APIError
		if !errors.As(err, &ae) || ae.Code != 400 && ae.Code != 403 {
			return err
		}
		// 400 e 403: a conversa não existe mais; vai para o canal
	}
	if !channel || e.Kind == helpdesk.Cancel || !protocol.HelpOpen(t.State) {
		return nil
	}
	return a.tgChannelSend(ctx, c, chat, head+"\n"+tgHelpLine(r)+quote, a.tgHelpOpenButton(t.ID, "Abrir o pedido", tgChannelTTL), false)
}

// tgHelpLate: um lembrete, num aviso só, dos pedidos que ninguém assumiu em helpLate.
func (a *api) tgHelpLate(ctx context.Context, c *telegram.Client, chat string) error {
	now := a.now()
	open, err := a.store.HelpTickets(ctx, store.HelpFilter{Open: true, Since: now.Add(-tgHelpRecent), Limit: 200})
	if err != nil {
		return err
	}
	open = slices.DeleteFunc(open, func(t helpdesk.Ticket) bool {
		return t.State != protocol.HelpNew || now.Sub(t.CreatedAt) < helpLate || now.Sub(t.UpdatedAt) < helpLate
	})
	if len(open) == 0 {
		return nil
	}
	keys := make([]string, len(open))
	for i, t := range open {
		keys[i] = fmt.Sprintf("%s%d", tgHelpLateKey, t.ID)
	}
	sent, err := a.tgStateNow().sent.Sent(ctx, a.store, keys)
	if err != nil {
		return err
	}
	var late []helpdesk.Ticket
	var fresh []string
	for i, t := range open {
		if !sent[keys[i]] {
			late, fresh = append(late, t), append(fresh, keys[i])
		}
	}
	if len(late) == 0 {
		return nil
	}
	where, err := a.equipByID(ctx)
	if err != nil {
		return err
	}
	slices.SortStableFunc(late, func(x, y helpdesk.Ticket) int { return x.CreatedAt.Compare(y.CreatedAt) })
	list, kb := a.tgHelpTicketList(late, where)
	h := telegram.HTML("⏰ <b>Ninguém assumiu em uma hora</b>\n") + list
	if err := a.tgChannelSend(ctx, c, chat, h, kb, false); err != nil {
		return err
	}
	return a.tgStateNow().sent.Mark(ctx, a.store, fresh, now)
}
