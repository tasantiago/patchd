package api

import (
	"context"
	"fmt"
	"strings"

	"github.com/tasantiago/patchd/internal/helpdesk"
	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/store"
	"github.com/tasantiago/patchd/internal/telegram"
	"github.com/tasantiago/patchd/internal/texto"
)

// /pedido no robô (docs/pedir-ajuda.md): quem é parado no corredor registra o pedido ali mesmo. É o
// "Pedido por telefone" do painel, com as mesmas regras.

const (
	tgPhonePick = "pedido-assunto" // a pessoa escolhida (A: o computador, B: a conta): pergunta o assunto
	tgPhoneNew  = "pedido-novo"    // o assunto escolhido (ID: a posição em HelpCategories): texto e código
	tgPhoneList = 8
)

// tgPhoneCommand: /pedido NOME.
func (a *api) tgPhoneCommand(ctx context.Context, c *telegram.Client, chat int64, arg string) {
	arg = strings.TrimSpace(texto.Clip(arg, maxSearchLen))
	if arg == "" {
		a.tgSend(ctx, c, chat, "☎️ <b>Pedido por quem falou com você</b>\nMande /pedido e um pedaço do nome da pessoa ou do computador. Ex.: "+telegram.Code("/pedido maria conc"), nil)
		return
	}
	rows, more, err := a.findCallers(ctx, arg)
	if err != nil {
		a.logger.Error("Telegram: procurar quem pediu", "error", err)
		a.tgSend(ctx, c, chat, tgWarn("Não deu para procurar agora; tente de novo em instantes."), nil)
		return
	}
	if len(rows) == 0 {
		a.tgSend(ctx, c, chat, telegram.Fmt("Ninguém com “%s” nos computadores do patchd. Sem o computador, abra pelo painel: Pedidos de ajuda › Pedido por telefone.", arg), nil)
		return
	}
	st, now := a.tgStateNow(), a.now()
	var kb telegram.Keyboard
	more = more || len(rows) > tgPhoneList
	for _, r := range rows[:min(len(rows), tgPhoneList)] {
		who := r.Person
		if who == "" {
			who = "sem ninguém conhecido"
		}
		tok := st.put(tgAction{Kind: tgPhonePick, A: r.MachineID, B: r.Account, Label: "Pedido de " + who, Expires: now.Add(tgListTTL)}, now)
		kb = append(kb, []telegram.Button{{Text: telegram.ClipTo(who+" · "+r.Machine, 60), Data: "m:" + tok}})
	}
	h := telegram.HTML("☎️ <b>Quem falou com você?</b>")
	if more {
		h += "\n" + tgHint("Há mais gente com esse nome: escreva mais um pedaço.")
	}
	a.tgSend(ctx, c, chat, h, kb)
}

// tgPhoneMenu: a pessoa escolhida; falta o assunto.
func (a *api) tgPhoneMenu(ctx context.Context, c *telegram.Client, chat int64, act tgAction) {
	var v phoneView
	found, err := a.phoneChoose(ctx, &v, act.A, act.B)
	switch {
	case err != nil:
		a.logger.Error("Telegram: ler o computador de quem pediu", "error", err, "machine_id", act.A)
		a.tgSend(ctx, c, chat, tgWarn("Não deu para ler o computador agora; tente de novo em instantes."), nil)
		return
	case !found:
		a.tgSend(ctx, c, chat, "O computador não está mais no inventário.", nil)
		return
	case v.Chosen.Account == "":
		a.tgSend(ctx, c, chat, telegram.Fmt("Ninguém conhecido em <b>%s</b>. Abra pelo painel, em Pedido por telefone, com o nome da pessoa.", v.Chosen.Machine), nil)
		return
	}
	h := telegram.Fmt("☎️ <b>%s</b>\n%s", v.Chosen.Person, v.Chosen.Machine)
	if v.Chosen.Place != "" {
		h += telegram.Fmt(" · %s", v.Chosen.Place)
	}
	h += telegram.Fmt(" · %s\n", v.Chosen.Seen)
	for _, o := range v.Open {
		h += telegram.Fmt("\n⚠️ Já há o pedido <b>nº %d</b>, de %s: %s", o.ID, o.Person, telegram.ClipTo(strings.Join(strings.Fields(o.Text), " "), 80))
	}
	st, now := a.tgStateNow(), a.now()
	var kb telegram.Keyboard
	for i, k := range protocol.HelpCategories {
		label := fmt.Sprintf("Pedido de %s, em %s\n%s", v.Chosen.Person, v.Chosen.Machine, k.Label)
		tok := st.put(tgAction{Kind: tgPhoneNew, A: act.A, B: v.Chosen.Account, ID: int64(i), Label: label, Expires: now.Add(tgListTTL)}, now)
		b := telegram.Button{Text: k.Label, Data: "a:" + tok}
		if n := len(kb); n > 0 && len(kb[n-1]) == 1 && len([]rune(kb[n-1][0].Text)) < 26 && len([]rune(k.Label)) < 26 {
			kb[n-1] = append(kb[n-1], b)
		} else {
			kb = append(kb, []telegram.Button{b})
		}
	}
	a.tgSend(ctx, c, chat, h+"\n<b>Sobre o que é?</b>", kb)
}

