package api

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/tasantiago/patchd/internal/alerts"
	"github.com/tasantiago/patchd/internal/identity"
	"github.com/tasantiago/patchd/internal/store"
	"github.com/tasantiago/patchd/internal/telegram"
)

// Os registros recusados pelo robô (docs/registros-recusados.md): o aviso no canal com o botão que renova o token, e o /registros. Renovar é do
// administrador, com a confirmação e o código do autenticador, como aprovar.

const tgRenew = "renovar-token"

// tgEnrollAlerts manda ao canal quem não consegue se registrar e o token em uso que vai vencer.
func (a *api) tgEnrollAlerts(ctx context.Context, c *telegram.Client, chat string) error {
	if !a.tgChannelWants(alerts.KindEnroll) {
		return nil
	}
	sent := &a.tgStateNow().sent
	list, err := alerts.EnrollNotices(ctx, a.store, func(keys []string) (map[string]bool, error) { return sent.Sent(ctx, a.store, keys) }, a.now().UTC())
	if err != nil || len(list) == 0 {
		return err
	}
	btn, err := a.tgRenewButtons(ctx, tgChannelTTL)
	if err != nil {
		return err
	}
	for _, n := range list {
		var kb telegram.Keyboard
		if b, ok := btn[n.TokenID]; ok {
			kb = telegram.Keyboard{{b}}
		}
		text := telegram.Fmt("🔑 <b>%s</b>\n\n%s", n.Subject, n.Body)
		if a.publicURL != "" {
			text += "\n\n🔗 " + telegram.Link(strings.TrimRight(a.publicURL, "/")+n.Path, "Abrir no painel")
		}
		if _, err := a.tgChannelPost(ctx, c, chat, text, kb, false); err != nil {
			return err
		}
		if err := sent.Mark(ctx, a.store, n.Keys, a.now()); err != nil {
			return err
		}
	}
	return nil
}

// tgRenewButtons: o botão de renovar cada token que pode ser renovado.
func (a *api) tgRenewButtons(ctx context.Context, ttl time.Duration) (map[int64]telegram.Button, error) {
	tokens, err := a.store.EnrollmentTokens(ctx)
	if err != nil {
		return nil, err
	}
	refused, err := a.store.RefusedEnrollments(ctx)
	if err != nil {
		return nil, err
	}
	waiting := map[int64]int{}
	for _, r := range refused {
		waiting[r.TokenID]++
	}
	out := map[int64]telegram.Button{}
	for _, t := range tokens {
		if !t.Renewable() {
			continue
		}
		_, hours := renewTTLs(t)
		label := tokenTitle(t) + "\nVale por mais " + hoursLabel(hours)
		if n := renewUses(t, waiting[t.ID]); n > 0 {
			label += fmt.Sprintf(", para mais %d %s", n, plural(n, "computador", "computadores"))
		}
		label += ". O instalador continua o mesmo."
		tok := a.tgStateNow().put(tgAction{Kind: tgRenew, ID: t.ID, Label: label, Expires: a.now().Add(ttl)}, a.now())
		out[t.ID] = telegram.Button{Text: fmt.Sprintf("🔑 Renovar o token %d", t.ID), Data: "a:" + tok}
	}
	return out, nil
}

// tokenTitle: o token como a equipe o reconhece.
func tokenTitle(t identity.EnrollmentToken) string {
	s := fmt.Sprintf("Token %d", t.ID)
	if t.Note != "" {
		s += " · " + t.Note
	}
	return s
}

// tgEnrollCommand: /registros.
func (a *api) tgEnrollCommand(ctx context.Context, c *telegram.Client, chat int64) {
	fail := func(err error) {
		a.logger.Error("Telegram: registros recusados", "error", err)
		a.tgSend(ctx, c, chat, tgWarn("Não deu para ler os registros agora; tente de novo em instantes."), nil)
	}
	refused, err := a.store.RefusedEnrollments(ctx)
	if err != nil {
		fail(err)
		return
	}
	tokens, err := a.store.EnrollmentTokens(ctx)
	if err != nil {
		fail(err)
		return
	}
	if len(refused) == 0 {
		a.tgSend(ctx, c, chat, "✨ Todo computador que tentou se registrar conseguiu.", nil)
		return
	}
	btn, err := a.tgRenewButtons(ctx, tgListTTL)
	if err != nil {
		fail(err)
		return
	}
	h, kb := telegram.HTML("🔑 <b>Computadores que não conseguem se registrar</b>"), telegram.Keyboard{}
	for i, g := range a.refusedGroups(refused, tokens) {
		if i == tgListOthers {
			h += "\n\n" + tgHint("Há mais, no painel.")
			break
		}
		h += telegram.Fmt("\n\n<b>%s</b> · %s\n%d %s: %s\n<i>%s</i>", g.Title, g.State, g.N, plural(g.N, "computador", "computadores"), g.Names, g.Advice)
		if b, ok := btn[g.ID]; ok && g.Renew != nil {
			kb = append(kb, []telegram.Button{b})
		}
	}
	if a.publicURL != "" {
		h += "\n\n🔗 " + telegram.Link(strings.TrimRight(a.publicURL, "/")+agentTab+"#recusados", "Abrir no painel")
	}
	a.tgSend(ctx, c, chat, h, kb)
}

// tgRenewExecute renova o token com o prazo de costume.
func (a *api) tgRenewExecute(ctx context.Context, l store.TelegramLink, id int64) string {
	tokens, err := a.store.EnrollmentTokens(ctx)
	if err == nil {
		var refused []identity.RefusedEnrollment
		if refused, err = a.store.RefusedEnrollments(ctx); err == nil {
			for _, t := range tokens {
				if t.ID == id {
					return a.tgRenewToken(ctx, l, t, refused)
				}
			}
			return "Não renovado: o token não existe mais."
		}
	}
	a.logger.Error("Telegram: renovar o token", "error", err, "token_id", id)
	return "Erro ao renovar; nada mudou. Tente no painel."
}

func (a *api) tgRenewToken(ctx context.Context, l store.TelegramLink, t identity.EnrollmentToken, refused []identity.RefusedEnrollment) string {
	waiting := 0
	for _, r := range refused {
		if r.TokenID == t.ID {
			waiting++
		}
	}
	_, hours := renewTTLs(t)
	got, problem, err := a.renewToken(ctx, t.ID, hours, renewUses(t, waiting))
	switch {
	case err != nil:
		a.logger.Error("Telegram: renovar o token", "error", err, "token_id", t.ID)
		return "Erro ao renovar; nada mudou. Tente no painel."
	case problem != "":
		return "Não renovado: o token foi revogado, ou já serviu ao único computador que podia. Crie outro no painel."
	}
	a.logger.Info("token de registro renovado", "token_id", t.ID, "mais", got.More, "expires_at", got.Expires.Format(time.RFC3339), "username", l.Username, "via", "telegram")
	a.auditTelegram(ctx, l.Username, l.Source, "token.renovar", fmt.Sprintf("token %d", t.ID), got.Detail()+" · "+tgViaTelegram)
	s := "Renovado por " + l.Username + ". Vale até " + a.expiry(got.Expires) + "."
	if waiting > 0 {
		s += " O Windows que já tem o agente entra sozinho em até 5 minutos; os outros, quando o instalador rodar de novo."
	}
	return s
}
