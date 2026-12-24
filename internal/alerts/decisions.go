package alerts

import (
	"cmp"
	"context"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/tasantiago/patchd/internal/delivery"
	"github.com/tasantiago/patchd/internal/store"
	"github.com/tasantiago/patchd/internal/tpinstall"
)

// KindApprovals: quem aprovou o quê: as atualizações, os programas e os pedidos da Central, com quem recusou, revogou, parou ou retomou
// (docs/telegram.md). No canal, quem manda é o robô, que não espera os 5 minutos e diz em quantos computadores.
const KindApprovals = "aprovacoes"

// DecisionRecent: o que se decidiu há mais tempo que isso não é novidade (ligar o aviso não conta a história).
const DecisionRecent = 24 * time.Hour

// Deed: o que a pessoa fez.
type Deed string

const (
	Approved Deed = "aprovou"
	Revoked  Deed = "revogou a aprovação de"
	Started  Deed = "ligou a entrega de"
	Halted   Deed = "parou a entrega de"
	Resumed  Deed = "retomou a entrega de"
	Granted  Deed = "aprovou o pedido" // da Central
	Refused  Deed = "recusou o pedido"
)

// De onde a decisão veio.
const (
	ViaPanel = "pelo painel"
	ViaBot   = "pelo robô do Telegram"
	ViaCLI   = "pela linha de comando"
)

// Decision: o que alguém decidiu sobre uma atualização, um programa ou um pedido.
type Decision struct {
	Key            string // a do que já foi dito
	At             time.Time
	By, Via        string // a conta, e por onde
	Deed           Deed
	What           string // "KB5127648", "curl 8.5.0-2ubuntu10.6", "google-chrome 142.0"
	CVEs           int    // quantas a mesma correção fecha (Windows e Mac), das aprovadas de uma vez
	Item, FixedIn  string // a aprovação em Patch (uma delas)
	AppID, Version string // ou a do programa
	Goes           bool   // vai sozinha a cada computador que precisa
	Note           string // a nota da aprovação, ou o motivo da recusa
	Request        store.SelfServiceRequest
}

// DecisionStore é o que Decisions lê.
type DecisionStore interface {
	PatchApprovals(ctx context.Context) ([]store.PatchApproval, error)
	ThirdPartyApprovals(ctx context.Context) ([]store.ThirdPartyApproval, error)
	SelfServiceRequests(ctx context.Context, f store.RequestFilter) ([]store.SelfServiceRequest, error)
	AuditEvents(ctx context.Context, f store.AuditFilter) ([]store.AuditEvent, error)
}

// decisionActions: o que só a trilha sabe: o que foi desfeito, e por onde cada pedido foi decidido.
var decisionActions = []string{"patch.revogar", "terceiros.revogar", "cli.package.revoke", "patch.entrega", "terceiros.entrega", "autoatendimento.aprovar", "autoatendimento.reprovar"}

// cliMark: como a linha de comando assina a aprovação, "root (linha de comando)".
const cliMark = "linha de comando"

// telegramNote: a nota que o robô põe no que se aprova por ele.
const telegramNote = "via Telegram"

