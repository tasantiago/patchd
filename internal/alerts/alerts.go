// Package alerts decide o que vira e-mail para a equipe (Aula 18.6): pedidos do
// autoatendimento esperando a TI, campanhas que pararam sozinhas e máquinas cuja busca na
// fonte principal falha. Cada aviso tem uma chave; a chave mandada fica no banco e o mesmo
// aviso não sai de novo (nem depois de reiniciar o servidor).
package alerts

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/tasantiago/patchd/internal/aftereffect"
	"github.com/tasantiago/patchd/internal/campaign"
	"github.com/tasantiago/patchd/internal/delivery"
	"github.com/tasantiago/patchd/internal/helpdesk"
	"github.com/tasantiago/patchd/internal/identity"
	"github.com/tasantiago/patchd/internal/perfeval"
	"github.com/tasantiago/patchd/internal/posture"
	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/provision"
	"github.com/tasantiago/patchd/internal/store"
)

// Tipos de aviso (PATCHD_NOTIFY_EVENTS).
const (
	KindRequests  = "pedidos"
	KindCampaigns = "campanhas"
	KindSources   = "fontes"
	// KindSecurity: as ações sensíveis da auditoria (tela remota pedida, senha da
	// BIOS revelada, terminal, usuários e chaves, trilha quebrada...). Fora do padrão: quem
	// quer, marca (não muda a caixa de entrada de ninguém sem pedir).
	KindSecurity = "seguranca"
	// KindSuggestions: as sugestões de programa novas da Central de software (o que os usuários
	// não acharam na loja). Fora do padrão, como a segurança: quem quer, marca.
	KindSuggestions = "sugestoes"
	// KindPerf: os alertas de desempenho que abriram (CPU, memória, disco; docs/monitoramento.md).
	KindPerf = "desempenho"
	// KindDevices: a segurança de um computador piorou (firewall desligado, antivírus parado,
	// administrador novo; docs/seguranca-dispositivos.md).
	KindDevices = "dispositivos"
	// KindHelp: um pedido de ajuda novo pela Central (docs/pedir-ajuda.md). No canal, quem manda é
	// o robô, com o botão.
	KindHelp = "ajuda"
	// KindPrograms: um programa da lista de não autorizados apareceu num computador
	// (docs/programas-nao-autorizados.md).
	KindPrograms = "programas"
	// KindSystems: um sistema da instituição caiu ou voltou, ou o certificado dele vai vencer
	// (docs/sistemas.md). No canal, quem manda é o robô, que não espera os 5 minutos.
	KindSystems = "sistemas"
)

// Kinds: todos os conhecidos, na ordem do e-mail.
var Kinds = []string{KindRequests, KindApprovals, KindSuggestions, KindCampaigns, KindSources, KindEnroll, KindSecurity, KindPerf, KindDevices, KindPrograms, KindHelp, KindSystems, KindProvision, KindArrivals}

// DefaultKinds: os ligados quando o parâmetro está vazio (os de antes do aviso de segurança).
var DefaultKinds = []string{KindRequests, KindCampaigns, KindSources}

// TelegramDefaultKinds: os ligados no canal do Telegram quando o parâmetro está vazio. O canal
// é da equipe que atende: vão também quem aprovou o quê, quem não consegue se registrar, as ações sensíveis e os alertas de desempenho.
var TelegramDefaultKinds = []string{KindRequests, KindApprovals, KindCampaigns, KindSources, KindEnroll, KindSecurity, KindPerf, KindDevices, KindPrograms, KindHelp, KindSystems, KindProvision, KindArrivals}

// Store é o que o laço lê e grava.
type Store interface {
	SelfServiceRequests(ctx context.Context, f store.RequestFilter) ([]store.SelfServiceRequest, error)
	SelfServiceSuggestions(ctx context.Context, f store.SuggestionFilter) ([]store.SelfServiceSuggestion, error)
	Campaigns(ctx context.Context, limit int) ([]campaign.Campaign, error)
	CampaignRepeats(ctx context.Context) ([]campaign.Repeat, error)
	LatestRun(ctx context.Context, origin int64) (campaign.Campaign, bool, error)
	delivery.ReviewStore
	aftereffect.Store
	SourceFailures(ctx context.Context, machineID string) ([]store.SourceFailure, error)
	RefusedEnrollments(ctx context.Context) ([]identity.RefusedEnrollment, error)
	EnrollmentTokens(ctx context.Context) ([]identity.EnrollmentToken, error)
	CentralsGone(ctx context.Context) ([]store.CentralGone, error)
	Recoveries(ctx context.Context, f store.RecoveryFilter) ([]store.Recovery, error)
	AuditEvents(ctx context.Context, f store.AuditFilter) ([]store.AuditEvent, error)
	PerfAlerts(ctx context.Context, f store.PerfAlertFilter) ([]store.PerfAlert, error)
	AntivirusAlerts(ctx context.Context, f store.AntivirusFilter) ([]store.AntivirusAlert, error)
	PostureEvents(ctx context.Context, f store.PostureEventFilter) ([]store.PostureEvent, error)
	BIOSChanges(ctx context.Context, f store.BIOSChangeFilter) ([]store.BIOSChange, error)
	SupportIncidents(ctx context.Context, f store.SupportIncidentFilter) ([]store.SupportIncident, error)
	SoftwareFindings(ctx context.Context, f store.SoftwareFindingFilter) ([]store.SoftwareFinding, error)
	SoftwareRules(ctx context.Context) ([]store.SoftwareRule, error)
	HelpTickets(ctx context.Context, f store.HelpFilter) ([]helpdesk.Ticket, error)
	SystemOutages(ctx context.Context, since time.Time, limit int) ([]store.SystemOutage, error)
	MissingSightings(ctx context.Context, f store.SightingFilter) ([]store.MissingSighting, error)
	Isolations(ctx context.Context, f store.IsolationFilter) ([]store.Isolation, error)
	BaitHits(ctx context.Context, f store.BaitFilter) ([]store.BaitHit, error)
	ProvisionOrders(ctx context.Context, f store.ProvisionFilter) ([]provision.Order, error)
	Machines(ctx context.Context) ([]protocol.MachineSummary, error)
	NotificationsSent(ctx context.Context, keys []string) (map[string]bool, error)
	MarkNotificationsSent(ctx context.Context, keys []string, at time.Time) error
	PruneNotifications(ctx context.Context, before time.Time) (int64, error)
}

