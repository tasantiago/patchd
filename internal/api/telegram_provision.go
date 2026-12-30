package api

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/tasantiago/patchd/internal/alerts"
	"github.com/tasantiago/patchd/internal/provision"
	"github.com/tasantiago/patchd/internal/store"
	"github.com/tasantiago/patchd/internal/telegram"
	"github.com/tasantiago/patchd/internal/texto"
)

// O provisionamento no Telegram (docs/telegram.md, docs/provisionamento.md): no canal, uma mensagem por computador, que se atualiza a cada passo; no robô,
// ver as fichas, autorizar, desfazer e registrar a entrega, com os mesmos limites do painel e o código do autenticador.

const (
	tgProvShow    = "ficha"
	tgProvAuth    = "ficha-autorizar"    // ID a ficha, A o prazo em dias, B a versão que a pessoa leu
	tgProvRevoke  = "ficha-desautorizar" // com texto e código
	tgProvDeliver = "ficha-entregar"     // com quem recebeu e código; B quantos itens a pessoa viu sem estar conformes

	tgProvList = 15
	tgProvRedo = 8 // impressoras e pastas de rede na mensagem da entrega
	// tgProvRecent: a ficha que mudou há mais tempo que isso não é notícia (a primeira passada, depois de ligar o canal, não conta o passado).
	tgProvRecent = 48 * time.Hour
	// tgProvDays: o prazo da autorização dada pelo robô.
	tgProvDays = 3
	// tgProvQuiet: na mensagem do canal, a instalação que parou de dar sinal já foi avisada.
	tgProvQuiet = "sem-sinal"
)

// tgProvStatus: o ponto em que o computador está.
func (a *api) tgProvStatus(o provision.Order) telegram.HTML {
	inHand := o.State == provision.Authorized || o.State == provision.Installing
	switch {
	case o.Expired(a.now()):
		return "⌛ <b>A autorização venceu</b> sem o computador voltar"
	case o.State == provision.Prepared:
		return "⏳ <b>Falta autorizar</b> a formatação"
	case inHand && o.Stage == provision.StageWrong && o.StageAt != nil:
		return telegram.Fmt("🛑 <b>O pen drive dele foi ligado em outro computador</b> em %s. Ele parou sozinho, e nada foi apagado", a.stamp(*o.StageAt))
	case inHand && o.Stage == provision.StageHalted && o.StageAt != nil:
		return telegram.Fmt("🛑 <b>A instalação parou antes de tocar no disco</b> em %s. A ficha diz por quê", a.stamp(*o.StageAt))
	case inHand && o.Stage == provision.StageFailed && o.StageAt != nil:
		return telegram.Fmt("🛑 <b>O instalador parou com erro</b> em %s. O disco pode estar pela metade; o que ele escreveu está na ficha", a.stamp(*o.StageAt))
	case inHand && o.Stage == provision.StageAgain && o.StageAt != nil:
		return telegram.Fmt("🛑 <b>O pen drive ia apagar o computador outra vez</b> em %s, e parou. Se ele foi esquecido lá, tire-o e ligue de novo; se é para refazer, libere na ficha", a.stamp(*o.StageAt))
	case inHand && o.Stage == provision.StageDisk && o.StageAt != nil:
		return telegram.Fmt("🛑 <b>O disco não é o que se esperava</b> neste computador, e o pen drive parou em %s. Se ele foi trocado, libere na ficha", a.stamp(*o.StageAt))
	case inHand && o.Stage == provision.StageDenied && o.StageAt != nil:
		return telegram.Fmt("🛑 <b>O pen drive foi ligado com a autorização vencida</b> em %s, e parou. Para instalar, autorize de novo", a.stamp(*o.StageAt))
	case o.State == provision.Authorized && o.ExpiresAt != nil:
		return telegram.Fmt("✅ <b>Pode formatar</b> até %s, autorizado por %s", a.stamp(*o.ExpiresAt), o.AuthorizedBy)
	case o.State == provision.Installing:
		if o.StageAt == nil {
			return "⚙️ <b>Instalando</b>"
		}
		if a.provisionQuiet(o) {
			what := "a instalação começou; veja se ela parou numa pergunta"
			if o.Stage == provision.StageCopied {
				what = "o sistema já estava no disco; veja se ele ligou, e se tem rede"
			}
			return telegram.Fmt("⚠️ <b>Sem sinal desde %s</b>: %s", a.stamp(*o.StageAt), what)
		}
		if o.Stage == provision.StageCopied {
			return telegram.Fmt("⚙️ <b>Instalando</b>: o sistema está no disco desde %s; falta a primeira partida", a.stamp(*o.StageAt))
		}
		return telegram.Fmt("⚙️ <b>Instalando</b> desde %s", a.stamp(*o.StageAt))
	case o.State == provision.Installed && o.InstalledAt != nil:
		return telegram.Fmt("💻 <b>Voltou</b> em %s: falta conferir e entregar", a.stamp(*o.InstalledAt))
	case o.State == provision.Delivered && o.Delivery != nil:
		h := telegram.Fmt("📦 <b>Entregue</b> a %s por %s", o.Delivery.To, o.Delivery.By)
		if n := o.Delivery.PendingItems(); n > 0 {
			h += telegram.Fmt(", com %s", counted(n, "item sem estar conforme", "itens sem estar conformes"))
		}
		return h
	case o.State == provision.Canceled:
		return telegram.Fmt("🚫 <b>Cancelada</b> por %s: %s", o.ClosedBy, telegram.ClipTo(o.CloseNote, 200))
	}
	return telegram.Plain(provision.StateLabel(o.State))
}

