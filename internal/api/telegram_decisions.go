package api

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/tasantiago/patchd/internal/alerts"
	"github.com/tasantiago/patchd/internal/delivery"
	"github.com/tasantiago/patchd/internal/store"
	"github.com/tasantiago/patchd/internal/telegram"
	"github.com/tasantiago/patchd/internal/tpinstall"
)

// Quem aprovou o quê, no canal (docs/telegram.md). Uma mensagem conta as decisões novas, por pessoa; e a mensagem que pedia a aprovação, com o
// botão, passa a dizer quem decidiu, no lugar.

const (
	tgDecisionKey = "telegram:" // a mesma do canal de avisos (alerts.Prefixed)
	// tgDecisionCalm: quem aprova uma por uma rende uma mensagem só; espera a pessoa parar, até tgDecisionMax.
	tgDecisionCalm = time.Minute
	tgDecisionMax  = 5 * time.Minute
	tgDecisionRows = 10   // as linhas de cada pessoa
	tgDecisionSize = 3300 // com mais que isto, o resto vai em número

	tgPostAlert  = "aprovacoes" // a mensagem com os botões
	tgPostDigest = "resumo"
	// tgPostTTL: até quando o robô cuida da mensagem do canal, e os botões dela valem.
	tgPostTTL = 7 * 24 * time.Hour
)

var tgDeedIcon = map[alerts.Deed]string{alerts.Approved: "✅", alerts.Granted: "✅", alerts.Refused: "🚫", alerts.Revoked: "↩️", alerts.Started: "🚚", alerts.Halted: "✋", alerts.Resumed: "▶️"}

// tgOnce lê cada lista de aprovações uma vez por passada.
type tgOnce struct {
	Store
	patches []store.PatchApproval
	apps    []store.ThirdPartyApproval
}

func (o *tgOnce) PatchApprovals(ctx context.Context) (l []store.PatchApproval, err error) {
	if o.patches == nil {
		o.patches, err = o.Store.PatchApprovals(ctx)
	}
	return o.patches, err
}

func (o *tgOnce) ThirdPartyApprovals(ctx context.Context) (l []store.ThirdPartyApproval, err error) {
	if o.apps == nil {
		o.apps, err = o.Store.ThirdPartyApprovals(ctx)
	}
	return o.apps, err
}

// tgDecisions conta no canal as decisões novas.
func (a *api) tgDecisions(ctx context.Context, c *telegram.Client, chat string, st alerts.DecisionStore) error {
	if chat == "" || !a.tgChannelWants(alerts.KindApprovals) {
		return nil
	}
	now := a.now()
	list, err := alerts.Decisions(ctx, st, now.Add(-alerts.DecisionRecent))
	if err != nil || len(list) == 0 {
		return err
	}
	keys := make([]string, len(list))
	for i, d := range list {
		keys[i] = tgDecisionKey + d.Key
	}
	sent, err := a.tgStateNow().sent.Sent(ctx, a.store, keys)
	if err != nil {
		return err
	}
	var news []alerts.Decision
	var mark []string
	for i, d := range list {
		if !sent[keys[i]] {
			news, mark = append(news, d), append(mark, keys[i])
		}
	}
	if len(news) == 0 || now.Sub(news[len(news)-1].At) < tgDecisionCalm && now.Sub(news[0].At) < tgDecisionMax {
		return nil
	}
	text, err := a.tgDecisionText(ctx, news)
	if err != nil {
		return err
	}
	if err := a.tgChannelSend(ctx, c, chat, text, nil, false); err != nil {
		return err
	}
	return a.tgStateNow().sent.Mark(ctx, a.store, mark, now)
}

// tgFix: uma correção no parque agora: em quantos computadores ela falta, e quantas CVEs dela são exploradas.
type tgFix struct {
	machines  map[string]bool
	exploited int
}