// Decisions: as decisões desde since, da mais antiga para a mais nova. As CVEs que uma mesma correção fecha, aprovadas de uma vez, são uma só.
func Decisions(ctx context.Context, st DecisionStore, since time.Time) ([]Decision, error) {
	var out []Decision
	patches, err := st.PatchApprovals(ctx)
	if err != nil {
		return nil, fmt.Errorf("aprovações: %w", err)
	}
	fixes := map[string]int{}
	for _, a := range patches {
		if a.ApprovedAt.Before(since) {
			continue
		}
		d := Decision{At: a.ApprovedAt, Deed: Approved, What: fixLabel(a.Item, a.FixedIn), CVEs: 1, Item: a.Item, FixedIn: a.FixedIn, Goes: a.DeliverSince != nil}
		d.signed(a.ApprovedBy, a.Note)
		d.Key = fmt.Sprintf("aprovou:%s:%s:%d", d.By, d.What, a.ApprovedAt.Unix())
		if i, ok := fixes[d.Key]; ok {
			out[i].CVEs++
			continue
		}
		fixes[d.Key] = len(out)
		out = append(out, d)
	}
	apps, err := st.ThirdPartyApprovals(ctx)
	if err != nil {
		return nil, fmt.Errorf("aprovações: %w", err)
	}
	for _, a := range apps {
		if a.ApprovedAt.Before(since) {
			continue
		}
		d := Decision{At: a.ApprovedAt, Deed: Approved, What: delivery.AppName(a.AppID, a.Version), AppID: a.AppID, Version: a.Version, Goes: a.DeliverSince != nil}
		d.signed(a.ApprovedBy, a.Note)
		d.Key = fmt.Sprintf("aprovou:%s:%s:%d", d.By, d.What, a.ApprovedAt.Unix())
		out = append(out, d)
	}
	events, err := st.AuditEvents(ctx, store.AuditFilter{Actions: decisionActions, Since: since, Limit: store.MaxAuditPage})
	if err != nil {
		return nil, fmt.Errorf("auditoria: %w", err)
	}
	via := map[int64]string{} // de cada pedido
	for _, e := range events {
		if m := requestID.FindStringSubmatch(e.Detail); m != nil && strings.HasPrefix(e.Action, "autoatendimento.") {
			id, _ := strconv.ParseInt(m[1], 10, 64)
			via[id] = eventVia(e)
			continue
		}
		if d, ok := undone(e); ok {
			out = append(out, d)
		}
	}
	requests, err := st.SelfServiceRequests(ctx, store.RequestFilter{DecidedSince: since, Limit: 1000})
	if err != nil {
		return nil, fmt.Errorf("pedidos: %w", err)
	}
	for _, q := range requests {
		d := Decision{Key: fmt.Sprintf("pedido-decidido:%d", q.ID), By: q.DecidedBy, Via: cmp.Or(via[q.ID], ViaPanel), Deed: Granted, Request: q, Note: q.Note,
			What: fmt.Sprintf("nº %d", q.ID), AppID: q.AppID, Version: q.Version}
		switch {
		case q.DecidedAt == nil || q.State != store.RequestApproved && q.State != store.RequestRefused: // o que venceu não é decisão de ninguém
			continue
		case q.State == store.RequestRefused:
			d.Deed = Refused
		}
		d.At = *q.DecidedAt
		out = append(out, d)
	}
	slices.SortStableFunc(out, func(a, b Decision) int { return cmp.Or(a.At.Compare(b.At), strings.Compare(a.What, b.What)) })
	return out, nil
}

var requestID = regexp.MustCompile(`^pedido ([0-9]{1,18}) `)

// signed: quem assinou a aprovação, e por onde. A nota que só diz isso não é nota.
func (d *Decision) signed(by, note string) {
	d.By, d.Via, d.Note = by, ViaPanel, note
	if who, ok := strings.CutSuffix(by, " ("+cliMark+")"); ok {
		d.By, d.Via = who, ViaCLI
	} else if by == cliMark { // as de antes, sem o nome
		d.By, d.Via = "", ViaCLI
	}
	if note == telegramNote {
		d.Via, d.Note = ViaBot, ""
	}
}

func eventVia(e store.AuditEvent) string {
	switch {
	case e.Remote == "telegram":
		return ViaBot
	case e.Source == cliMark:
		return ViaCLI
	}
	return ViaPanel
}

// fixLabel: a correção pelo nome; sem a versão que corrige, o item.
func fixLabel(item, fixedIn string) string {
	if fixedIn == "" {
		return item
	}
	return delivery.FixName(item, fixedIn)
}

// undone lê na trilha a aprovação revogada e a entrega ligada, parada ou retomada. ok falso: não é novidade para ninguém (a versão que outra
// substituiu no mesmo envio, o comando que falhou).
func undone(e store.AuditEvent) (Decision, bool) {
	d := Decision{Key: fmt.Sprintf("decisao:%d", e.ID), At: e.At, By: e.Username, Via: eventVia(e), Deed: Revoked}
	app := strings.HasPrefix(e.Action, "terceiros.") || strings.HasPrefix(e.Action, "cli.package.")
	detail := e.Detail
	switch e.Action {
	case "patch.entrega", "terceiros.entrega":
		i := strings.LastIndex(detail, " · ")
		if i < 0 {
			return d, false
		}
		switch what := detail[i+len(" · "):]; {
		case what == "ligada":
			d.Deed = Started
		case what == "retomada":
			d.Deed = Resumed
		case strings.HasPrefix(what, "parada"):
			d.Deed = Halted
			_, d.Note, _ = strings.Cut(what, "parada, ")
		default:
			return d, false
		}
		detail = detail[:i]
	case "cli.package.revoke":
		m := cliRevoked.FindStringSubmatch(detail)
		if m == nil {
			return d, false
		}
		e.Target, detail = m[1], m[2]
	}
	switch {
	case e.Target == "": // várias de uma vez: a trilha diz quais
		d.What = detail
	case app:
		version, rest, _ := strings.Cut(detail, " · ")
		if strings.HasPrefix(rest, "substituída") {
			return d, false
		}
		d.AppID, d.Version = e.Target, version
		if rest == "nos Macs" {
			d.AppID = tpinstall.MacApproval(e.Target)
		}
		d.What = delivery.AppName(d.AppID, d.Version)
	default:
		d.Item, d.FixedIn = e.Target, strings.TrimPrefix(detail, "correção ")
		d.What = fixLabel(d.Item, d.FixedIn)
		if d.Deed == Revoked && !strings.HasPrefix(d.What, d.Item) { // as outras CVEs da mesma correção continuam aprovadas
			d.What += " (" + d.Item + ")"
		}
	}
	return d, d.What != ""
}