// Sender manda o e-mail (internal/notify).
type Sender interface {
	Send(ctx context.Context, subject, body string) error
}

const (
	// campaignRecent: campanha pausada há mais tempo que isso não é novidade (a primeira
	// passada, logo depois de ligar as notificações, não manda as pausas de meses atrás).
	campaignRecent = 7 * 24 * time.Hour
	// keepKeys: as chaves mandadas ficam 90 dias.
	keepKeys = 90 * 24 * time.Hour
	// maxListed: as linhas de cada e-mail; o resto vira "e mais N".
	maxListed = 20
)

// Watcher olha o estado e manda o que for novo.
type Watcher struct {
	Store Store
	Mail  Sender
	Kinds []string // nil: os padrão; vazio: nenhum
	// Resolved: avisa também o que voltou ao normal, do que este canal já tinha avisado.
	Resolved  bool
	PublicURL string // para os links; vazio: sem links
	Logger    *slog.Logger
	Now       func() time.Time

	// Arrivals: quem está ligado e sem o agente (arrivals.go). nil: não se sabe.
	Arrivals    func(context.Context) ([]Arrival, error)
	lastArrival time.Time

	// Wake adianta a próxima passada (Bell): o que não espera os 5 minutos. nil: nunca.
	Wake chan struct{}

	effect aftereffect.Service // o que começou depois de uma atualização (effects.go)
	sent   Unsaved             // o que saiu e o banco ainda não guardou
}

// message reúne as apresentações do mesmo aviso e as chaves que ele cobre.
type message struct {
	kind, subject, body string
	card                Card
	keys                []string
	urgent              bool // toca mesmo no horário de silêncio
}

// ParseKinds lê PATCHD_NOTIFY_EVENTS ("pedidos,sugestoes,campanhas,fontes,seguranca"; vazio: os padrão).
func ParseKinds(v string) ([]string, error) { return ParseKindsOr(v, DefaultKinds) }

// ParseKindsOr: como o ParseKinds, com outro padrão para o vazio (o do Telegram).
func ParseKindsOr(v string, def []string) ([]string, error) {
	if strings.TrimSpace(v) == "" {
		return slices.Clone(def), nil
	}
	var out []string
	for _, k := range strings.Split(v, ",") {
		k = strings.ToLower(strings.TrimSpace(k))
		if k == "" {
			continue
		}
		if !slices.Contains(Kinds, k) {
			return nil, fmt.Errorf("PATCHD_NOTIFY_EVENTS: %q desconhecido (use %s)", k, strings.Join(Kinds, ", "))
		}
		if !slices.Contains(out, k) {
			out = append(out, k)
		}
	}
	return out, nil
}

func (w *Watcher) on(kind string) bool {
	if w.Kinds == nil {
		return slices.Contains(DefaultKinds, kind)
	}
	return slices.Contains(w.Kinds, kind)
}

func (w *Watcher) link(path string) string {
	if w.PublicURL == "" {
		return ""
	}
	return "\n\n" + strings.TrimRight(w.PublicURL, "/") + path
}

func (w *Watcher) send(ctx context.Context, m message) error {
	if channel, ok := w.Mail.(CardSender); ok && m.card.Title != "" {
		return channel.SendCard(ctx, m.card, w.PublicURL, m.urgent)
	}
	if u, ok := w.Mail.(UrgentSender); ok && m.urgent {
		return u.SendUrgent(ctx, m.subject, m.body)
	}
	return w.Mail.Send(ctx, m.subject, m.body)
}

// Step registra só os avisos aceitos pelo canal. Os que falham voltam na próxima passada.
func (w *Watcher) Step(ctx context.Context) (sent int, err error) {
	now := w.Now().UTC()
	msgs, errs := w.collect(ctx, now)
	for _, m := range msgs {
		if err := w.send(ctx, m); err != nil {
			errs = append(errs, fmt.Errorf("aviso de %s: %w", m.kind, err))
			continue
		}
		if m.kind == KindArrivals {
			w.lastArrival = now
		}
		if err := w.sent.Mark(ctx, w.Store, m.keys, now); err != nil {
			// Mandado e não guardado: fica na memória e não sai de novo (só depois de reiniciar o servidor).
			errs = append(errs, fmt.Errorf("guardar o aviso de %s: %w", m.kind, err))
			continue
		}
		sent++
		if w.Logger != nil {
			w.Logger.Info("notificação enviada", "tipo", m.kind, "avisos", len(m.keys))
		}
	}
	if _, err := w.Store.PruneNotifications(ctx, now.Add(-keepKeys)); err != nil {
		errs = append(errs, err)
	}
	return sent, errors.Join(errs...)
}

