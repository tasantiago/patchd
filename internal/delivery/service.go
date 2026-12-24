package delivery

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"hash/fnv"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/tasantiago/patchd/internal/campaign"
	"github.com/tasantiago/patchd/internal/jobs"
	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/store"
	"github.com/tasantiago/patchd/internal/thirdparty"
	"github.com/tasantiago/patchd/internal/window"
)

// Store é o que a entrega usa do banco.
type Store interface {
	PatchApprovals(ctx context.Context) ([]store.PatchApproval, error)
	ThirdPartyApprovals(ctx context.Context) ([]store.ThirdPartyApproval, error)
	DeliveryJobs(ctx context.Context, machineID string, types []string, since, now time.Time) ([]store.DeliveryJob, error)
	DeliveryResults(ctx context.Context, types []string, since time.Time, limit int) ([]store.DeliveryJob, error)
	HostState(ctx context.Context, machineID string) (store.HostState, bool, error)
	Isolations(ctx context.Context, f store.IsolationFilter) ([]store.Isolation, error)
	// WithStandardizationLock: uma avaliação por computador de cada vez, também entre dois servidores no mesmo banco.
	WithStandardizationLock(ctx context.Context, machineID string, fn func(context.Context) error) (bool, error)
}

const (
	planTTL     = 30 * time.Second // as aprovações em memória; aprovar neste servidor renova na hora (Reset)
	contactGap  = 10 * time.Minute // sem aprovação nova, o computador é olhado de novo só depois disso
	resultsTTL  = time.Minute
	readyTTL    = 10 * time.Minute    // conferir um instalador é ler o arquivo inteiro
	lookback    = 60 * 24 * time.Hour // até onde se olham as tentativas de um computador
	brakePeriod = 14 * 24 * time.Hour
	maxApps     = 5 // programas por contato: os outros vão no seguinte
	maxSlots    = 4 // avaliações ao mesmo tempo: um contato não espera a fila do parque
	slotWait    = 2 * time.Second
	maxNotes    = 100_000
)

// Service decide, no contato de cada computador, o que ele recebe.
type Service struct {
	Store  Store
	Engine *campaign.Engine
	// Detail avalia um computador contra o catálogo (a avaliação do painel).
	Detail func(ctx context.Context, machineID string) (protocol.ComplianceDetail, bool, error)
	// Mode: quando entregar às estações e aos servidores; lido a cada contato.
	Mode func() (desktops, servers string)
	// Window: a janela de manutenção ativa do prédio do computador; ok falso: não há.
	Window func(ctx context.Context, machineID string) (w window.Window, ok bool, err error)
	Now    func() time.Time

	once    sync.Once
	slots   chan struct{}
	mu      sync.Mutex
	plan    *plan
	resets  int // quantas vezes uma aprovação mudou: quem estava lendo o banco nessa hora lê de novo
	loading bool
	seen    map[string]visit
	notes   map[string]Note
	ready   map[string]readiness
	results map[string]resultSet
}

type visit struct {
	sig uint64
	at  time.Time
}

type readiness struct {
	at     time.Time
	reason string
}

type resultSet struct {
	at   time.Time
	list []Result
}

// Note é a última resposta da entrega a um computador, na memória deste servidor: o painel mostra por que nada saiu.
type Note struct {
	At      time.Time
	Why     string    // vazio: saiu, ou não havia o que levar
	Next    time.Time // quando tenta de novo; zero: no próximo contato, ou nunca (Stop)
	Stop    bool
	Restart bool // já está instalado, e só vale depois de o computador reiniciar
	WithMac bool // o Mac já aceitou a encomenda, e cuida dela
	JobID   int64
}

// plan: as aprovações com entrega ligada.
type plan struct {
	at    time.Time
	sig   uint64
	patch map[string]time.Time // store.ApprovalKey → desde quando
	apps  []appPlan            // a versão mais nova de cada programa
}

type appPlan struct {
	campaign.AppVersion
	since time.Time
}