var cliRevoked = regexp.MustCompile(`^-{1,2}app[ =](\S+) -{1,2}version[ =](\S+) → ok$`)

// Together junta o que a mesma pessoa fez do mesmo jeito: uma aprovação de vinte correções é uma notícia só.
func Together(list []Decision) (out [][]Decision) {
	at := map[string]int{}
	for _, d := range list {
		k := strings.Join([]string{d.By, d.Via, string(d.Deed), strconv.FormatBool(d.Goes), d.Note}, "\x00")
		if d.Request.ID != 0 { // cada pedido tem o motivo dele
			k = strings.Join([]string{d.By, d.Via, string(d.Deed)}, "\x00")
		}
		i, ok := at[k]
		if !ok {
			i, at[k] = len(out), len(out)
			out = append(out, nil)
		}
		out[i] = append(out[i], d)
	}
	return out
}

// Sentence: "aprovou 3 atualizações", "recusou o pedido nº 12", "revogou a aprovação de curl 8.5.0". name: o nome de cada coisa.
func Sentence(g []Decision, name func(Decision) string) string {
	d := g[0]
	switch n := len(g); {
	case n == 1:
		return string(d.Deed) + " " + name(d)
	case d.Deed == Granted:
		return fmt.Sprintf("aprovou %d pedidos", n)
	case d.Deed == Refused:
		return fmt.Sprintf("recusou %d pedidos", n)
	default:
		return fmt.Sprintf("%s %d atualizações", d.Deed, n)
	}
}

// approvals: quem aprovou o quê, uma mensagem por passada.
func (w *Watcher) approvals(ctx context.Context, now time.Time) ([]message, error) {
	list, err := Decisions(ctx, w.Store, now.Add(-DecisionRecent))
	if err != nil {
		return nil, err
	}
	keys := make([]string, len(list))
	for i, d := range list {
		keys[i] = d.Key
	}
	idx, err := w.fresh(ctx, keys)
	if err != nil || len(idx) == 0 {
		return nil, err
	}
	m := message{kind: KindApprovals}
	news := make([]Decision, len(idx))
	var names map[string]string
	for i, k := range idx {
		news[i], m.keys = list[k], append(m.keys, keys[k])
		if list[k].Request.ID != 0 && names == nil {
			if names, err = w.machineNames(ctx); err != nil {
				return nil, err
			}
		}
	}
	line := func(d Decision) string {
		q := d.Request
		switch {
		case q.ID != 0:
			return fmt.Sprintf("%s: %s %s %s, de %s em %s", d.What, q.Action, q.AppID, q.Version, q.Account, cmp.Or(names[q.MachineID], short(q.MachineID)))
		case d.CVEs > 1:
			return fmt.Sprintf("%s (%d CVEs)", d.What, d.CVEs)
		}
		return oneLine(d.What, 300)
	}
	groups := Together(news)
	who := map[string]bool{}
	var b strings.Builder
	for i, g := range groups {
		d := g[0]
		by := cmp.Or(d.By, "alguém da TI")
		who[by] = true
		if i > 0 {
			b.WriteString("\n\n")
		}
		fmt.Fprintf(&b, "%s, %s, em %s: %s", by, d.Via, stamp(g[len(g)-1].At), Sentence(g, line))
		for n, x := range g {
			if len(g) > 1 && n == maxListed {
				b.WriteString(more(len(g)))
				break
			}
			if len(g) > 1 {
				b.WriteString("\n- " + line(x))
			}
			if x.Request.ID != 0 && x.Note != "" {
				b.WriteString("\n  Motivo: " + oneLine(x.Note, 300))
			}
		}
		if d.Request.ID == 0 && d.Note != "" {
			b.WriteString("\nNota: " + oneLine(d.Note, 300))
		}
		if d.Goes {
			b.WriteString("\nVai sozinha a cada computador que precisa.")
		}
	}
	m.subject = fmt.Sprintf("%d decisões de %d pessoa(s)", len(news), len(who))
	if len(groups) == 1 {
		m.subject = cmp.Or(news[0].By, "alguém da TI") + " " + Sentence(news, line)
	}
	m.body = b.String() + w.link("/painel/patch?status=aprovados")
	return []message{m}, nil
}