// Mail é um e-mail que a passada mandaria.
type Mail struct{ Kind, Subject, Body string }

// Preview mostra o que a próxima passada mandaria, sem mandar nem marcar
// (patchd-server notify pending).
func (w *Watcher) Preview(ctx context.Context) ([]Mail, error) {
	msgs, errs := w.collect(ctx, w.Now().UTC())
	out := make([]Mail, 0, len(msgs))
	for _, m := range msgs {
		out = append(out, Mail{m.kind, m.subject, m.body})
	}
	return out, errors.Join(errs...)
}

// collect monta os avisos novos de cada tipo ligado.
func (w *Watcher) collect(ctx context.Context, now time.Time) ([]message, []error) {
	var msgs []message
	var errs []error
	m, err := w.baits(ctx, now) // sai sempre, e antes de tudo: são minutos
	errs = append(errs, err)
	msgs = append(msgs, m...)
	m, err = w.missing(ctx, now) // sai sempre, e antes dos outros
	errs = append(errs, err)
	msgs = append(msgs, m...)
	m, err = w.isolations(ctx, now) // idem: é um incidente em andamento
	errs = append(errs, err)
	msgs = append(msgs, m...)
	if w.on(KindRequests) {
		m, err := w.requests(ctx)
		errs = append(errs, err)
		msgs = append(msgs, m...)
	}
	if w.on(KindApprovals) {
		m, err := w.approvals(ctx, now)
		errs = append(errs, err)
		msgs = append(msgs, m...)
	}
	if w.on(KindSuggestions) {
		m, err := w.suggestions(ctx)
		errs = append(errs, err)
		msgs = append(msgs, m...)
	}
	if w.on(KindCampaigns) {
		m, err := w.campaigns(ctx, now)
		errs = append(errs, err)
		msgs = append(msgs, m...)
		m, err = w.repeats(ctx, now)
		errs = append(errs, err)
		msgs = append(msgs, m...)
		m, err = w.deliveries(ctx, now)
		errs = append(errs, err)
		msgs = append(msgs, m...)
		m, err = w.effects(ctx, now)
		errs = append(errs, err)
		msgs = append(msgs, m...)
	}
	if w.on(KindSources) {
		m, err := w.sources(ctx)
		errs = append(errs, err)
		msgs = append(msgs, m...)
	}
	if w.on(KindEnroll) {
		m, err := w.enrollments(ctx, now)
		errs = append(errs, err)
		msgs = append(msgs, m...)
	}
	if w.on(KindSecurity) {
		m, err := w.security(ctx, now)
		errs = append(errs, err)
		msgs = append(msgs, m...)
	}
	if w.on(KindPerf) {
		m, err := w.perf(ctx, now)
		errs = append(errs, err)
		msgs = append(msgs, m...)
	}
	if w.on(KindDevices) {
		m, err := w.devices(ctx, now)
		errs = append(errs, err)
		msgs = append(msgs, m...)
		m, err = w.antivirus(ctx)
		errs = append(errs, err)
		msgs = append(msgs, m...)
		m, err = w.bios(ctx, now)
		errs = append(errs, err)
		msgs = append(msgs, m...)
		m, err = w.support(ctx, now)
		errs = append(errs, err)
		msgs = append(msgs, m...)
	}
	if w.on(KindPrograms) {
		m, err := w.programs(ctx, now)
		errs = append(errs, err)
		msgs = append(msgs, m...)
	}
	if w.on(KindHelp) {
		m, err := w.help(ctx, now)
		errs = append(errs, err)
		msgs = append(msgs, m...)
	}
	if w.on(KindSystems) {
		m, err := w.systems(ctx, now)
		errs = append(errs, err)
		msgs = append(msgs, m...)
	}
	if w.on(KindProvision) {
		m, err := w.provisioning(ctx, now)
		errs = append(errs, err)
		msgs = append(msgs, m...)
	}
	if w.on(KindArrivals) {
		m, err := w.arrivals(ctx, now)
		errs = append(errs, err)
		msgs = append(msgs, m...)
	}
	if w.Resolved {
		m, err := w.resolved(ctx, now)
		errs = append(errs, err)
		msgs = append(msgs, m...)
	}
	return msgs, errs
}

// deviceRecent: a mudança mais velha que isso não é novidade (a primeira passada depois de
// ligar o aviso não conta a história).
const deviceRecent = 24 * time.Hour

