package api

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/tasantiago/patchd/internal/panel"
	"github.com/tasantiago/patchd/internal/telegram"
)

// O canal dos avisos (docs/telegram.md): o resumo diário das pendências, o que está ligado para
// o canal e o resultado dos envios (a aba Telegram mostra se o canal recebe).

// TelegramDigestKey: os horários do resumo das pendências no canal.
const TelegramDigestKey = "PATCHD_TELEGRAM_RESUMO"

// TelegramDigestDefault: o resumo sai às 8h (no fuso do painel), se houver o que aprovar.
const TelegramDigestDefault = "08:00"

// tgDigestLate: depois disso, o horário perdido (servidor fora do ar) não manda mais o resumo.
const tgDigestLate = 2 * time.Hour

// ParseTelegramDigest lê os horários ("08:00" ou "08:00,14:00", até 6; "desligado": nenhum) e
// devolve os minutos do dia, em ordem.
func ParseTelegramDigest(v string) ([]int, error) {
	v = strings.TrimSpace(strings.ToLower(v))
	if v == "" || v == "desligado" || v == "off" || v == "não" {
		return nil, nil
	}
	var out []int
	for _, p := range strings.Split(v, ",") {
		p = strings.TrimSpace(p)
		h, m, ok := strings.Cut(p, ":")
		hh, err1 := strconv.Atoi(h)
		mm, err2 := strconv.Atoi(m)
		if !ok || err1 != nil || err2 != nil || hh < 0 || hh > 23 || mm < 0 || mm > 59 || len(m) != 2 {
			return nil, fmt.Errorf("horário %q: use HH:MM (ex.: 08:00), separados por vírgula, ou \"desligado\"", p)
		}
		if t := hh*60 + mm; !slices.Contains(out, t) {
			out = append(out, t)
		}
	}
	if len(out) > 6 {
		return nil, errors.New("até 6 horários por dia")
	}
	slices.Sort(out)
	return out, nil
}

// FormatTelegramDigest: os horários como a tela mostra.
func FormatTelegramDigest(mins []int) string {
	if len(mins) == 0 {
		return "desligado"
	}
	s := make([]string, len(mins))
	for i, m := range mins {
		s[i] = fmt.Sprintf("%02d:%02d", m/60, m%60)
	}
	return strings.Join(s, ",")
}

// tgChannelWants: o aviso está ligado para o canal (sem a lista, o padrão do Telegram).
func (a *api) tgChannelWants(kind string) bool {
	k, ok := a.tg.(interface{ Kinds() []string })
	if !ok {
		return true
	}
	return slices.Contains(k.Kinds(), kind)
}

// tgNoteChannel guarda o resultado de um envio ao canal, para a aba Telegram.
func (a *api) tgNoteChannel(err error) {
	if n, ok := a.tg.(interface{ NoteChannel(error, time.Time) }); ok {
		n.NoteChannel(err, a.now())
	}
}

// tgDigestTimes: os horários do resumo de agora.
func (a *api) tgDigestTimes() []int {
	v := TelegramDigestDefault
	if a.params != nil {
		v = a.params.Value(TelegramDigestKey)
	}
	mins, err := ParseTelegramDigest(v)
	if err != nil {
		mins, _ = ParseTelegramDigest(TelegramDigestDefault)
	}
	return mins
}

// tgLocation: o fuso do painel (o resumo sai às 8h de quem atende, não às 8h UTC).
func (a *api) tgLocation() *time.Location {
	if tz := a.tz(); tz != "" {
		if loc, err := time.LoadLocation(tz); err == nil {
			return loc
		}
	}
	return time.Local
}

// tgDigest manda o resumo das pendências no canal, uma vez por horário (a chave do horário fica
// em notifications: um segundo servidor, ou o robô reiniciado, não repete). Sem nada esperando,
// não manda (e o horário conta como feito).
func (a *api) tgDigest(ctx context.Context, c *telegram.Client, chat string) error {
	loc := a.tgLocation()
	now := a.now().In(loc)
	for _, m := range a.tgDigestTimes() {
		slot := time.Date(now.Year(), now.Month(), now.Day(), m/60, m%60, 0, 0, loc)
		if now.Before(slot) || now.Sub(slot) > tgDigestLate {
			continue
		}
		key := "telegram:resumo:" + slot.Format("2006-01-02T15:04")
		sent, err := a.tgStateNow().sent.Sent(ctx, a.store, []string{key})
		if err != nil {
			return err
		}
		if sent[key] {
			continue
		}
		d := tgPostData{Head: slot.Format("02/01 15:04")}
		text, kb, err := a.tgDigestText(ctx, d.Head)
		if err != nil {
			return err
		}
		if kb != nil {
			m, err := a.tgChannelPost(ctx, c, chat, text, kb, false)
			if err != nil {
				return err
			}
			d.Text = string(text)
			a.tgKeepPost(ctx, m, tgPostDigest, d)
		}
		if err := a.tgStateNow().sent.Mark(ctx, a.store, []string{key}, a.now()); err != nil {
			return err
		}
	}
	return nil
}