func newPlan(patches []store.PatchApproval, apps []store.ThirdPartyApproval, now time.Time) *plan {
	p := &plan{at: now, patch: map[string]time.Time{}}
	add := func(key string, t time.Time) { // a soma não depende da ordem
		h := fnv.New64a()
		_, _ = fmt.Fprintf(h, "%s\x00%d", key, t.UnixNano())
		p.sig += h.Sum64()
	}
	for _, a := range patches {
		if a.DeliverSince != nil {
			k := store.ApprovalKey(a.Item, a.FixedIn)
			p.patch[k] = *a.DeliverSince
			add(k, *a.DeliverSince)
		}
	}
	for _, a := range apps {
		if a.DeliverSince == nil {
			continue
		}
		add(store.TPApprovalKey(a.AppID, a.Version), *a.DeliverSince)
		x := appPlan{campaign.AppVersion{App: a.AppID, Version: a.Version}, *a.DeliverSince}
		if i := slices.IndexFunc(p.apps, func(y appPlan) bool { return y.App == a.AppID }); i < 0 {
			p.apps = append(p.apps, x)
		} else if thirdparty.CompareVersions(a.Version, p.apps[i].Version) > 0 {
			p.apps[i] = x
		}
	}
	slices.SortFunc(p.apps, func(a, b appPlan) int { return cmp.Compare(a.App, b.App) })
	return p
}

func (p *plan) empty() bool { return len(p.patch) == 0 && len(p.apps) == 0 }

// items: as pendências do computador com entrega ligada, as exploradas primeiro, e a aprovação mais nova delas.
func (p *plan) items(pending []protocol.PendingItem) (out []protocol.PendingItem, since time.Time) {
	for _, it := range pending {
		if t, ok := p.patch[store.ApprovalKey(it.ID, it.FixedIn)]; ok && it.FixedIn != "" {
			out = append(out, it)
			if t.After(since) {
				since = t
			}
		}
	}
	slices.SortStableFunc(out, func(a, b protocol.PendingItem) int {
		if a.Exploited == b.Exploited {
			return 0
		} else if a.Exploited {
			return -1
		}
		return 1
	})
	return out, since
}

// outdated: os programas do computador numa versão menor que a aprovada com entrega. A aprovação só dos Macs ("google-chrome/macos") vale
// quando não há a do programa.
func (p *plan) outdated(d protocol.ComplianceDetail) (out []appPlan) {
	mac := strings.HasPrefix(d.OS, "macOS")
	for _, a := range p.apps {
		app, onlyMac := strings.CutSuffix(a.App, "/macos")
		if onlyMac && (!mac || slices.ContainsFunc(out, func(x appPlan) bool { return x.App == app })) {
			continue
		}
		if slices.ContainsFunc(d.ThirdParty, func(it protocol.ThirdPartyItem) bool {
			return it.AppID == app && thirdparty.CompareVersions(it.Installed, a.Version) < 0
		}) {
			out = append(out, a)
		}
	}
	return out
}

func (s *Service) init() {
	s.once.Do(func() {
		s.slots = make(chan struct{}, maxSlots)
		s.seen, s.notes = map[string]visit{}, map[string]Note{}
		s.ready, s.results = map[string]readiness{}, map[string]resultSet{}
	})
}

// Reset: uma aprovação mudou; o próximo contato lê de novo.
func (s *Service) Reset() {
	if s == nil {
		return
	}
	s.init()
	s.mu.Lock()
	defer s.mu.Unlock()
	s.resets++
	if s.plan != nil {
		old := *s.plan
		old.at = time.Time{}
		s.plan = &old
	}
	clear(s.results)
}

// current devolve as aprovações com entrega. Enquanto alguém as lê do banco, os outros contatos usam as anteriores.
func (s *Service) current(ctx context.Context) (*plan, error) {
	s.mu.Lock()
	now := s.Now()
	if p := s.plan; p != nil && (s.loading || now.Sub(p.at) < planTTL && !now.Before(p.at)) {
		s.mu.Unlock()
		return p, nil
	}
	s.loading = true
	resets := s.resets
	s.mu.Unlock()
	patches, err := s.Store.PatchApprovals(ctx)
	var apps []store.ThirdPartyApproval
	if err == nil {
		apps, err = s.Store.ThirdPartyApprovals(ctx)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.loading = false
	if err != nil {
		return nil, err
	}
	s.plan = newPlan(patches, apps, now)
	if s.resets != resets {
		s.plan.at = time.Time{} // aprovaram no meio da leitura
	}
	return s.plan, nil
}

// due: o computador ainda não foi olhado com estas aprovações, ou faz tempo. again: algo que o segurava acabou (o programa fechou).
func (s *Service) due(id string, sig uint64, again bool) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.Now()
	if v, ok := s.seen[id]; ok && !again && v.sig == sig && now.Sub(v.at) < contactGap && !now.Before(v.at) {
		return false
	}
	if len(s.seen) > maxNotes {
		clear(s.seen)
	}
	s.seen[id] = visit{sig, now}
	return true
}

func (s *Service) forget(id string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.seen, id)
}

// Created recebe cada job que a entrega cria, e o que ele leva.
type Created func(rec jobs.Record, what string)