// tgProvText: a ficha numa mensagem.
func (a *api) tgProvText(o provision.Order) telegram.HTML {
	h := telegram.Fmt("🧰 <b>%s</b> · ficha nº %d\n\n", o.Hostname, o.ID) + a.tgProvStatus(o) + "\n"
	var id []string
	if o.Tombo != "" {
		id = append(id, "tombo "+o.Tombo)
	}
	if o.Serial != "" {
		id = append(id, "série "+o.Serial)
	}
	h += telegram.Fmt("\n🏷 %s\n💿 %s", strings.Join(id, " · "), o.ImageName)
	if p := provisionPlace(o); p != "" {
		h += telegram.Fmt("\n📍 %s", telegram.ClipTo(p, 200))
	}
	if o.Person != "" {
		h += telegram.Fmt("\n👤 %s", o.Person)
	}
	if o.Replaces != "" {
		h += telegram.Fmt("\n🔁 No lugar do %s", telegram.ClipTo(o.Replaces, 200))
	}
	if o.Ticket != "" {
		h += telegram.Fmt("\n🎫 %s", o.Ticket)
	}
	if o.Reason != "" {
		h += telegram.Fmt("\n📝 %s", telegram.ClipTo(strings.Join(strings.Fields(o.Reason), " "), 300))
	}
	return h
}

func (a *api) tgProvLink(o provision.Order) telegram.HTML {
	if a.publicURL == "" {
		return ""
	}
	return "\n\n🔗 " + telegram.Link(strings.TrimRight(a.publicURL, "/")+provisionPath(o.ID), "Abrir no painel")
}

// --- No canal ---------------------------------------------------------------------------