func (a *api) tgDecisionText(ctx context.Context, news []alerts.Decision) (telegram.HTML, error) {
	people, err := a.panelNames(ctx)
	if err != nil {
		return "", err
	}
	hosts, err := a.machineNames(ctx)
	if err != nil {
		return "", err
	}
	fixes := map[string]*tgFix{}
	if a.compliance != nil && slices.ContainsFunc(news, func(d alerts.Decision) bool { return d.Item != "" }) {
		items, err := a.fleetItems(ctx)
		if err != nil { // a notícia é quem decidiu: sem os números, ela vai do mesmo jeito
			a.logger.Warn("Telegram: quantos computadores esperam a correção", "error", err)
		}
		for _, p := range items {
			name := delivery.FixName(p.ID, p.FixedIn)
			f := fixes[name]
			if f == nil {
				f = &tgFix{machines: map[string]bool{}}
				fixes[name] = f
			}
			for _, m := range p.Machines {
				f.machines[m.ID] = true
			}
			if p.Exploited {
				f.exploited++
			}
		}
	}
	line := func(d alerts.Decision) telegram.HTML {
		if q := d.Request; q.ID != 0 {
			h := telegram.Fmt("nº %d: %s %s %s · %s em <b>%s</b>", q.ID, q.Action, a.programName(q.AppID), telegram.Code(q.Version), q.Account, cmp.Or(hosts[q.MachineID], short(q.MachineID)))
			if d.Note != "" {
				h += telegram.Fmt("\n   💬 %s", telegram.ClipTo(d.Note, 300))
			}
			return h
		}
		if d.AppID != "" {
			app, mac := tpinstall.MacOnly(d.AppID)
			h := telegram.Fmt("%s %s", a.programName(app), telegram.Code(d.Version))
			if mac {
				h += " (Macs)"
			}
			return h
		}
		// A entrega em lote vem da trilha de auditoria. No canal, destaque a
		// quantidade e reserve o formato de código para os pacotes e versões.
		if d.Deed == alerts.Started && d.Item == "" {
			if raw, ok := strings.CutSuffix(d.What, " item(ns) que já estavam aprovados"); ok {
				if n, err := strconv.Atoi(raw); err == nil && n >= 0 {
					return telegram.Fmt("<b>%s</b> %s", thousands(n), plural(n, "item já aprovado", "itens já aprovados"))
				}
			}
		}
		h := telegram.Code(telegram.ClipTo(d.What, 600))
		f := cmp.Or(fixes[d.What], &tgFix{})
		if d.CVEs > 1 {
			h += telegram.Fmt(" · %d CVEs", d.CVEs)
		}
		if f.exploited > 0 && d.Item != "" {
			h += " · <b>EXPLORADA</b>"
		}
		if n := len(f.machines); n > 0 && d.Item != "" {
			h += telegram.Fmt(" · %s", counted(n, "computador", "computadores"))
		}
		return h
	}
	text := telegram.HTML("✍️ <b>Quem aprovou o quê</b>")
	left := len(news)
	for _, g := range alerts.Together(news) {
		d := g[0]
		h := telegram.Fmt("\n\n👤 %s, %s, %s\n%s ", tgWho(people, d.By), d.Via, a.tgWhen(g[len(g)-1].At, a.now()), tgDeedIcon[d.Deed])
		if len(g) == 1 {
			h += telegram.Fmt("%s ", upperFirst(string(d.Deed))) + line(d)
		} else {
			h += telegram.Fmt("%s:", upperFirst(alerts.Sentence(g, nil)))
			for i, x := range g {
				if i == tgDecisionRows {
					h += telegram.Fmt("\n<i>… e mais %d</i>", len(g)-i)
					break
				}
				h += "\n• " + line(x)
			}
		}
		if d.Request.ID == 0 && d.Note != "" {
			h += telegram.Fmt("\n💬 %s", telegram.ClipTo(d.Note, 300))
		}
		if d.Deed == alerts.Approved && a.deliveryOn() {
			if d.Goes {
				h += telegram.Fmt("\n🚚 <i>%s a cada computador que precisa: %s.</i>", plural(len(g), "Vai sozinha", "Vão sozinhas"), a.deliveryText())
			} else {
				h += telegram.Fmt("\n<i>%s quando alguém pedir, ou por campanha.</i>", plural(len(g), "Vai", "Vão"))
			}
		}
		if len([]rune(telegram.StripHTML(text+h))) > tgDecisionSize && left < len(news) {
			text += telegram.Fmt("\n\n<i>… e mais %d %s, no painel.</i>", left, plural(left, "decisão", "decisões"))
			break
		}
		text += h
		left -= len(g)
	}
	if a.publicURL != "" {
		path := "/painel/patch?status=aprovados"
		if d := news[0]; len(news) == 1 {
			switch {
			case d.Request.ID != 0:
				path = "/painel/autoatendimento"
			case d.Item != "" || d.AppID != "":
				path = alerts.DeliveryPath(delivery.Stopped{Item: d.Item, FixedIn: d.FixedIn, App: d.AppID, Version: d.Version})
			}
		}
		text += "\n\n🔗 " + telegram.Link(strings.TrimRight(a.publicURL, "/")+path, "Ver no painel")
	}
	return text, nil
}