// devices: um aviso com os computadores cuja segurança piorou, juntos por conferência: uma
// política que desliga o firewall do parque sai em uma linha, não em mil.
func (w *Watcher) devices(ctx context.Context, now time.Time) ([]message, error) {
	list, err := w.Store.PostureEvents(ctx, store.PostureEventFilter{Since: now.Add(-deviceRecent), Worse: true, Limit: 2000})
	if err != nil {
		return nil, fmt.Errorf("segurança dos dispositivos: %w", err)
	}
	keys := make([]string, len(list))
	for i, e := range list {
		keys[i] = fmt.Sprintf("dispositivo:%d", e.ID)
	}
	idx, err := w.fresh(ctx, keys)
	if err != nil || len(idx) == 0 {
		return nil, err
	}
	names, err := w.machineNames(ctx)
	if err != nil {
		return nil, err
	}
	var mk []string
	byCheck := map[string][]store.PostureEvent{}
	seen := map[string]bool{}
	for _, i := range idx {
		e := list[i]
		mk = append(mk, keys[i])
		seen[e.MachineID] = true
		byCheck[e.Check] = append(byCheck[e.Check], e)
	}
	var b strings.Builder
	card := Card{
		Icon: "🛡️", Title: "Queda na proteção dos dispositivos", Summary: counted(len(seen), "computador afetado", "computadores afetados"),
		Hint: "Confira o risco e como corrigir na aba Segurança de cada computador.", Path: "/painel/seguranca",
	}
	fmt.Fprintf(&b, "A segurança de %d computador(es) piorou:\n", len(seen))
	for _, c := range posture.Checks {
		evs := byCheck[c.ID]
		if len(evs) == 0 {
			continue
		}
		fmt.Fprintf(&b, "\n%s (%d)", c.Label, len(evs))
		card.More += max(0, len(evs)-maxDeviceLines)
		for n, e := range evs {
			if n == maxDeviceLines {
				fmt.Fprintf(&b, "\n- … e mais %d", len(evs)-n)
				break
			}
			host := names[e.MachineID]
			if host == "" {
				host = short(e.MachineID)
			}
			card.Lines = append(card.Lines, Line{Icon: "💻", Label: host, Text: c.Label, Detail: cmp.Or(e.Detail, e.To.Label())})
			fmt.Fprintf(&b, "\n- %s · %s", host, oneLine(cmp.Or(e.Detail, e.To.Label()), 160))
		}
		b.WriteString("\n")
	}
	b.WriteString("\nO risco e como corrigir: aba Segurança do computador, no painel.")
	b.WriteString(w.link(card.Path))
	return []message{{kind: KindDevices, card: card, subject: fmt.Sprintf("%d computador(es) menos protegido(s)", len(seen)), body: b.String(), keys: mk}}, nil
}

const maxDeviceLines = 8

// machineNames: o nome de cada máquina, pelo ID.
func (w *Watcher) machineNames(ctx context.Context) (map[string]string, error) {
	ms, err := w.Store.Machines(ctx)
	if err != nil {
		return nil, err
	}
	names := make(map[string]string, len(ms))
	for _, m := range ms {
		names[m.ID] = m.Hostname
	}
	return names, nil
}

// fresh tira as chaves já mandadas; devolve os índices dos que ficam.
func (w *Watcher) fresh(ctx context.Context, keys []string) ([]int, error) {
	done, err := w.sent.Sent(ctx, w.Store, keys)
	if err != nil {
		return nil, err
	}
	var idx []int
	for i, k := range keys {
		if !done[k] {
			idx = append(idx, i)
		}
	}
	return idx, nil
}

func stamp(t time.Time) string { return t.UTC().Format("02/01 15:04") + " UTC" }

func more(n int) string {
	if n > maxListed {
		return fmt.Sprintf("\n… e mais %d.", n-maxListed)
	}
	return ""
}

// requests: um e-mail com os pedidos novos esperando a TI.
func (w *Watcher) requests(ctx context.Context) ([]message, error) {
	list, err := w.Store.SelfServiceRequests(ctx, store.RequestFilter{Waiting: true, Limit: 500})
	if err != nil {
		return nil, fmt.Errorf("pedidos: %w", err)
	}
	keys := make([]string, len(list))
	for i, q := range list {
		keys[i] = fmt.Sprintf("pedido:%d", q.ID)
	}
	idx, err := w.fresh(ctx, keys)
	if err != nil || len(idx) == 0 {
		return nil, err
	}
	var b strings.Builder
	fmt.Fprintf(&b, "%d pedido(s) novo(s) do autoatendimento aguardando a TI (%d no total na fila):\n", len(idx), len(list))
	var mk []string
	for n, i := range idx {
		q := list[i]
		mk = append(mk, keys[i])
		if n < maxListed {
			fmt.Fprintf(&b, "\n- nº %d · %s %s (%s) · %s · máquina %s · %s", q.ID, q.Action, q.AppID, q.Version, q.Account, short(q.MachineID), stamp(q.CreatedAt))
		}
	}
	b.WriteString(more(len(idx)))
	b.WriteString("\n\nSem decisão em 7 dias, o pedido expira. Aprovar e recusar: Atendimento › Pedidos de software, ou no terminal (patchd-server selfservice requests).")
	b.WriteString(w.link("/painel/autoatendimento"))
	return []message{{kind: KindRequests, subject: fmt.Sprintf("%d pedido(s) aguardando a TI", len(idx)), body: b.String(), keys: mk}}, nil
}

