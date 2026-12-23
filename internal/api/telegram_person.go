package api

import (
	"context"
	"strings"

	"github.com/tasantiago/patchd/internal/diagnose"
	"github.com/tasantiago/patchd/internal/telegram"
	"github.com/tasantiago/patchd/internal/texto"
)

// /pessoa no robô (docs/quem-ligou.md): quem ligou está em que computador? É a página do painel, numa
// mensagem, com os botões do computador.

const (
	tgPerson     = "pessoa" // o botão de uma pessoa na lista (A: a conta)
	tgPersonList = 8
)

// tgPersonCommand: /pessoa NOME.
func (a *api) tgPersonCommand(ctx context.Context, c *telegram.Client, chat int64, arg string) {
	arg = strings.TrimSpace(texto.Clip(arg, maxSearchLen))
	if arg == "" {
		a.tgSend(ctx, c, chat, "👤 <b>Quem está ligando?</b>\nMande /pessoa e um pedaço do nome ou da conta. Ex.: "+telegram.Code("/pessoa maria conc"), nil)
		return
	}
	hits, more, err := a.findPeople(ctx, arg)
	switch {
	case err != nil:
		a.logger.Error("Telegram: procurar a pessoa", "error", err)
		a.tgSend(ctx, c, chat, tgWarn("Não deu para procurar agora; tente de novo em instantes."), nil)
		return
	case len(hits) == 0:
		a.tgSend(ctx, c, chat, telegram.Fmt("Ninguém com “%s”. O patchd conhece quem usou um computador com agente nos últimos 180 dias, com a conta do domínio.", arg), nil)
		return
	case len(hits) == 1:
		a.tgSendPerson(ctx, c, chat, hits[0].Account)
		return
	}
	st, now := a.tgStateNow(), a.now()
	var kb telegram.Keyboard
	for _, h := range hits[:min(len(hits), tgPersonList)] {
		mark := "⚪ "
		if h.Live {
			mark = "🟢 "
		}
		text := mark + h.Name
		if at, _, ok := strings.Cut(h.Where, ", "); ok {
			text += " · " + at
		}
		tok := st.put(tgAction{Kind: tgPerson, A: h.Account, Label: h.Name, Expires: now.Add(tgListTTL)}, now)
		kb = append(kb, []telegram.Button{{Text: telegram.ClipTo(text, 60), Data: "m:" + tok}})
	}
	h := telegram.HTML("👤 <b>Quem está ligando?</b>")
	if more || len(hits) > tgPersonList {
		h += "\n" + tgHint("Há mais gente com esse nome: escreva mais um pedaço.")
	}
	a.tgSend(ctx, c, chat, h, kb)
}

// tgSendPerson: onde ela está, a conta e os computadores, com os botões do principal.
func (a *api) tgSendPerson(ctx context.Context, c *telegram.Client, chat int64, account string) {
	v, found, err := a.personData(ctx, account)
	if err != nil {
		a.logger.Error("Telegram: ler o que se sabe da pessoa", "error", err)
		a.tgSend(ctx, c, chat, tgWarn("Não deu para ler agora; tente de novo em instantes."), nil)
		return
	}
	if !found {
		a.tgSend(ctx, c, chat, "Essa pessoa não aparece mais em nenhum computador.", nil)
		return
	}
	h := "👤 " + telegram.B(v.Name) + "\n" + telegram.Code(v.Account)
	for _, m := range v.Now {
		mark := telegram.HTML("⚪")
		if m.Live {
			mark = "🟢"
		}
		h += "\n" + mark + " " + telegram.B(m.Name)
		for _, s := range []string{m.Place, m.Seen, m.Session} {
			if s != "" {
				h += telegram.Fmt(" · %s", s)
			}
		}
	}
	if len(v.Now) == 0 {
		h += "\n⚪ Em nenhum computador agora"
		if v.Main != nil {
			h += telegram.Fmt("; o último foi o <b>%s</b>, em %s", v.Main.Name, v.Main.Last)
		}
	}
	bad := 0
	for _, f := range v.Found {
		if f.Level == diagnose.LevelError || f.Level == diagnose.LevelWarn {
			h += "\n" + tgWarn(f.Title)
			bad++
		}
	}
	if bad == 0 && len(v.Found) > 0 {
		h += "\n✅ Conta em ordem"
	}
	if v.FoundIn != "" {
		h += "\n" + tgHint(v.FoundIn)
	}
	if len(v.Asks) > 0 {
		h += telegram.Fmt("\n🛒 Pediu pela Central %s: %s (%s)", v.Asks[0].When, v.Asks[0].What, v.Asks[0].State)
	}
	var kb telegram.Keyboard
	if v.Main != nil {
		st, now := a.tgStateNow(), a.now()
		put := func(kind, id, label string) string {
			return "m:" + st.put(tgAction{Kind: kind, A: id, Label: label, Expires: now.Add(tgListTTL)}, now)
		}
		kb = append(kb, []telegram.Button{{Text: telegram.ClipTo("🖥 Abrir o "+v.Main.Name, 60), Data: put(tgShow, v.Main.ID, v.Main.Name)}},
			[]telegram.Button{{Text: "📋 Resumo para o chamado", Data: put(tgTicketText, v.Main.ID, v.Main.Name)}})
		for _, m := range append(v.Now[min(1, len(v.Now)):], v.Others...) {
			if m.ID != v.Main.ID && len(kb) < 5 {
				kb = append(kb, []telegram.Button{{Text: telegram.ClipTo("🖥 "+m.Name+" · "+m.Seen, 60), Data: put(tgShow, m.ID, m.Name)}})
			}
		}
	}
	a.tgSend(ctx, c, chat, h, kb)
}