// tgProvision conta ao canal o que mudou nas fichas. A mensagem da ficha é uma só, e muda no lugar; quando o computador volta sai outra, porque é a hora de
// alguém agir, e uma mensagem editada não toca.
func (a *api) tgProvision(ctx context.Context, c *telegram.Client, chat string) error {
	if chat == "" || !a.tgChannelWants(alerts.KindProvision) {
		return nil
	}
	list, err := a.store.ProvisionOrders(ctx, store.ProvisionFilter{Since: a.now().Add(-tgProvRecent), Limit: 200})
	if err != nil {
		return err
	}
	slices.SortStableFunc(list, func(x, y provision.Order) int { return x.UpdatedAt.Compare(y.UpdatedAt) })
	for _, o := range list {
		if o.Channel.At != nil && !o.UpdatedAt.After(*o.Channel.At) && !(a.provisionQuiet(o) && o.Channel.State != tgProvQuiet) {
			continue
		}
		if err := a.tgProvPost(ctx, c, chat, o); err != nil {
			return err
		}
	}
	return nil
}

func (a *api) tgProvPost(ctx context.Context, c *telegram.Client, chat string, o provision.Order) error {
	p := provision.ChannelPost{Chat: o.Channel.Chat, Msg: o.Channel.Msg, State: o.State, At: &o.UpdatedAt}
	text := a.tgProvText(o) + a.tgProvLink(o)
	var kb telegram.Keyboard
	if o.ClosedAt == nil {
		kb = telegram.Keyboard{{{Text: map[bool]string{true: "Conferir e entregar", false: "Ver a ficha"}[o.State == provision.Installed], Data: "p:" + strconv.FormatInt(o.ID, 10)}}}
	}
	quiet := a.provisionQuiet(o)
	if quiet {
		p.State = tgProvQuiet
	}
	// Sai outra mensagem quando alguém precisa agir: ele voltou, o pen drive parou, ou a instalação deixou de dar sinal.
	stopped := provision.Troubled(o.Stage) && o.StageAt != nil && (o.Channel.At == nil || o.StageAt.After(*o.Channel.At))
	again := o.State == provision.Installed && o.Channel.State != provision.Installed || quiet && o.Channel.State != tgProvQuiet || stopped && (o.State == provision.Authorized || o.State == provision.Installing)
	if p.Msg != 0 && !again {
		err := c.EditMessageText(ctx, p.Chat, p.Msg, text, kb)
		var refused *telegram.APIError
		if err != nil && !(errors.As(err, &refused) && refused.Code == 400) { // apagada, ou velha demais para mudar: não há o que atualizar
			return err
		}
		return a.store.SetProvisionPost(ctx, o.ID, p)
	}
	if p.Msg == 0 && o.ClosedAt != nil { // o canal nunca soube dela: não começa pelo fim
		return a.store.SetProvisionPost(ctx, o.ID, p)
	}
	if p.Msg != 0 {
		if err := c.EditMessageText(ctx, p.Chat, p.Msg, a.tgProvText(o)+"\n\n"+tgHint("Continua numa mensagem mais nova."), nil); err != nil && ctx.Err() == nil {
			a.logger.Warn("Telegram: a mensagem antiga da ficha não foi atualizada", "ficha", o.ID, "error", err)
		}
	}
	m, err := a.tgChannelPost(ctx, c, chat, text, kb, false)
	if err != nil {
		return err
	}
	p.Chat, p.Msg = m.Chat.ID, m.MessageID
	return a.store.SetProvisionPost(ctx, o.ID, p)
}

// --- No robô ----------------------------------------------------------------------------