// suggestions: um e-mail com as sugestões de programa novas (as que ninguém da TI respondeu).
// Só o nome e quem sugeriu: o texto do usuário fica no painel.
func (w *Watcher) suggestions(ctx context.Context) ([]message, error) {
	list, err := w.Store.SelfServiceSuggestions(ctx, store.SuggestionFilter{Open: true, Limit: 500})
	if err != nil {
		return nil, fmt.Errorf("sugestões: %w", err)
	}
	var news []store.SelfServiceSuggestion
	for _, s := range list {
		if s.State == protocol.SuggestionNew {
			news = append(news, s)
		}
	}
	keys := make([]string, len(news))
	for i, s := range news {
		keys[i] = fmt.Sprintf("sugestao:%d", s.ID)
	}
	idx, err := w.fresh(ctx, keys)
	if err != nil || len(idx) == 0 {
		return nil, err
	}
	var b strings.Builder
	card := Card{
		Icon: "💬", Title: counted(len(idx), "nova sugestão de programa", "novas sugestões de programa"),
		Summary: fmt.Sprintf("Central de software · %d sem resposta", len(news)),
		Hint:    "Avalie as sugestões no painel. A resposta aparece na Central de software.",
		More:    max(0, len(idx)-maxListed), Path: "/painel/autoatendimento#sugestoes",
	}
	fmt.Fprintf(&b, "%d sugestão(ões) de programa nova(s) na Central de software (%d sem resposta no total):\n", len(idx), len(news))
	var mk []string
	for n, i := range idx {
		s := news[i]
		mk = append(mk, keys[i])
		if n < maxListed {
			card.Lines = append(card.Lines, Line{Icon: "📦", Label: s.Name, Code: fmt.Sprintf("#%d", s.ID), Text: s.Account, At: s.CreatedAt})
			fmt.Fprintf(&b, "\n- nº %d · %q · %s · %s", s.ID, s.Name, s.Account, stamp(s.CreatedAt))
		}
	}
	b.WriteString(more(len(idx)))
	b.WriteString("\n\nResponder (vamos avaliar, incluído ou recusado): Atendimento › Pedidos de software, cartão Sugestões de programa. O usuário vê a resposta na Central.")
	b.WriteString(w.link(card.Path))
	return []message{{kind: KindSuggestions, card: card, subject: fmt.Sprintf("%d sugestão(ões) de programa", len(idx)), body: b.String(), keys: mk}}, nil
}

// campaigns: um e-mail por campanha que o servidor pausou (a pausa do admin não avisa).
func (w *Watcher) campaigns(ctx context.Context, now time.Time) ([]message, error) {
	list, err := w.Store.Campaigns(ctx, 200)
	if err != nil {
		return nil, fmt.Errorf("campanhas: %w", err)
	}
	var cs []campaign.Campaign
	var keys []string
	for _, c := range list {
		if c.State != campaign.StatePaused || c.PausedByPerson() || now.Sub(c.UpdatedAt) > campaignRecent {
			continue
		}
		cs = append(cs, c)
		keys = append(keys, fmt.Sprintf("campanha:%d:%d", c.ID, c.UpdatedAt.Unix()))
	}
	idx, err := w.fresh(ctx, keys)
	if err != nil {
		return nil, err
	}
	var out []message
	for _, i := range idx {
		c := cs[i]
		card := Card{
			Icon: "⏸️", Title: "Campanha pausada automaticamente", Path: fmt.Sprintf("/painel/campanhas/%d", c.ID), Campaign: c.ID,
			Lines: []Line{
				{Icon: "📋", Label: c.Name, Code: fmt.Sprintf("#%d", c.ID), Text: c.Target(), At: c.UpdatedAt},
				{Icon: "⚠️", Label: "Motivo", Detail: shortDetail(c.Detail)},
				{Icon: "👤", Label: "Criada por", Text: cmp.Or(c.CreatedBy, "alguém da TI"), At: c.CreatedAt},
			},
			Hint: "Corrija a causa da pausa e retome a campanha para liberar as próximas etapas.",
		}
		body := fmt.Sprintf("A campanha nº %d (%s, %s) parou sozinha em %s:\n\n%s\n\nQuem criou: %s, em %s.\n\nAs etapas seguintes só são liberadas depois de resolver e retomar (painel ou patchd-server campaign resume).",
			c.ID, c.Name, c.Target(), stamp(c.UpdatedAt), shortDetail(c.Detail), cmp.Or(c.CreatedBy, "alguém da TI"), stamp(c.CreatedAt)) + w.link(card.Path)
		out = append(out, message{kind: KindCampaigns, card: card, subject: "Campanha pausada: " + c.Name, body: body, keys: []string{keys[i]}})
	}
	return out, nil
}

// repeats: a campanha que repete e não executou na data, com o motivo.
func (w *Watcher) repeats(ctx context.Context, now time.Time) ([]message, error) {
	list, err := w.Store.CampaignRepeats(ctx)
	if err != nil {
		return nil, fmt.Errorf("campanhas que repetem: %w", err)
	}
	var rs []campaign.Repeat
	var keys []string
	for _, r := range list {
		if r.NoteAt != nil && now.Sub(*r.NoteAt) <= campaignRecent {
			rs = append(rs, r)
			keys = append(keys, fmt.Sprintf("repeticao:%d:%d", r.OriginID, r.NoteAt.Unix()))
		}
	}
	idx, err := w.fresh(ctx, keys)
	if err != nil {
		return nil, err
	}
	var out []message
	for _, i := range idx {
		r := rs[i]
		c, ok, err := w.Store.LatestRun(ctx, r.OriginID)
		if err != nil {
			return out, err
		}
		if !ok {
			continue
		}
		card := Card{
			Icon: "📅", Title: "Campanha agendada não executada", Path: fmt.Sprintf("/painel/campanhas/%d#repetir", c.ID),
			Lines: []Line{
				{Icon: "📋", Label: c.Name, Text: r.String(), At: *r.NoteAt},
				{Icon: "⚠️", Label: "Motivo", Detail: shortDetail(r.Note)},
				{Icon: "👤", Label: "Agendada por", Text: cmp.Or(r.SetBy, "alguém da TI")},
				{Icon: "🕒", Label: "Próxima tentativa", At: r.NextAt},
			},
			Hint: "Para antecipar a tentativa, corrija o problema e selecione Executar de novo no painel.",
		}
		body := fmt.Sprintf("A campanha %q repete %s, e a execução de %s não saiu:\n\n%s.\n\nA próxima tentativa é em %s. Para não esperar, resolva e use Executar de novo na página da campanha.\n\nQuem ligou a repetição: %s.",
			c.Name, r.String(), stamp(*r.NoteAt), strings.TrimSuffix(shortDetail(r.Note), "."), stamp(r.NextAt), cmp.Or(r.SetBy, "alguém da TI")) + w.link(card.Path)
		out = append(out, message{kind: KindCampaigns, card: card, subject: "Campanha que repete não executou: " + c.Name, body: body, keys: []string{keys[i]}})
	}
	return out, nil
}