// Contact é chamado no contato do computador, antes de os jobs dele saírem: o que for criado aqui vai na mesma resposta. again: o agente
// avisou que o que adiou um job acabou.
func (s *Service) Contact(ctx context.Context, id string, again bool, created Created) error {
	if s == nil {
		return nil
	}
	s.init()
	if desktops, servers := s.Mode(); desktops == ModeManual && servers == ModeManual {
		return nil
	}
	p, err := s.current(ctx)
	if err != nil || p.empty() || !s.due(id, p.sig, again) {
		return err
	}
	t := time.NewTimer(slotWait)
	defer t.Stop()
	select {
	case s.slots <- struct{}{}:
		defer func() { <-s.slots }()
	case <-t.C:
		s.forget(id) // muitos contatos juntos: fica para o próximo dele
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
	locked, err := s.Store.WithStandardizationLock(ctx, id, func(ctx context.Context) error { return s.deliver(ctx, id, p, created) })
	if err != nil || !locked {
		s.forget(id)
	}
	return err
}

// SystemScope é o assunto das atualizações do sistema em Status; o dos programas é o nome deles.
const SystemScope = ""

func (s *Service) note(id, scope string, n Note) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.notes) > maxNotes {
		clear(s.notes)
	}
	n.At = s.Now()
	s.notes[id+"\x00"+scope] = n
}

// Status: a última resposta da entrega ao computador sobre o sistema (SystemScope) ou um programa.
func (s *Service) Status(id, scope string) (Note, bool) {
	if s == nil {
		return Note{}, false
	}
	s.init()
	s.mu.Lock()
	defer s.mu.Unlock()
	n, ok := s.notes[id+"\x00"+scope]
	return n, ok
}

func (s *Service) deliver(ctx context.Context, id string, p *plan, created Created) error {
	d, found, err := s.Detail(ctx, id)
	if err != nil || !found {
		return err
	}
	items, since := p.items(d.Items)
	apps := p.outdated(d)
	if len(items) == 0 {
		s.note(id, SystemScope, Note{})
	}
	if len(items) == 0 && len(apps) == 0 {
		return nil
	}
	stay := func(why string) {
		if len(items) > 0 {
			s.note(id, SystemScope, Note{Why: why})
		}
		for _, a := range apps {
			s.note(id, a.App, Note{Why: why})
		}
	}
	host, found, err := s.Store.HostState(ctx, id)
	if err != nil {
		return err
	}
	isolated, err := s.Store.Isolations(ctx, store.IsolationFilter{MachineID: id, Open: true, Limit: 1})
	if err != nil {
		return err
	}
	if len(isolated) > 0 {
		stay("o computador está isolado da rede")
		return nil
	}
	win, why, err := s.when(ctx, id, d, host, found)
	if err != nil {
		return err
	}
	if why != "" {
		stay(why)
		return nil
	}
	if len(items) > 0 {
		var held *Note
		if found && host.State != nil {
			held = busy(host.State, items)
		}
		if held != nil {
			s.note(id, SystemScope, *held)
		} else if err := s.system(ctx, id, items, since, win, created); err != nil {
			return err
		}
	}
	return s.programs(ctx, id, apps, win, created)
}

// busy: o próprio computador diz que agora não. O gerenciador de pacotes do Linux está quebrado; ou o Mac já tem a encomenda e cuida dela:
// outra recomeçaria o prazo e os lembretes de quem o usa.
func busy(st *protocol.MachineState, items []protocol.PendingItem) *Note {
	if st.Linux != nil && st.Linux.Packages != nil {
		return &Note{Why: "o instalador de programas deste computador precisa de conserto (Reparar o gerenciador de pacotes)"}
	}
	if st.Mac == nil || st.Mac.Update == nil {
		return nil
	}
	u := st.Mac.Update
	newer := slices.ContainsFunc(items, func(it protocol.PendingItem) bool { return thirdparty.CompareVersions(it.FixedIn, u.Version) > 0 })
	switch {
	case newer, u.Phase == protocol.MacInstalled, u.Phase == protocol.MacFailed:
		return nil
	case u.Phase == protocol.MacPerson:
		return &Note{Why: "o Mac já tem a atualização, e é a vez de quem o usa escolher a hora", WithMac: true}
	}
	return &Note{Why: "o Mac já está cuidando da atualização", WithMac: true}
}