// tgProvCommand: /fichas, ou /fichas com o tombo, a série ou o nome.
func (a *api) tgProvCommand(ctx context.Context, c *telegram.Client, chat int64, arg string) {
	fail := func(err error) {
		a.logger.Error("Telegram: ler as fichas", "error", err)
		a.tgSend(ctx, c, chat, tgWarn("Não deu para ler as fichas agora; tente de novo em instantes."), nil)
	}
	arg = texto.Clip(provision.Line(arg), 120)
	all, err := a.store.ProvisionOrders(ctx, store.ProvisionFilter{Limit: 2000})
	if err != nil {
		fail(err)
		return
	}
	var hits []provision.Order
	probe := provision.Order{Tombo: arg, Serial: arg}
	probe.Normalize()
	for _, o := range all {
		if arg == "" && o.ClosedAt == nil || arg != "" && (o.Tombo != "" && o.Tombo == probe.Tombo || o.Serial != "" && o.Serial == probe.Serial || strings.Contains(strings.ToLower(o.Hostname), strings.ToLower(arg)) || strconv.FormatInt(o.ID, 10) == arg) {
			hits = append(hits, o)
		}
	}
	switch {
	case len(hits) == 0 && arg == "":
		a.tgSend(ctx, c, chat, "✅ Nenhum computador em provisionamento.", nil)
		return
	case len(hits) == 0:
		a.tgSend(ctx, c, chat, telegram.Fmt("Nenhuma ficha com <b>%s</b>. Para abrir uma: Provisionamento, no painel.", arg), nil)
		return
	case len(hits) == 1 || arg != "" && hits[0].ClosedAt == nil && (len(hits) < 2 || hits[1].ClosedAt != nil): // uma aberta, e as antigas do mesmo computador
		a.tgProvSend(ctx, c, chat, hits[0])
		return
	}
	h := telegram.Fmt("🧰 <b>Provisionamento</b>: %s\n", counted(len(hits), "ficha", "fichas"))
	if arg == "" { // o que pede alguém, antes da lista
		book, err := a.store.ProvisionPlaybook(ctx)
		if err != nil {
			a.logger.Error("Telegram: ler o roteiro", "error", err)
		}
		if l := a.benchLine(hits, book); l != "" {
			h += telegram.Fmt("\n⚠️ <b>Pede atenção</b>\n%s\n", l)
		}
	}
	var kb telegram.Keyboard
	for _, o := range hits[:min(len(hits), tgProvList)] {
		h += telegram.Fmt("\n<b>%s</b> · ", o.Hostname) + a.tgProvStatus(o)
		if o.Unit != "" {
			h += telegram.Fmt("\n   📍 %s", telegram.ClipTo(o.Unit, 80))
		}
		kb = append(kb, []telegram.Button{{Text: o.Hostname, Data: "p:" + strconv.FormatInt(o.ID, 10)}})
	}
	if n := len(hits) - tgProvList; n > 0 {
		h += telegram.Fmt("\n\n… e mais %d", n)
	}
	a.tgSend(ctx, c, chat, h, kb)
}

// tgProvByID: o botão da ficha, no canal ou na lista.
func (a *api) tgProvByID(ctx context.Context, c *telegram.Client, chat int64, id string) {
	n, err := strconv.ParseInt(id, 10, 64)
	if err != nil || n < 1 {
		return
	}
	l, err := a.store.ProvisionOrders(ctx, store.ProvisionFilter{ID: n})
	switch {
	case err != nil:
		a.logger.Error("Telegram: ler a ficha", "error", err, "ficha", n)
		a.tgSend(ctx, c, chat, tgWarn("Não deu para ler a ficha agora; tente de novo em instantes."), nil)
	case len(l) == 0:
		a.tgSend(ctx, c, chat, "A ficha não existe mais.", nil)
	default:
		a.tgProvSend(ctx, c, chat, l[0])
	}
}