// sources: um e-mail com as máquinas que passaram a falhar na fonte principal (o catálogo
// offline só confere, não avisa). A chave leva a última resposta boa: enquanto a falha
// continua, a chave é a mesma; voltou e falhou de novo, é aviso novo.
func (w *Watcher) sources(ctx context.Context) ([]message, error) {
	all, err := w.Store.SourceFailures(ctx, "")
	if err != nil {
		return nil, fmt.Errorf("fontes: %w", err)
	}
	var list []store.SourceFailure
	var keys []string
	for _, f := range all {
		if f.Source == "wua-offline" || f.Source == "wua-microsoft" { // só conferem / reserva: não avisam
			continue
		}
		var ok int64
		if f.LastOK != nil {
			ok = f.LastOK.Unix()
		}
		list = append(list, f)
		keys = append(keys, fmt.Sprintf("fonte:%s:%s:%d", f.MachineID, f.Source, ok))
	}
	idx, err := w.fresh(ctx, keys)
	if err != nil || len(idx) == 0 {
		return nil, err
	}
	var b strings.Builder
	card := Card{
		Icon: "⚠️", Title: "Falha na busca de atualizações", Path: "/painel/patch?aba=geral",
		Summary: counted(len(idx), "nova falha", "novas falhas"),
		Hint:    "Confira se o computador consegue acessar a fonte de atualizações.",
		More:    max(0, len(idx)-maxListed),
	}
	if len(idx) != len(list) {
		card.Summary += fmt.Sprintf(" · %d no total", len(list))
	}
	fmt.Fprintf(&b, "%d máquina(s) passaram a falhar na busca de atualizações (%d com falha agora):\n", len(idx), len(list))
	var mk []string
	for n, i := range idx {
		f := list[i]
		mk = append(mk, keys[i])
		if n >= maxListed {
			continue
		}
		host := cmp.Or(f.Hostname, short(f.MachineID))
		since := "nenhuma resposta guardada"
		last := Line{Continuation: true, Icon: "🕒", Text: "Sem resposta anterior registrada"}
		if f.LastOK != nil {
			since = "última resposta em " + stamp(*f.LastOK)
			last.Text, last.TimeLabel, last.At = "", "Última resposta em", *f.LastOK
		}
		card.Lines = append(card.Lines,
			Line{Icon: "💻", Label: host, Code: f.Source},
			last,
			Line{Continuation: true, Icon: "🔎", Code: oneLine(f.Error, 160)},
		)
		fmt.Fprintf(&b, "\n- %s · %s · %s · %s", host, f.Source, since, oneLine(f.Error, 160))
	}
	b.WriteString(more(len(idx)))
	b.WriteString("\n\nSem a fonte, a máquina não recebe atualização por ela. Roteiro: docs/operacao.md, \"Fonte de busca falhando\".")
	b.WriteString(w.link(card.Path))
	return []message{{kind: KindSources, card: card, subject: fmt.Sprintf("%d máquina(s) com a busca falhando", len(idx)), body: b.String(), keys: mk}}, nil
}

func short(id string) string {
	if len(id) > 8 {
		return id[:8]
	}
	return id
}

func oneLine(s string, n int) string {
	s = strings.Join(strings.Fields(s), " ")
	if s == "" {
		return "sem detalhe"
	}
	if r := []rune(s); len(r) > n {
		return string(r[:n]) + "…"
	}
	return s
}

// shortDetail: o detalhe da campanha sem a lista dos jobs (centenas, num parque grande); a
// lista fica no painel.
func shortDetail(d string) string {
	if i := strings.Index(d, ". Jobs: "); i >= 0 {
		return d[:i+1] + " A lista dos jobs está no painel."
	}
	return d
}