// Server: num servidor, uma atualização reinicia serviços no meio do expediente; o parâmetro dele é à parte. Linux sem área de trabalho, ou
// cujo agente ainda não diz, conta como servidor.
func Server(d protocol.ComplianceDetail, h store.HostState, known bool) bool {
	switch {
	case strings.HasPrefix(d.OS, "macOS"):
		return false
	case strings.HasPrefix(d.OS, "Windows"), strings.HasPrefix(d.OS, "Microsoft Windows"):
		return strings.Contains(d.OS, "Server")
	}
	return !known || h.State == nil || h.State.Linux == nil || h.State.Linux.Desktop == ""
}

// when: a janela do job (nil: já), ou por que nada vai a este computador.
func (s *Service) when(ctx context.Context, id string, d protocol.ComplianceDetail, h store.HostState, known bool) (*window.Window, string, error) {
	mode, servers := s.Mode()
	server := Server(d, h, known)
	if server {
		mode = servers
	}
	unsure := server && !strings.Contains(d.OS, "Windows") && (!known || h.State == nil || h.State.Linux == nil)
	switch mode {
	case ModeContact:
		return nil, "", nil
	case ModeWindow:
		w, ok, err := s.Window(ctx, id)
		switch {
		case err != nil:
			return nil, "", err
		case !ok && unsure:
			return nil, "o agente dele ainda não diz se é estação ou servidor: atualize o agente, ou defina a janela de manutenção do prédio", nil
		case !ok && server:
			return nil, "é um servidor, e o prédio dele não tem janela de manutenção ativa: peça a atualização na página dele, ou defina a janela", nil
		case !ok:
			return nil, "o prédio dele não tem janela de manutenção ativa", nil
		}
		return &w, "", nil
	}
	if server {
		return nil, "é um servidor: a entrega automática está desligada para eles", nil
	}
	return nil, "a entrega automática está desligada para as estações", nil
}

func (s *Service) system(ctx context.Context, id string, items []protocol.PendingItem, since time.Time, win *window.Window, created Created) error {
	now := s.Now()
	past, err := s.Store.DeliveryJobs(ctx, id, SystemTypes, now.Add(-lookback), now)
	if err != nil {
		return err
	}
	if TypeOf(items[0].ID, items[0].FixedIn) == jobs.TypeWinUpdate && s.Engine.Scan != nil {
		rep, ok, err := s.Engine.Scan(ctx, id)
		if err != nil {
			return err
		}
		if kbs := awaitingRestart(rep, past); ok && len(kbs) > 0 {
			items = slices.DeleteFunc(items, func(it protocol.PendingItem) bool { return Covers(it.ID, it.FixedIn, kbs) })
		}
		if len(items) == 0 {
			s.note(id, SystemScope, Note{Why: "já está instalada, e falta o computador reiniciar", Restart: true})
			return nil
		}
	}
	return s.send(ctx, id, SystemScope, past, since, win, created, func(o campaign.Order) (*jobs.Record, string, error) {
		return s.Engine.OrderSystem(ctx, o, items, now)
	})
}

// awaitingRestart: os KBs que este Windows instalou desde que ligou e que só valem depois de reiniciar. Até lá a avaliação os mostra
// pendentes, e pedir de novo só gastaria tentativas. Conta o que a entrega instalou e o que o histórico do Windows diz, de quem for o pedido.
func awaitingRestart(rep protocol.PatchScanReport, past []store.DeliveryJob) (kbs []string) {
	if rep.Reboot == nil || rep.Reboot.Pending == nil || !*rep.Reboot.Pending {
		return nil
	}
	var boot time.Time
	if rep.Reboot.LastBoot != nil {
		boot = *rep.Reboot.LastBoot
	}
	for _, j := range past {
		if j.Type == jobs.TypeWinUpdate && j.State == jobs.StateDone && j.FinishedAt != nil && j.FinishedAt.After(boot) {
			kbs = append(kbs, KeysOf(&j)...)
		}
	}
	for _, h := range rep.History {
		if h.Operation == "install" && h.Date.After(boot) && (strings.HasPrefix(h.Result, "succeeded") || strings.EqualFold(h.HResult, restartNeeded)) {
			for _, kb := range h.KBs {
				kbs = append(kbs, "KB"+kb)
			}
		}
	}
	return kbs
}

const restartNeeded = "0x00240005" // WU_S_REBOOT_REQUIRED