// tgProvSend: a ficha com o que se sabe do computador e o que dá para fazer agora.
func (a *api) tgProvSend(ctx context.Context, c *telegram.Client, chat int64, o provision.Order) {
	h, now := a.tgProvText(o), a.now()
	var kb telegram.Keyboard
	button := func(text string, act tgAction) {
		act.ID, act.Expires = o.ID, now.Add(tgListTTL)
		kb = append(kb, []telegram.Button{{Text: text, Data: "a:" + a.tgStateNow().put(act, now)}})
	}
	fail := func(err error) {
		a.logger.Error("Telegram: conferir o computador da ficha", "error", err, "ficha", o.ID)
		h += "\n\n" + tgWarn("Não deu para conferir o computador agora: veja no painel.")
	}
	switch {
	case o.Editable(now):
		checks, err := a.provisionChecks(ctx, o)
		if err != nil {
			fail(err)
			break
		}
		blocked, warned := false, 0
		var lines telegram.HTML
		for _, x := range checks {
			if x.Level == checkOK {
				continue
			}
			blocked = blocked || x.Level == checkBlock
			warned++
			lines += telegram.Fmt("\n• <b>%s:</b> %s", x.Label, telegram.ClipTo(x.Text, 300))
		}
		if lines != "" {
			h += "\n\n⚠️ <b>Antes de autorizar</b>" + lines
		}
		if l, _, err := a.tgAccount(ctx, chat); err == nil && !a.mayAuthorizeFormat(l.Role) {
			h += "\n\n" + tgHint("Quem autoriza é o administrador.")
			break
		}
		if !blocked {
			label := fmt.Sprintf("Autorizar a formatação de %s por %d dias", o.Hostname, tgProvDays)
			if want, what := confirmText(o); want != "" {
				label += "\n" + what + " " + want + " · " + o.ImageName
			}
			if warned > 0 {
				label += "\n" + checkSummary(checks)
			}
			button("✅ Autorizar a formatação", tgAction{Kind: tgProvAuth, A: strconv.Itoa(tgProvDays), B: strconv.FormatInt(o.UpdatedAt.UnixMicro(), 10), Label: label})
		}
	case o.State == provision.Authorized || o.State == provision.Installing:
		button("↩️ Desfazer a autorização", tgAction{Kind: tgProvRevoke, Label: "Desfazer a autorização de " + o.Hostname})
	case o.State == provision.Installed:
		all, err := a.equipByID(ctx)
		if err != nil {
			fail(err)
			break
		}
		e, ok := all[o.NewMachineID]
		if !ok {
			h += "\n\n" + tgWarn("O registro que voltou não está mais no parque: veja no painel.")
			break
		}
		d, err := a.conformity(ctx, o, e)
		if err != nil {
			fail(err)
			break
		}
		n := d.PendingItems()
		h += "\n\n🔎 <b>Conferência</b>"
		for _, i := range d.Items {
			icon := map[string]telegram.HTML{provision.Pass: "✅", provision.Pending: "⚠️"}[i.Result]
			if icon == "" {
				icon = "❔"
			}
			h += "\n" + icon + telegram.Fmt(" %s: %s", i.Label, telegram.ClipTo(i.Text, 160))
		}
		if len(d.Redo) > 0 {
			h += "\n\n🖨 <b>Para refazer com a pessoa</b>"
			for _, x := range d.Redo[:min(len(d.Redo), tgProvRedo)] {
				h += telegram.Fmt("\n• %s", telegram.ClipTo(x, 160))
			}
			if n := len(d.Redo) - tgProvRedo; n > 0 {
				h += telegram.Fmt("\n… e mais %d, no painel", n)
			}
		}
		label := "Entregar " + o.Hostname
		if n > 0 {
			label += "\nCom " + counted(n, "item sem estar conforme", "itens sem estar conformes")
		}
		button("📦 Registrar a entrega", tgAction{Kind: tgProvDeliver, B: strconv.Itoa(n), Label: label})
	}
	a.tgSend(ctx, c, chat, h+a.tgProvLink(o), kb)
}