// SecurityActions: as ações da auditoria que geram o aviso de segurança, com o nome no e-mail.
var SecurityActions = map[string]string{ // #nosec G101 -- nomes de ações da auditoria e rótulos, não credenciais
	"login.ataque":                "muitas senhas erradas no painel, vindas do mesmo endereço em 15 minutos: alguém pode estar tentando adivinhar",
	"registro.ataque":             "computadores demais registrados do mesmo endereço, ou pelo relé, em 15 minutos: se não é uma instalação em lote, o token pode ter sido copiado (revogue-o em Configuração › Agente)",
	"login.codigo_bloqueado":      "alguém acertou a senha desta conta e errou o código do autenticador várias vezes: a senha pode ter vazado, troque-a",
	"login.codigo_reserva":        "login no painel com um código de reserva (sem o autenticador)",
	"fator.cadastrar":             "segundo fator cadastrado numa conta do painel (se não foi a própria pessoa, a senha dela vazou)",
	"fator.zerar":                 "segundo fator de uma conta removido por outro administrador",
	"cli.user.factor-reset":       "segundo fator de uma conta removido (terminal)",
	"tela.abrir":                  "tela remota pedida (ver ou controlar a tela de uma máquina)",
	"tela.abrir_sem_pergunta":     "tela remota pedida sem perguntar, num computador com a exceção das TVs e dos painéis",
	"tela.sem_pergunta.autorizar": "a tela de um computador passou a abrir sem perguntar (exceção para TV ou painel): confira se ninguém trabalha nele",
	"bios.excecao.criar":          "um computador saiu do controle da BIOS",
	"admin_local.revelar":         "senha do administrador local de um computador revelada",
	"admin_local.senha_de_hoje":   "senha de hoje da conta de suporte dos Macs guardada no patchd",
	"filevault.revelar":           "chave de recuperação do FileVault de um Mac revelada: ela abre o disco dele",
	"admin_tempo.dar":             "uma pessoa ficou administradora do computador dela, por tempo limitado",
	"bios.senha.revelar":          "senha da BIOS revelada",
	"bios.senha.padrao":           "senha padrão da BIOS definida",
	"bios.copia.baixar":           "cópia de emergência das senhas baixada (cifrada)",
	"bios.auto.parar":             "o que o patchd faz sozinho na BIOS parou: alguém precisa ver o que falhou",
	"terminal.abrir":              "terminal do administrador aberto",
	"usuario.criar":               "usuário local do painel criado",
	"usuario.senha":               "senha de usuário local trocada",
	"usuario.remover":             "usuário local do painel removido",
	"token.criar":                 "token de registro de máquinas criado",
	"token.renovar":               "token de registro de máquinas renovado: ele volta a registrar computadores",
	"desaparecido.abrir":          "computador marcado como roubado, perdido ou não localizado",
	"desaparecido.encerrar":       "caso de computador desaparecido encerrado",
	"parametro.alterar":           "parâmetro alterado pela tela",
	"parametro.restaurar":         "parâmetro restaurado para o .env",
	"descoberta.credencial":       "credencial da descoberta de rede guardada",
	"visionone.token_apagado":     "token do Vision One apagado",
	"auditoria.conferir":          "a conferência da trilha de auditoria encontrou uma QUEBRA",
	"telegram.vincular":           "Telegram vinculado a uma conta do painel (robô de aprovação)",
	"telegram.autenticador":       "autenticador do Telegram cadastrado (robô de aprovação)",
	"telegram.bloqueado":          "Telegram travado por código do autenticador errado (robô de aprovação)",
	"cli.job.keygen":              "chave de jobs gerada (terminal)",
	"cli.bios.rekey":              "chave da guarda da BIOS trocada (terminal)",
	"cli.bios.keygen":             "chave da guarda da BIOS gerada (terminal)",
	"cli.user.create":             "usuário local criado (terminal)",
	"cli.user.password":           "senha de usuário local trocada (terminal)",
	"cli.user.delete":             "usuário local removido (terminal)",
	"cli.token.create":            "token de registro criado (terminal)",
	"cli.token.renew":             "token de registro renovado (terminal)",
	"cli.release.publish":         "versão do agente publicada (terminal)",
	"cli.settings.reset":          "parâmetro restaurado para o .env (terminal)",
}

// securityWindow: as ações das últimas 48 h (a primeira passada não manda o passado todo).
const securityWindow = 48 * time.Hour

// security: um e-mail com as ações sensíveis novas da auditoria.
func (w *Watcher) security(ctx context.Context, now time.Time) ([]message, error) {
	actions := make([]string, 0, len(SecurityActions))
	for a := range SecurityActions {
		actions = append(actions, a)
	}
	list, err := w.Store.AuditEvents(ctx, store.AuditFilter{Actions: actions, Since: now.Add(-securityWindow), Limit: store.MaxAuditPage})
	if err != nil {
		return nil, fmt.Errorf("auditoria: %w", err)
	}
	// A conferência da trilha só é aviso quando quebrou.
	list = slices.DeleteFunc(list, func(e store.AuditEvent) bool {
		return e.Action == "auditoria.conferir" && !strings.HasPrefix(e.Detail, "QUEBRADA")
	})
	slices.SortFunc(list, func(a, b store.AuditEvent) int { return cmp.Compare(a.ID, b.ID) })
	keys := make([]string, len(list))
	for i, e := range list {
		keys[i] = fmt.Sprintf("auditoria:%d", e.ID)
	}
	idx, err := w.fresh(ctx, keys)
	if err != nil || len(idx) == 0 {
		return nil, err
	}
	var b strings.Builder
	card := Card{
		Icon: "🔐", Title: counted(len(idx), "ação sensível na auditoria", "ações sensíveis na auditoria"),
		Hint: "Se a equipe não reconhecer a ação, encerre as sessões da conta e confira a trilha de auditoria.",
		More: max(0, len(idx)-maxListed), Path: "/painel/configuracao?aba=auditoria",
	}
	b.WriteString("Ações sensíveis registradas na auditoria do patchd:\n\n")
	for n, i := range idx {
		if n == maxListed {
			break
		}
		e := list[i]
		who := e.Username
		if e.Remote != "" {
			who += " (" + e.Remote + ")"
		}
		line := Line{Icon: "👤", Label: who, At: e.At, Detail: SecurityActions[e.Action]}
		if e.Target != "" {
			line.Text = "alvo " + e.Target
		}
		card.Lines = append(card.Lines, line)
		fmt.Fprintf(&b, "- %s · %s · %s", stamp(e.At), who, SecurityActions[e.Action])
		if e.Target != "" {
			fmt.Fprintf(&b, " · alvo: %s", e.Target)
		}
		if e.Detail != "" {
			d := []rune(e.Detail)
			if len(d) > 200 {
				d = append(d[:199], '…')
			}
			card.Lines = append(card.Lines, Line{Continuation: true, Text: string(d)})
			fmt.Fprintf(&b, "\n  %s", string(d))
		}
		b.WriteString("\n")
	}
	b.WriteString(more(len(idx)))
	b.WriteString("\n\nSe alguma não foi você nem alguém da equipe, trate como incidente: encerre as sessões do usuário e confira a trilha.")
	b.WriteString(w.link(card.Path))
	fresh := make([]string, len(idx))
	for n, i := range idx {
		fresh[n] = keys[i]
	}
	return []message{{kind: KindSecurity, card: card, subject: fmt.Sprintf("patchd: %d ação(ões) sensível(is) na auditoria", len(idx)), body: b.String(), keys: fresh}}, nil
}