func (s *Service) programs(ctx context.Context, id string, apps []appPlan, win *window.Window, created Created) error {
	if len(apps) == 0 {
		return nil
	}
	now := s.Now()
	all, err := s.Store.DeliveryJobs(ctx, id, AppTypes, now.Add(-lookback), now)
	if err != nil {
		return err
	}
	sent := 0
	for _, a := range apps {
		if sent == maxApps {
			s.note(id, a.App, Note{Why: "espera a vez: vão até " + fmt.Sprint(maxApps) + " programas por contato"})
			continue
		}
		reason, err := s.readyApp(ctx, a.AppVersion)
		if err != nil {
			return err
		}
		if reason != "" {
			s.note(id, a.App, Note{Why: reason})
			continue
		}
		app, _ := strings.CutSuffix(a.App, "/macos")
		past := slices.DeleteFunc(slices.Clone(all), func(j store.DeliveryJob) bool {
			return !slices.ContainsFunc(KeysOf(&j), func(k string) bool { return strings.HasPrefix(k, app+" ") })
		})
		if err := s.send(ctx, id, a.App, past, a.since, win, created, func(o campaign.Order) (*jobs.Record, string, error) {
			rec, skip, err := s.Engine.OrderApp(ctx, o, a.AppVersion, now)
			if rec != nil {
				sent++
			}
			return rec, skip, err
		}); err != nil {
			return err
		}
	}
	return nil
}

// send pede ao motor das campanhas o job, com a decisão no meio: só com ele montado se sabe o que iria.
func (s *Service) send(ctx context.Context, id, scope string, past []store.DeliveryJob, since time.Time, win *window.Window, created Created,
	order func(campaign.Order) (*jobs.Record, string, error)) error {
	now := s.Now()
	if d := Decide(past, nil, since, now); d.Why != "" && (d.Stop || len(past) > 0 && !jobs.Final(past[0].State)) {
		s.note(id, scope, Note{Why: d.Why, Next: d.At, Stop: d.Stop}) // nem precisa montar
		return nil
	}
	var postponed []string
	for _, j := range past {
		if j.State == jobs.StatePostponed && tried(j, since) {
			postponed = append(postponed, j.Detail)
		}
	}
	var n Note
	var failed error
	rec, skip, err := order(campaign.Order{MachineID: id, By: store.DeliveryAuthor, TTL: TTL, Window: win, QuietSpent: campaign.QuietSpent(postponed),
		Allow: func(typ string, params json.RawMessage) string {
			wants := Keys(typ, params)
			if d := Decide(past, wants, since, now); d.Why != "" {
				n = Note{Next: d.At, Stop: d.Stop}
				return d.Why
			}
			b, err := s.brake(ctx, typ, wants, since)
			if err != nil {
				failed = err
				return "falha ao ler os resultados"
			}
			if b.Held {
				n = Note{Stop: true}
				return b.Text()
			}
			return ""
		}})
	if err = cmp.Or(err, failed); err != nil {
		return err
	}
	if rec == nil {
		n.Why = skip
		s.note(id, scope, n)
		return nil
	}
	s.note(id, scope, Note{JobID: rec.ID})
	if created != nil {
		created(*rec, strings.Join(KeysOf(&store.DeliveryJob{JobRow: store.JobRow{Type: rec.Type, Payload: rec.Signed.Payload}}), ", "))
	}
	return nil
}

// brake: a mesma correção está falhando no parque?
func (s *Service) brake(ctx context.Context, typ string, wants []string, since time.Time) (Brake, error) {
	s.mu.Lock()
	r, ok := s.results[typ]
	s.mu.Unlock()
	now := s.Now()
	if !ok || now.Sub(r.at) >= resultsTTL {
		l, err := s.Store.DeliveryResults(ctx, []string{typ}, now.Add(-brakePeriod), 500)
		if err != nil {
			return Brake{}, err
		}
		r = resultSet{now, Results(l)}
		s.mu.Lock()
		s.results[typ] = r
		s.mu.Unlock()
	}
	return Check(r.list, func(keys []string) bool {
		return slices.ContainsFunc(keys, func(k string) bool { return slices.Contains(wants, k) })
	}, since), nil
}

func (s *Service) readyApp(ctx context.Context, a campaign.AppVersion) (string, error) {
	k := store.TPApprovalKey(a.App, a.Version)
	s.mu.Lock()
	r, ok := s.ready[k]
	s.mu.Unlock()
	if ok && s.Now().Sub(r.at) < readyTTL {
		return r.reason, nil
	}
	if s.Engine.ThirdParty == nil {
		return "servidor sem as regras de terceiros", nil
	}
	reason, err := s.Engine.ThirdParty.Ready(ctx, a.App, a.Version)
	if err != nil {
		return "", err
	}
	s.mu.Lock()
	s.ready[k] = readiness{s.Now(), reason}
	s.mu.Unlock()
	return reason, nil
}