func upperFirst(s string) string {
	if s == "" {
		return s
	}
	r := []rune(s)
	return strings.ToUpper(string(r[:1])) + string(r[1:])
}

// programName: o nome do programa da lista; sem ele, o identificador.
func (a *api) programName(id string) string {
	if r := a.installRule(id); r != nil && r.Name != "" {
		return r.Name
	}
	return id
}

// panelNames: o nome de exibição de quem usa o painel, pela conta em minúsculas: o da sessão aberta ou, sem ela, o que os computadores do parque
// dizem da mesma conta, se todos dizem o mesmo.
func (a *api) panelNames(ctx context.Context) (map[string]string, error) {
	seen, err := a.store.UserDisplayNames(ctx)
	if err != nil {
		return nil, err
	}
	out := map[string]string{}
	for acc, name := range seen {
		if _, user, ok := strings.Cut(acc, `\`); ok && !strings.Contains(acc, "\x00") {
			if old, dup := out[user]; dup && old != name {
				name = ""
			}
			out[user] = name
		}
	}
	sessions, err := a.store.PanelSessions(ctx)
	if err != nil {
		return nil, err
	}
	for _, s := range slices.Backward(sessions) { // a mais recente por último, e é ela que fica
		if s.DisplayName != "" {
			out[strings.ToLower(s.Username)] = s.DisplayName
		}
	}
	return out, nil
}

// tgWho: "Ana Souza (ana.souza)"; sem o nome, a conta.
func tgWho(names map[string]string, account string) telegram.HTML {
	name := names[strings.ToLower(account)]
	switch {
	case account == "":
		return "<b>alguém da TI</b>"
	case name == "" || strings.EqualFold(name, account):
		return telegram.B(account)
	}
	return telegram.B(name) + telegram.Fmt(" (%s)", account)
}

// tgWhen: "às 14:32"; de outro dia que não o de ref, "em 23/12 às 14:32".
func (a *api) tgWhen(t, ref time.Time) string {
	loc := a.tgLocation()
	t, ref = t.In(loc), ref.In(loc)
	if t.Format(time.DateOnly) == ref.Format(time.DateOnly) {
		return "às " + t.Format("15:04")
	}
	return "em " + t.Format("02/01 às 15:04")
}

// --- A mensagem com os botões, atualizada no lugar -----------------------------------

// tgPostItem: uma aprovação oferecida numa mensagem do canal.
type tgPostItem struct {
	Token  string        `json:"token"`
	Act    tgAction      `json:"act"`
	Line   telegram.HTML `json:"line"`
	Button string        `json:"button"`
	Gone   bool          `json:"gone,omitempty"` // nenhum computador espera mais
}

type tgPostData struct {
	Items []tgPostItem `json:"items,omitempty"`
	More  int          `json:"more,omitempty"` // as que não couberam na lista
	Head  string       `json:"head,omitempty"` // o resumo: o dia e a hora dele
	Text  string       `json:"text"`           // o que está no canal agora
}

// tgKeepPost guarda a mensagem que saiu. A falha não a desfaz: ela só não se atualiza.
func (a *api) tgKeepPost(ctx context.Context, m telegram.Message, kind string, d tgPostData) {
	raw, err := json.Marshal(d)
	if err == nil {
		err = a.store.SaveTelegramPost(ctx, store.TelegramPost{ChatID: m.Chat.ID, MessageID: m.MessageID, Kind: kind, PostedAt: a.now(), UpdatedAt: a.now(), Items: raw})
	}
	if err != nil && ctx.Err() == nil {
		a.logger.Warn("Telegram: a mensagem do canal não foi guardada, e não vai dizer quem aprovou", "error", err)
	}
}

// tgPostAct: o botão de uma mensagem do canal, de antes de este servidor subir.
func (a *api) tgPostAct(ctx context.Context, tok string) (tgAction, bool) {
	posts, err := a.store.TelegramPosts(ctx)
	if err != nil {
		a.logger.Warn("Telegram: ler as mensagens do canal", "error", err)
		return tgAction{}, false
	}
	for _, p := range posts {
		var d tgPostData
		if json.Unmarshal(p.Items, &d) != nil {
			continue
		}
		for _, x := range d.Items {
			if tok != "" && x.Token == tok && a.now().Before(x.Act.Expires) {
				return x.Act, true
			}
		}
	}
	return tgAction{}, false
}

// tgWaiting: o que ainda espera aprovação no parque, por tgItemKey.
type tgWaiting map[string]bool

func tgItemKey(act tgAction) string {
	return fmt.Sprintf("%s:%d:%s", act.Kind, act.ID, store.ApprovalKey(act.A, act.B))
}

// tgVerdict: o que se decidiu de uma linha.
type tgVerdict struct {
	icon, what, by, note string
	at                   time.Time
}

// tgRefreshPosts põe nas mensagens do canal quem decidiu cada linha. waiting nil: nesta passada ninguém avaliou o parque, e o que ele ainda
// espera fica como estava.
func (a *api) tgRefreshPosts(ctx context.Context, c *telegram.Client, st alerts.DecisionStore, waiting tgWaiting) error {
	posts, err := a.store.TelegramPosts(ctx)
	if err != nil || len(posts) == 0 {
		return err
	}
	verdicts, err := a.tgVerdicts(ctx, st, posts[len(posts)-1].PostedAt.Add(-time.Hour)) // a folga: o relógio do banco é outro
	if err != nil {
		return err
	}
	people, err := a.panelNames(ctx)
	if err != nil {
		return err
	}
	for _, p := range posts {
		if err := a.tgRefreshPost(ctx, c, st, p, waiting, verdicts, people); err != nil {
			return err
		}
	}
	return nil
}

func (a *api) tgVerdicts(ctx context.Context, st alerts.DecisionStore, since time.Time) (map[string]tgVerdict, error) {
	out := map[string]tgVerdict{}
	patches, err := st.PatchApprovals(ctx)
	if err != nil {
		return nil, err
	}
	yes := func(by string, at time.Time) tgVerdict {
		by, _, _ = strings.Cut(by, " (") // "rui.lima (linha de comando)"
		return tgVerdict{icon: "✅", what: "aprovada por", by: by, at: at}
	}
	for _, x := range patches {
		out[tgItemKey(tgAction{Kind: tgPatch, A: x.Item, B: x.FixedIn})] = yes(x.ApprovedBy, x.ApprovedAt)
	}
	apps, err := st.ThirdPartyApprovals(ctx)
	if err != nil {
		return nil, err
	}
	for _, x := range apps {
		out[tgItemKey(tgAction{Kind: tgThirdParty, A: x.AppID, B: x.Version})] = yes(x.ApprovedBy, x.ApprovedAt)
	}
	requests, err := st.SelfServiceRequests(ctx, store.RequestFilter{DecidedSince: since, Limit: 1000})
	if err != nil {
		return nil, err
	}
	for _, q := range requests {
		v := tgVerdict{icon: "⌛", what: "venceu sem resposta"}
		switch q.State {
		case store.RequestApproved:
			v = tgVerdict{icon: "✅", what: "aprovado por", by: q.DecidedBy}
		case store.RequestRefused:
			v = tgVerdict{icon: "🚫", what: "recusado por", by: q.DecidedBy, note: q.Note}
		}
		if q.DecidedAt != nil {
			v.at = *q.DecidedAt
		}
		out[tgItemKey(tgAction{Kind: tgRequest, ID: q.ID})] = v
	}
	return out, nil
}

func (a *api) tgRefreshPost(ctx context.Context, c *telegram.Client, st alerts.DecisionStore, p store.TelegramPost, waiting tgWaiting, verdicts map[string]tgVerdict, people map[string]string) error {
	var d tgPostData
	if json.Unmarshal(p.Items, &d) != nil {
		return a.store.DeleteTelegramPost(ctx, p.ChatID, p.MessageID)
	}
	now := a.now()
	over := now.Sub(p.PostedAt) >= tgPostTTL
	var text telegram.HTML
	var kb telegram.Keyboard
	if p.Kind == tgPostDigest {
		if over {
			return a.store.DeleteTelegramPost(ctx, p.ChatID, p.MessageID)
		}
		// Só depois de uma decisão: o que muda no parque a cada minuto não é notícia. A folga é a do relógio do banco.
		news, err := alerts.Decisions(ctx, st, p.UpdatedAt.Add(-2*time.Minute))
		if err != nil || len(news) == 0 {
			return err
		}
		if text, kb, err = a.tgDigestText(ctx, d.Head); err != nil {
			return err
		}
	} else {
		for i := range d.Items {
			if x := &d.Items[i]; waiting != nil && x.Act.Kind != tgRequest && (x.Act.Kind != tgPatch || a.compliance != nil) {
				x.Gone = !waiting[tgItemKey(x.Act)]
			}
		}
		text, kb = tgAlertText(d, over, func(x tgPostItem) telegram.HTML {
			v, ok := verdicts[tgItemKey(x.Act)]
			if !ok {
				return ""
			}
			h := telegram.Fmt("%s ", v.icon) + x.Line + telegram.Fmt(" — %s", v.what)
			if v.by != "" {
				h += " " + tgWho(people, v.by) + telegram.Fmt(" %s", a.tgWhen(v.at, p.PostedAt))
			}
			if v.note != "" {
				h += ": " + telegram.I(telegram.ClipTo(v.note, 120))
			}
			return h
		})
	}
	if string(text) != d.Text {
		show := text
		if p.Kind == tgPostDigest {
			show = tgStamped(text, "atualizado "+a.tgWhen(now, p.PostedAt))
		}
		if err := c.EditMessageText(ctx, p.ChatID, p.MessageID, show, kb); err != nil {
			refused, ok := errors.AsType[*telegram.APIError](err)
			switch {
			case !ok || refused.Code == 429 || refused.Code >= 500:
				return err // o Telegram não respondeu, ou pediu para esperar: fica para a próxima
			case !strings.Contains(refused.Description, "not modified"): // apagada no canal, ou o robô saiu dele
				return a.store.DeleteTelegramPost(ctx, p.ChatID, p.MessageID)
			}
		}
	}
	if over {
		return a.store.DeleteTelegramPost(ctx, p.ChatID, p.MessageID)
	}
	if string(text) == d.Text {
		return nil
	}
	d.Text, p.UpdatedAt = string(text), now
	raw, err := json.Marshal(d)
	if err != nil {
		return err
	}
	p.Items = raw
	return a.store.SaveTelegramPost(ctx, p)
}

// tgStamped põe, na primeira linha, quando a mensagem foi atualizada.
func tgStamped(text telegram.HTML, when string) telegram.HTML {
	head, rest, _ := strings.Cut(string(text), "\n")
	return telegram.HTML(head) + telegram.Fmt(" <i>(%s)</i>\n", when) + telegram.HTML(rest)
}

// tgAlertText: a mensagem das aprovações novas. said: a linha do que já se decidiu; vazia, espera. over: os botões venceram.
func tgAlertText(d tgPostData, over bool, said func(tgPostItem) telegram.HTML) (telegram.HTML, telegram.Keyboard) {
	var kb telegram.Keyboard
	var list telegram.HTML
	open := 0
	for _, x := range d.Items {
		h := said(x)
		switch {
		case h != "":
		case x.Gone:
			h = "➖ " + x.Line + " — <i>nenhum computador espera mais</i>"
		default:
			open++
			h = "• " + x.Line
			if !over {
				kb = append(kb, tgButton(x.Button, x.Token))
			}
		}
		list += h + "\n"
	}
	if d.More > 0 {
		list += telegram.Fmt("<i>… e mais %d (/pendencias no privado, ou o painel).</i>\n", d.More)
	}
	total := len(d.Items) + d.More
	head := telegram.Fmt("🚨 <b>%s</b>", counted(total, "aprovação pendente", "aprovações pendentes"))
	foot := telegram.HTML("\n<i>Só administradores vinculados podem aprovar. Toque no botão e confirme com o código do autenticador na conversa privada com o robô.</i>")
	switch {
	case open == 0:
		head, foot = "✅ <b>Sem pendências nesta lista</b>", ""
	case open < len(d.Items):
		head = telegram.Fmt("🚨 <b>Aprovações pendentes · %d de %d</b>", open+d.More, total)
	}
	if over && open > 0 {
		foot = "\n<i>Os botões venceram. O que ainda espera está no painel, e no /pendencias, na conversa privada com o robô.</i>"
	}
	return telegram.HTML(strings.TrimRight(string(head+"\n\n"+list+foot), "\n")), kb
}

// tgDigestText: o resumo das pendências, com o dia e a hora dele.
func (a *api) tgDigestText(ctx context.Context, slot string) (telegram.HTML, telegram.Keyboard, error) {
	head := telegram.Fmt("📋 <b>Resumo das pendências</b> · %s", slot)
	text, kb, err := a.tgPendingFor(ctx, tgChannelTTL, head, "<i>Os botões valem 24 horas: o Aprovar abre a confirmação na conversa privada com o robô, com o código do autenticador. "+
		"Só admins vinculados aprovam.</i>")
	if err == nil && kb == nil {
		text = head + "\n\n" + text
	}
	return text, kb, err
}