// perfRecent: alerta de desempenho aberto há mais tempo que isso não é novidade (ligar o
// aviso não manda os alertas abertos há dias).
const perfRecent = 24 * time.Hour

// perf: os alertas de desempenho que abriram (os abertos, ainda não reconhecidos), um aviso por
// passada. A chave é o alerta: o mesmo alerta aberto não avisa de novo; fechou e abriu, é outro.
func (w *Watcher) perf(ctx context.Context, now time.Time) ([]message, error) {
	all, err := w.Store.PerfAlerts(ctx, store.PerfAlertFilter{OpenOnly: true, Limit: 500})
	if err != nil {
		return nil, fmt.Errorf("desempenho: %w", err)
	}
	var list []store.PerfAlert
	var keys []string
	for _, a := range all {
		if a.AckAt != nil || now.Sub(a.OpenedAt) > perfRecent {
			continue
		}
		list = append(list, a)
		keys = append(keys, fmt.Sprintf("desempenho:%d", a.ID))
	}
	idx, err := w.fresh(ctx, keys)
	if err != nil || len(idx) == 0 {
		return nil, err
	}
	names := map[string]string{}
	if ms, err := w.Store.Machines(ctx); err == nil {
		for _, m := range ms {
			names[m.ID] = m.Hostname
		}
	}
	var b strings.Builder
	card := Card{
		Icon: "📈", Title: counted(len(idx), "novo alerta de desempenho", "novos alertas de desempenho"),
		Hint: "Confira a máquina no painel. O alerta fecha automaticamente quando a medida volta ao normal.",
		More: max(0, len(idx)-maxListed), Path: "/painel/alertas",
	}
	if len(idx) != len(list) {
		card.Summary = counted(len(list), "alerta recente sem reconhecimento", "alertas recentes sem reconhecimento")
	}
	fmt.Fprintf(&b, "%d alerta(s) de desempenho novo(s) (%d aberto(s) agora):\n", len(idx), len(list))
	var mk []string
	for n, i := range idx {
		a := list[i]
		mk = append(mk, keys[i])
		if n >= maxListed {
			continue
		}
		host := names[a.MachineID]
		if host == "" {
			host = short(a.MachineID)
		}
		card.Lines = append(card.Lines, Line{Icon: "💻", Label: host,
			Text: fmt.Sprintf("%s %s (pico %s)", perfMetricLabel(a.Metric, a.Target), perfValue(a.Metric, a.Last), perfValue(a.Metric, a.Peak)), TimeLabel: "desde", At: a.OpenedAt})
		fmt.Fprintf(&b, "\n- %s · %s · %s (pico %s) · desde %s", host, perfMetricLabel(a.Metric, a.Target), perfValue(a.Metric, a.Last), perfValue(a.Metric, a.Peak), stamp(a.OpenedAt))
	}
	b.WriteString(more(len(idx)))
	b.WriteString("\n\nO alerta fecha sozinho quando a medida volta ao normal. Reconhecer, fechar e limpar temporários (disco): Alertas, no painel.")
	b.WriteString(w.link(card.Path))
	return []message{{kind: KindPerf, card: card, subject: fmt.Sprintf("%d alerta(s) de desempenho", len(idx)), body: b.String(), keys: mk}}, nil
}

// perfMetricLabel e perfValue: a medida e o valor como no painel (disco: % livre).
func perfMetricLabel(metric, target string) string {
	switch metric {
	case perfeval.MetricCPU:
		return "CPU"
	case perfeval.MetricMem:
		return "Memória"
	case perfeval.MetricDisk:
		return "Disco " + target
	}
	return metric
}

func perfValue(metric string, v float64) string {
	s := strconv.FormatFloat(v, 'f', 0, 64) + "%"
	if metric == perfeval.MetricDisk {
		s += " livre"
	}
	return s
}