// tgProvExecute: autorizar, desfazer ou entregar, já com o código (e com o texto, nos dois últimos).
func (a *api) tgProvExecute(ctx context.Context, l store.TelegramLink, act tgAction) string {
	list, err := a.store.ProvisionOrders(ctx, store.ProvisionFilter{ID: act.ID})
	if err != nil {
		a.logger.Error("Telegram: ler a ficha", "error", err, "ficha", act.ID)
		return "Erro ao ler a ficha; nada mudou. Tente no painel."
	}
	if len(list) == 0 {
		return "Nada mudou: a ficha não existe mais."
	}
	o := list[0]
	failed := func(what string, err error) string {
		a.logger.Error("Telegram: "+what, "error", err, "ficha", o.ID)
		return "Erro ao gravar; nada mudou. Tente no painel."
	}
	switch act.Kind {
	case tgProvAuth:
		if !a.mayAuthorizeFormat(l.Role) {
			return "Nada mudou: quem autoriza a formatação é o administrador."
		}
		days, _ := strconv.Atoi(act.A)
		seen, _ := strconv.ParseInt(act.B, 10, 64)
		expires, detail, refusal, err := a.authorizeFormat(ctx, o, time.UnixMicro(seen), days, true, l.Username)
		switch {
		case err != nil:
			return failed("autorizar a formatação", err)
		case refusal != "":
			return "Nada mudou: " + refusal + "."
		}
		a.auditTelegram(ctx, l.Username, l.Source, "provisionamento.autorizar", o.MachineID, texto.Clip(provisionAudit(o)+" · "+detail+" · "+tgViaTelegram, 900))
		return "Formatação autorizada por " + l.Username + " até " + a.stamp(expires) + "."
	case tgProvRevoke:
		ok, err := a.store.RevokeProvisionOrder(ctx, o.ID, l.Username, act.Note, a.now())
		a.provisionStale()
		switch {
		case err != nil:
			return failed("desfazer a autorização", err)
		case !ok:
			return "Nada mudou: " + errNotAuthorized.Error() + "."
		}
		a.dropMedia(ctx, o.ID)
		a.auditTelegram(ctx, l.Username, l.Source, "provisionamento.desautorizar", o.MachineID, texto.Clip(fmt.Sprintf("ficha %d · %s · %s · %s", o.ID, o.Hostname, strings.Join(strings.Fields(act.Note), " "), tgViaTelegram), 600))
		return "Autorização desfeita por " + l.Username + ": este computador não pode ser formatado."
	case tgProvDeliver:
		seen, _ := strconv.Atoi(act.B)
		detail, refusal, err := a.deliverOrder(ctx, o, delivered{To: provision.Line(act.Note), By: l.Username, Seen: seen})
		switch {
		case err != nil:
			return failed("registrar a entrega", err)
		case refusal != "":
			return "Nada mudou: " + refusal + "."
		}
		a.auditTelegram(ctx, l.Username, l.Source, "provisionamento.entregar", o.NewMachineID, texto.Clip(detail+" · "+tgViaTelegram, 900))
		return "Entrega registrada por " + l.Username + ". O relatório, para imprimir, está na ficha."
	}
	return "Ação desconhecida: nada foi feito."
}

// tgProvLine: a linha do /maquina, quando o computador tem uma ficha aberta.
func (a *api) tgProvLine(ctx context.Context, id string) (telegram.HTML, error) {
	o, err := a.openProvision(ctx, provision.Order{MachineID: id})
	if err != nil {
		return "", err
	}
	if o != nil {
		return telegram.Fmt("🧰 Ficha nº %d: ", o.ID) + a.tgProvStatus(*o), nil
	}
	if o, err = a.replacedBy(ctx, id); err != nil || o == nil {
		return "", err
	}
	return telegram.Fmt("🔁 %s", a.replacedLine(*o)), nil
}

// provisionWeek: as linhas do relatório da semana.
func (a *api) provisionWeek(ctx context.Context, from, to time.Time) (back, delivered, waiting int, err error) {
	list, err := a.store.ProvisionOrders(ctx, store.ProvisionFilter{Limit: 5000})
	if err != nil {
		return 0, 0, 0, err
	}
	in := func(t *time.Time) bool { return t != nil && !t.Before(from) && t.Before(to) }
	for _, o := range list {
		if in(o.InstalledAt) {
			back++
		}
		if o.State == provision.Delivered && in(o.ClosedAt) {
			delivered++
		}
		if o.State == provision.Installed {
			waiting++
		}
	}
	return back, delivered, waiting, nil
}