// tgPhoneAsk: o que perguntar a quem está na sua frente, no pedido do texto.
func tgPhoneAsk(act tgAction) (h telegram.HTML) {
	if act.Kind != tgPhoneNew || act.ID < 0 || act.ID >= int64(len(protocol.HelpCategories)) {
		return ""
	}
	for _, q := range protocol.HelpAsks(protocol.HelpCategories[act.ID].ID) {
		h += telegram.Fmt("\n• %s", q.Ask)
	}
	if h != "" {
		h = "\nPergunte:" + h
	}
	return h
}

// tgPhoneExecute abre o pedido, já com o texto e o código.
func (a *api) tgPhoneExecute(ctx context.Context, l store.TelegramLink, act tgAction) string {
	if act.ID < 0 || act.ID >= int64(len(protocol.HelpCategories)) {
		return "Nada mudou: escolha o assunto de novo."
	}
	var v phoneView
	found, err := a.phoneChoose(ctx, &v, act.A, act.B)
	switch {
	case err != nil:
		a.logger.Error("Telegram: ler o computador de quem pediu", "error", err, "machine_id", act.A)
		return "Erro ao abrir o pedido; nada mudou. Tente no painel."
	case !found:
		return "Nada mudou: o computador não está mais no inventário."
	case v.Chosen.Account == "":
		return "Nada mudou: esta pessoa não está mais neste computador."
	}
	f := phoneForm{Person: v.Chosen.Person, Category: protocol.HelpCategories[act.ID].ID, Text: protocol.CleanText(act.Note)}
	if why := f.check(v.Chosen.Account); why != "" {
		return "Nada mudou: " + why + "."
	}
	n, err := a.store.CreateHelpTicket(ctx, helpdesk.Ticket{MachineID: act.A, Account: v.Chosen.Account, Person: f.Person, Category: f.Category, Text: f.Text, CreatedAt: a.now(), OpenedBy: l.Username})
	if err != nil {
		a.logger.Error("Telegram: guardar o pedido", "error", err, "machine_id", act.A)
		return "Erro ao abrir o pedido; nada mudou. Tente no painel."
	}
	a.logger.Info("pedido por telefone", "pedido", n, "machine_id", act.A, "assunto", f.Category, "username", l.Username, "via", "telegram")
	a.auditTelegram(ctx, l.Username, l.Source, "ajuda.telefone", act.A, fmt.Sprintf("pedido %d · %s · %s", n, protocol.HelpCategoryLabel(f.Category), tgViaTelegram))
	a.chromeStale()
	out := fmt.Sprintf("Pedido nº %d aberto, com você.", n)
	if _, refusal, err := a.helpAct(ctx, n, helpdesk.Take, l.Username, ""); err != nil || refusal != "" {
		a.logger.Warn("Telegram: o pedido aberto não foi assumido", "pedido", n, "motivo", refusal, "error", err)
		out = fmt.Sprintf("Pedido nº %d aberto, na fila: não deu para assumir agora.", n)
	}
	if v.CanDiag {
		if _, _, refusal, err := a.requestDiagnosis(ctx, act.A, fmt.Sprintf("pedido de ajuda nº %d", n)); err != nil || refusal != "" {
			a.logger.Warn("Telegram: diagnóstico do pedido não pedido", "pedido", n, "motivo", refusal, "error", err)
		} else {
			out += " O diagnóstico do computador entra nele em instantes."
		}
	}
	a.tgKickResults()
	return out + " /atendimentos mostra."
}