// telegramChannelView: o quadro do canal na aba Telegram.
func (a *api) telegramChannelView() *telegramChannelView {
	cv := &telegramChannelView{Target: a.tg.Chat(), Digest: FormatTelegramDigest(a.tgDigestTimes()), Public: a.tgIsPublic()}
	if k, ok := a.tg.(interface{ Kinds() []string }); ok {
		var labels []string
		for _, kind := range k.Kinds() {
			labels = append(labels, tgKindLabel(kind))
		}
		cv.Kinds = strings.Join(labels, ", ")
	}
	if st, ok := a.tg.(interface {
		ChannelStatus() (time.Time, time.Time, string)
	}); ok {
		okAt, errAt, lastErr := st.ChannelStatus()
		if !okAt.IsZero() {
			cv.OKAt = a.stamp(okAt)
		}
		if !errAt.IsZero() {
			cv.ErrAt, cv.Err, cv.Hint = a.stamp(errAt), lastErr, tgChannelHint(lastErr, cv.Target)
			cv.Failing = errAt.After(okAt)
		}
	}
	return cv
}

// tgKindLabel: o aviso como a tela de parâmetros mostra.
func tgKindLabel(kind string) string {
	switch kind {
	case "pedidos":
		return "pedidos esperando a TI (com o botão)"
	case "aprovacoes":
		return "quem aprovou o quê"
	case "sugestoes":
		return "sugestões de programa"
	case "campanhas":
		return "campanhas pausadas"
	case "fontes":
		return "fontes de busca falhando"
	case "registros":
		return "computadores que não conseguem se registrar"
	case "seguranca":
		return "ações sensíveis"
	case "desempenho":
		return "alertas de desempenho"
	case "dispositivos":
		return "computadores menos protegidos"
	case "programas":
		return "programas não autorizados"
	case "ajuda":
		return "pedidos de ajuda (com o botão)"
	case "sistemas":
		return "sistemas fora do ar"
	case "ligou":
		return "computadores ligados sem o agente"
	case "provisionamento":
		return "computadores para formatar e entregar"
	}
	return kind
}

// tgChannelHint: o que fazer com a falha do canal, pela descrição do Telegram. target: o canal
// configurado (com o ID de canal, -100…, o "chat not found" é o robô fora dele).
func tgChannelHint(e, target string) string {
	low := strings.ToLower(e)
	switch {
	case strings.Contains(low, "chat not found") && strings.HasPrefix(target, "-100"):
		return "O ID está no formato de canal: o Telegram responde \"chat not found\" quando o robô não está no canal. No canal, em Administradores › Adicionar administrador, adicione o robô com a permissão de publicar mensagens; depois, Mandar mensagem de teste."
	case strings.Contains(low, "chat not found"):
		return "Canal não encontrado: confira o ID (-100…) ou o @nome em Configuração › Parâmetros › Telegram e se o robô foi adicionado ao canal."
	case strings.Contains(low, "not enough rights") || strings.Contains(low, "administrator rights") || strings.Contains(low, "rights to send"):
		return "O robô está no canal mas não pode publicar: ponha-o como administrador, com a permissão de publicar mensagens."
	case strings.Contains(low, "not a member") || strings.Contains(low, "kicked") || strings.Contains(low, "forbidden"):
		return "O robô não está no canal (ou foi removido): adicione-o como administrador do canal."
	case strings.Contains(low, "unauthorized"):
		return "O Telegram não aceita o token do robô: gere outro no BotFather e troque o PATCHD_TELEGRAM_TOKEN no servidor."
	case strings.Contains(low, "too many requests"):
		return "O Telegram pediu para esperar (muitas mensagens): o servidor tenta de novo sozinho."
	}
	return "Veja o log do servidor (avisos por Telegram) e, de dentro do contêiner, patchd-server telegram test."
}

// telegramChannelTestAction: Mandar mensagem de teste (só admin, com a auditoria).
func (a *api) telegramChannelTestAction(w http.ResponseWriter, r *http.Request, s panel.Session) {
	w.Header().Set("Cache-Control", "no-store")
	c := (*telegram.Client)(nil)
	if a.tg != nil {
		c = a.tg.Client()
	}
	chat := ""
	if c != nil {
		chat = a.tg.Chat()
	}
	switch {
	case c == nil:
		http.Redirect(w, r, telegramBack(s, "telegram-erro=sem-robo"), http.StatusSeeOther)
		return
	case chat == "":
		http.Redirect(w, r, telegramBack(s, "telegram-erro=sem-canal"), http.StatusSeeOther)
		return
	}
	_, err := c.SendMessage(r.Context(), chat, telegram.Fmt("🔔 <b>patchd: mensagem de teste</b>\n\nPedida por %s no painel em %s. Se chegou, os avisos e o resumo das pendências chegam a este canal.",
		s.Username, a.stamp(a.now())), nil)
	a.tgNoteChannel(err)
	a.tgChannelPublic(r.Context(), c, chat)
	a.audit(r, s, "telegram.canal_teste", chat, map[bool]string{true: "publicada", false: "recusada"}[err == nil])
	if err != nil {
		a.logger.Warn("Telegram: o canal recusou a mensagem de teste", "error", err, "canal", chat)
		http.Redirect(w, r, telegramBack(s, "telegram-erro=canal-falhou"), http.StatusSeeOther)
		return
	}
	http.Redirect(w, r, telegramBack(s, "telegram=canal-ok"), http.StatusSeeOther)
}
