package api

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"html/template"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/tasantiago/patchd/internal/alerts"
	"github.com/tasantiago/patchd/internal/panel"
	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/safego"
	"github.com/tasantiago/patchd/internal/store"
	"github.com/tasantiago/patchd/internal/telegram"
	"github.com/tasantiago/patchd/internal/texto"
	"github.com/tasantiago/patchd/internal/uptime"
)

// Os sistemas estão no ar? (docs/sistemas.md). Quando um sistema cai, a mesma ligação chega cinquenta
// vezes. O servidor confere o que a TI cadastrou, a Central conta a quem usa que a TI já sabe, e quem
// atende vê a faixa em qualquer página.

const (
	systemsURL     = "/painel/sistemas"
	systemsTick    = uptime.Recheck   // de quanto em quanto a lista é olhada; cada sistema, no ritmo dele
	systemsLease   = 10 * time.Minute // quanto um servidor confere antes de oferecer a vez a outro
	systemsAtOnce  = 12               // conferências ao mesmo tempo
	systemsHistory = 30 * 24 * time.Hour
	systemsListed  = 40 // quedas na página
	// systemNoticeFor: até quando o aviso de uma queda vale na Central se ninguém o renovar.
	systemNoticeFor = 30 * time.Minute
	// systemsTogether: a partir de quantos fora do ar a Central mostra um aviso só.
	systemsTogether = 3
	// A manutenção programada: com quanto tempo de antecedência a Central a mostra na lista, e quando vira aviso.
	maintShown  = 14 * 24 * time.Hour
	maintNotice = 24 * time.Hour
	maintAhead  = 180 * 24 * time.Hour // até quando dá para marcar
	maintLimit  = 14 * 24 * time.Hour  // e por quanto tempo
	certSoon    = 30 * 24 * time.Hour
	certUrgent  = 7 * 24 * time.Hour
)

// systemsWatch: o que só quem confere sabe (as contagens de cada sistema entre uma passada e outra).
type systemsWatch struct {
	mu     sync.Mutex // preso durante a conferência inteira: até 10 segundos por um sistema mudo
	states map[int64]systemSeen
	check  func(ctx context.Context, a uptime.Address) uptime.Result
	blind  atomic.Pointer[time.Time] // desde quando nenhum responde a este servidor; a página lê sem esperar
}

type systemSeen struct {
	address string
	state   uptime.State
}

// systemsLoop confere enquanto este servidor tiver a vez: com vários no mesmo banco, um só.
func (a *api) systemsLoop(ctx context.Context) {
	watch := func(ctx context.Context) error {
		w := &a.systems
		w.mu.Lock()
		w.states = nil // outro servidor pode ter conferido nesse meio-tempo: vale o banco
		w.mu.Unlock()
		end := time.Now().Add(systemsLease)
		for ctx.Err() == nil && time.Now().Before(end) {
			if err := a.systemsPass(ctx); err != nil && ctx.Err() == nil {
				a.logger.Warn("sistemas: a conferência falhou; tento de novo na próxima", "error", err)
			}
			pause(ctx, systemsTick)
		}
		return nil
	}
	locker, shared := a.store.(interface {
		WithAdvisoryLock(ctx context.Context, key int64, fn func(context.Context) error) (bool, error)
	})
	for ctx.Err() == nil {
		if !shared {
			_ = watch(ctx)
			continue
		}
		if mine, err := locker.WithAdvisoryLock(ctx, store.LockSystems, watch); err != nil && ctx.Err() == nil {
			a.logger.Warn("sistemas: sem o banco para conferir; tento de novo", "error", err)
			pause(ctx, uptime.Every)
		} else if !mine {
			pause(ctx, uptime.Every)
		}
	}
}

func pause(ctx context.Context, d time.Duration) {
	select {
	case <-ctx.Done():
	case <-time.After(d):
	}
}

// systemsPass confere todos de uma vez, quando algum está na hora: comparados juntos, dá para separar um
// sistema que caiu deste servidor sem rede.
func (a *api) systemsPass(ctx context.Context) error {
	list, err := a.store.Systems(ctx)
	if err != nil || len(list) == 0 {
		return err
	}
	w := &a.systems
	w.mu.Lock()
	defer w.mu.Unlock()
	now, due := a.now(), false
	states := make([]uptime.State, len(list))
	for i, s := range list {
		states[i] = s.State
		if seen, ok := w.states[s.ID]; ok && seen.address == s.Address {
			states[i] = seen.state
		}
		every := uptime.Every
		if states[i].Pending() || states[i].Status == "" {
			every = uptime.Recheck
		}
		due = due || now.Sub(states[i].CheckedAt) >= every-time.Second || now.Before(states[i].CheckedAt)
	}
	if !due {
		return nil
	}
	if w.check == nil {
		w.check = uptime.NewChecker(a.agentCA).Check
	}
	results := make([]uptime.Result, len(list))
	slots, wg := make(chan struct{}, systemsAtOnce), sync.WaitGroup{}
	for i, s := range list {
		results[i].Reason = "a conferência não terminou"
		addr, err := uptime.Parse(s.Address)
		if err != nil { // só um endereço gravado por fora do painel
			results[i].Reason = err.Error()
			continue
		}
		wg.Add(1)
		slots <- struct{}{}
		safego.Go(a.logger, "conferência de um sistema", func() {
			defer func() { <-slots; wg.Done() }()
			results[i] = w.check(ctx, addr)
		})
	}
	wg.Wait()
	if ctx.Err() != nil {
		return nil // encerrando: um pedido cancelado não é um sistema fora do ar
	}
	if now = a.now(); uptime.Blind(states, results, now) {
		if w.blind.CompareAndSwap(nil, &now) {
			a.logger.Warn("sistemas: nenhum respondeu; parece a rede deste servidor, e nada foi dado como fora do ar", "sistemas", len(list), "motivo", results[0].Reason)
		}
		return nil
	}
	w.blind.Store(nil)
	checks, changed := make([]store.SystemCheck, len(list)), false
	for i, s := range list {
		st, change := states[i].Next(results[i], now)
		checks[i] = store.SystemCheck{ID: s.ID, Address: s.Address, State: st, Change: change}
		switch changed = changed || change != uptime.None; change {
		case uptime.Fell:
			a.logger.Warn("sistema fora do ar", "sistema", s.Name, "motivo", st.Reason, "desde", st.Since)
		case uptime.Back:
			a.logger.Info("sistema de volta", "sistema", s.Name, "desde", st.Since)
		}
	}
	if err := a.store.SaveSystemChecks(ctx, checks); err != nil {
		return err // nada muda na memória: a próxima passada confere de novo e refaz a conta
	}
	w.states = make(map[int64]systemSeen, len(list))
	for _, c := range checks {
		w.states[c.ID] = systemSeen{c.Address, c.State}
	}
	if changed {
		a.chromeStale()
		a.tgKickResults()
	}
	return nil
}

// systemDown é um sistema fora do ar agora, para as faixas do painel. Until: está em manutenção programada até então.
type systemDown struct {
	Name, Since, For, Reason, Until string
}

// systemsOut: os de surpresa na frente dos que estão em manutenção.
type systemsOut []systemDown

// Surprise: quantos caíram sem ninguém ter marcado.
func (l systemsOut) Surprise() (n int) {
	for _, d := range l {
		if d.Until == "" {
			n++
		}
	}
	return n
}

func (a *api) clock(t time.Time) string {
	if t, now := t.In(a.tgLocation()), a.now().In(a.tgLocation()); t.YearDay() != now.YearDay() || t.Year() != now.Year() {
		return t.Format("02/01 15:04")
	}
	return t.In(a.tgLocation()).Format("15:04")
}

// systemsDown: os que estão fora do ar agora. Uma conferência velha não diz nada de agora.
func (a *api) systemsDown(ctx context.Context) (systemsOut, error) {
	list, err := a.store.Systems(ctx)
	if err != nil {
		return nil, err
	}
	var out systemsOut
	for _, s := range list {
		if s.State.Status == uptime.Down && s.State.Fresh(a.now()) {
			d := systemDown{Name: s.Name, Since: a.clock(s.State.Since), For: span(a.now().Sub(s.State.Since)), Reason: s.State.Reason}
			switch {
			case s.Maintaining(a.now()):
				d.Until = a.clock(s.Maint.Until)
			case s.Overran(a.now()):
				d.Reason += " (a manutenção ia até " + a.clock(s.Maint.Until) + ")"
			}
			out = append(out, d)
		}
	}
	slices.SortStableFunc(out, func(x, y systemDown) int { return cmp.Compare(min(len(x.Until), 1), min(len(y.Until), 1)) })
	return out, nil
}

// maintSpan: "hoje, das 20:00 às 22:00"; "24/12, das 20:00 às 22:00"; "de 24/12 20:00 a 25/12 06:00".
func (a *api) maintSpan(m store.Maintenance) string {
	loc, now := a.tgLocation(), a.now()
	from, until := m.From.In(loc), m.Until.In(loc)
	const day = "02/01/2006"
	if from.Format(day) != until.Format(day) {
		return "de " + from.Format("02/01 15:04") + " a " + until.Format("02/01 15:04")
	}
	when := from.Format("02/01")
	switch from.Format(day) {
	case now.In(loc).Format(day):
		when = "hoje"
	case now.In(loc).AddDate(0, 0, 1).Format(day):
		when = "amanhã"
	}
	return when + ", das " + from.Format("15:04") + " às " + until.Format("15:04")
}

func systemNames(l systemsOut) string {
	names := make([]string, len(l))
	for i, s := range l {
		if names[i] = s.Name + " (desde " + s.Since + ")"; s.Until != "" {
			names[i] = s.Name + " (em manutenção até " + s.Until + ")"
		}
	}
	return strings.Join(names, ", ")
}

// centralSystems: o que a Central mostra, os fora do ar na frente.
func (a *api) centralSystems(ctx context.Context) ([]protocol.SelfServiceSystem, error) {
	list, err := a.store.Systems(ctx)
	if err != nil {
		return nil, err
	}
	rank := map[string]int{protocol.SystemDown: 0, protocol.SystemSlow: 1, protocol.SystemUp: 2, protocol.SystemUnknown: 3}
	var out []protocol.SelfServiceSystem
	for _, s := range list {
		if !s.Shown || s.State.Status == "" { // o que nunca respondeu é um endereço a conferir, e não uma queda
			continue
		}
		v := protocol.SelfServiceSystem{Name: s.Name, State: protocol.SystemUp, Site: systemSite(s.Address)}
		switch {
		case !s.State.Fresh(a.now()):
			v.State = protocol.SystemUnknown
		case s.State.Status == uptime.Down:
			since := s.State.Since
			v.State, v.Since, v.Hint = protocol.SystemDown, &since, s.Hint
			switch {
			case s.Maintaining(a.now()):
				v.Hint = "Em manutenção programada até " + a.clock(s.Maint.Until) + ". " + cmp.Or(s.Maint.Note, s.Hint)
			case s.Overran(a.now()):
				v.Hint = "A manutenção passou da hora prevista (" + a.clock(s.Maint.Until) + "). " + s.Hint
			}
			v.Hint = texto.Clip(strings.TrimSpace(v.Hint), protocol.MaxSystemHint)
		case s.State.Slow:
			v.State = protocol.SystemSlow
		}
		if m, on := s.Maint, s.Maintaining(a.now()); on || m.Ahead(a.now()) && m.From.Sub(a.now()) < maintShown {
			v.Maint = &protocol.SystemMaintenance{From: m.From, Until: m.Until, Note: m.Note, Now: on}
			if on && v.State == protocol.SystemDown {
				v.Maint.Note = cmp.Or(m.Note, s.Hint)
			}
		}
		out = append(out, v)
	}
	slices.SortStableFunc(out, func(x, y protocol.SelfServiceSystem) int { return cmp.Compare(rank[x.State], rank[y.State]) })
	return out, nil
}

// systemSite: só o servidor do endereço (https://servidor:porta/), para a Central conferir do computador da
// pessoa. O caminho fica aqui; e uma porta só (um banco) não é coisa que alguém abra.
func systemSite(address string) string {
	at, err := uptime.Parse(address)
	if err != nil || at.URL == nil {
		return ""
	}
	return at.URL.Scheme + "://" + at.URL.Host + "/"
}

// systemNotices: cada queda como um aviso da TI. Assim vale também para a Central das versões anteriores,
// que já mostra os avisos. balloon: só as que saem no balão perto do relógio.
func (a *api) systemNotices(ctx context.Context, balloon bool) ([]protocol.SelfServiceNotice, error) {
	now := a.now()
	list, err := a.store.Systems(ctx)
	if err != nil {
		return nil, err
	}
	maint := a.maintNotices(list, balloon)
	fell := func(s store.System) bool {
		return s.Shown && (s.Balloon || !balloon) && s.State.Status == uptime.Down && s.State.Fresh(now) && !s.Maintaining(now)
	}
	if !slices.ContainsFunc(list, fell) {
		return maint, nil
	}
	open, err := a.store.SystemOutages(ctx, now, store.MaxSystems)
	if err != nil {
		return nil, err
	}
	type down struct {
		store.SystemOutage
		sys store.System
	}
	var out []protocol.SelfServiceNotice
	var all []down
	for _, o := range open {
		if i := slices.IndexFunc(list, func(s store.System) bool { return s.ID == o.SystemID && fell(s) }); i >= 0 && o.End == nil && !o.Planned {
			all = append(all, down{o, list[i]})
		}
	}
	add := func(id int64, at time.Time, text string) {
		out = append(out, protocol.SelfServiceNotice{ID: protocol.SystemNoticeBase + id, Text: texto.Clip(strings.TrimSpace(text), protocol.MaxNoticeText), Level: protocol.NoticeWarn, At: at, Until: now.Add(systemNoticeFor)})
	}
	if len(all) >= systemsTogether { // a mais nova dá o número: caindo mais um, o balão sai de novo
		names := make([]string, len(all))
		for i, d := range all {
			names[i] = d.Name
		}
		add(all[0].ID, all[len(all)-1].Start, fmt.Sprintf("%d sistemas estão fora do ar: %s. A equipe de TI já sabe.", len(all), strings.Join(names, ", ")))
		return append(out, maint...), nil
	}
	for _, d := range all {
		what := "está fora do ar desde " + a.clock(d.Start)
		if d.sys.Overran(now) {
			what = "ainda não voltou: a manutenção passou da hora prevista (" + a.clock(d.sys.Maint.Until) + ")"
		}
		add(d.ID, d.Start, d.Name+" "+what+". A equipe de TI já sabe. "+d.sys.Hint)
	}
	return append(out, maint...), nil
}

// maintNotices: a manutenção de hoje ou de amanhã, antes e durante. Remarcada para outra hora, é outro aviso.
func (a *api) maintNotices(list []store.System, balloon bool) (out []protocol.SelfServiceNotice) {
	now := a.now()
	for _, s := range list {
		m, on := s.Maint, s.Maintaining(now)
		if !s.Shown || balloon && !s.Balloon || !on && !(m.Ahead(now) && m.From.Sub(now) < maintNotice) {
			continue
		}
		text := s.Name + ": manutenção programada " + a.maintSpan(*m) + ". Salve o que estiver fazendo nele antes disso. " + m.Note
		if on {
			text = s.Name + " está em manutenção programada até " + a.clock(m.Until) + ". " + m.Note
		}
		at := m.From.Add(-maintNotice)
		if s.UpdatedAt.After(at) { // marcada em cima da hora
			at = s.UpdatedAt
		}
		out = append(out, protocol.SelfServiceNotice{ID: protocol.MaintNoticeBase + m.From.Unix()/60*1024 + s.ID%1024, Text: texto.Clip(strings.TrimSpace(text), protocol.MaxNoticeText),
			Level: protocol.NoticeInfo, At: at, Until: m.Until})
	}
	return out
}

// --- No painel ------------------------------------------------------------------------------

type systemRow struct {
	ID                                       int64
	Name, Address, Hint                      string
	Shown, Balloon                           bool
	State, Class, Detail, Note, Took         string
	Cert, CertClass, Uptime, UptimeNote, Who string
	Maint                                    string // a manutenção que vem, ou a de agora
}

type systemOutageRow struct {
	Name, Start, For, Reason string
	Open, Planned            bool
}

// maintForm é a manutenção no formulário.
type maintForm struct {
	From, Until, Note, Zone string
	Set                     bool // há uma marcada, que ainda não acabou
}

type systemsView struct {
	pageBase
	Rows    []systemRow
	Outages []systemOutageRow
	Form    store.System
	Editing bool
	Problem string
	Maint   maintForm
	Blind   string // desde quando nenhum responde a este servidor
	MaxHint int
}

func (a *api) systemRowOf(s store.System, outages []store.SystemOutage) systemRow {
	now, st := a.now(), s.State
	v := systemRow{ID: s.ID, Name: s.Name, Address: s.Address, Hint: s.Hint, Shown: s.Shown, Balloon: s.Balloon, Note: st.Note, Who: s.UpdatedBy}
	if !st.CheckedAt.IsZero() && st.Reason == "" {
		if v.Took = fmt.Sprintf("%d ms", st.Took.Milliseconds()); st.Took >= time.Second {
			v.Took = strings.Replace(fmt.Sprintf("%.1f s", st.Took.Seconds()), ".", ",", 1)
		}
	}
	switch {
	case st.CheckedAt.IsZero():
		v.State, v.Class = "conferindo", "entregue"
	case !st.Fresh(now):
		v.State, v.Class, v.Detail, v.Took = "sem conferência", "expirado", "a última foi em "+a.stamp(st.CheckedAt), ""
	case st.Status == "":
		v.State, v.Class, v.Detail = "nunca respondeu", "adiado", st.Reason
	case st.Status == uptime.Down && s.Maintaining(now):
		v.State, v.Class, v.Detail = "em manutenção", "adiado", "fora do ar desde "+a.clock(st.Since)
	case st.Status == uptime.Down:
		v.State, v.Class, v.Detail = "fora do ar", "falhou", "desde "+a.clock(st.Since)+" (há "+span(now.Sub(st.Since))+"): "+st.Reason
		if s.Overran(now) {
			v.Detail += ". A manutenção ia até " + a.clock(s.Maint.Until)
		}
	case st.Pending():
		v.State, v.Class, v.Detail = "conferindo de novo", "adiado", st.Reason
	case st.Slow:
		v.State, v.Class, v.Detail = "lento", "adiado", "respondendo devagar"
	default:
		v.State, v.Class = "no ar", "concluido"
	}
	if m := s.Maint; m.During(now) || m.Ahead(now) {
		v.Maint = strings.TrimSpace("Manutenção " + a.maintSpan(*m) + ". " + m.Note)
	}
	if c := st.CertUntil; !c.IsZero() {
		left := c.Sub(now)
		v.Cert = "vence em " + c.In(a.tgLocation()).Format("02/01/2006")
		switch {
		case left <= 0:
			v.Cert, v.CertClass = "venceu em "+c.In(a.tgLocation()).Format("02/01/2006"), "falhou"
		case left <= certUrgent:
			v.CertClass = "falhou"
		case left <= certSoon:
			v.CertClass = "adiado"
		}
	}
	from := now.Add(-systemsHistory)
	if s.CreatedAt.After(from) {
		from = s.CreatedAt
	}
	var out time.Duration
	n := 0
	for _, o := range outages {
		if o.SystemID != s.ID || o.Planned {
			continue
		}
		start, end := o.Start, now
		if o.End != nil {
			end = *o.End
		}
		if start.Before(from) {
			start = from
		}
		if end.After(start) {
			n, out = n+1, out+end.Sub(start)
		}
	}
	if period := now.Sub(from); st.Status != "" && period > time.Hour {
		v.Uptime = strings.Replace(strconv.FormatFloat(100-100*out.Seconds()/period.Seconds(), 'f', 2, 64), ".", ",", 1) + "%"
		if n > 0 {
			v.UptimeNote = fmt.Sprintf("%d %s, %s fora", n, plural(n, "queda", "quedas"), span(out))
		}
	}
	return v
}

// sortSystems: o que pede atenção na frente; no mais, a ordem do nome.
func sortSystems(rows []systemRow) {
	rank := map[string]int{"falhou": 0, "adiado": 1, "expirado": 2, "entregue": 2, "concluido": 3}
	slices.SortStableFunc(rows, func(x, y systemRow) int { return cmp.Compare(rank[x.Class], rank[y.Class]) })
}

func (a *api) systemsData(ctx context.Context, b pageBase, edit int64) (systemsView, error) {
	v := systemsView{pageBase: b, Form: store.System{Shown: true}, MaxHint: protocol.MaxSystemHint}
	list, err := a.store.Systems(ctx)
	if err != nil {
		return v, err
	}
	outages, err := a.store.SystemOutages(ctx, a.now().Add(-systemsHistory), 2000)
	if err != nil {
		return v, err
	}
	for _, s := range list {
		row := a.systemRowOf(s, outages)
		v.Rows = append(v.Rows, row)
		if row.State == "conferindo" || row.State == "conferindo de novo" {
			v.Refresh = 10 // a página acompanha a primeira conferência
		}
		if s.ID == edit && v.Admin {
			v.Form, v.Editing, v.Maint = s, true, a.maintFormOf(s.Maint)
		}
	}
	sortSystems(v.Rows)
	if v.Refresh == 0 && !v.Editing && len(list) > 0 {
		v.Refresh = 60
	}
	if v.Editing {
		v.Refresh = 0 // não apaga o que está sendo digitado
	}
	for _, o := range outages[:min(len(outages), systemsListed)] {
		row := systemOutageRow{Name: o.Name, Start: a.stamp(o.Start), Reason: o.Reason, Open: o.End == nil, Planned: o.Planned, For: span(a.now().Sub(o.Start))}
		if o.End != nil {
			row.For = span(o.End.Sub(o.Start))
		}
		v.Outages = append(v.Outages, row)
	}
	if t := a.systems.blind.Load(); t != nil {
		v.Blind = a.clock(*t)
	}
	return v, nil
}

// systemsPage: GET /painel/sistemas?editar=ID.
func (a *api) systemsPage(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	edit, _ := strconv.ParseInt(q.Get("editar"), 10, 64)
	v, err := a.systemsData(r.Context(), a.base(r, "Sistemas da instituição", "sistemas"), edit)
	if err != nil {
		a.internalError(w, r, "ler os sistemas", err)
		return
	}
	switch q.Get("feito") {
	case "gravado":
		v.Flash = "Gravado. A primeira conferência sai em até 15 segundos."
	case "apagado":
		v.Flash = "Apagado, com o histórico dele. Some da Central na próxima consulta."
	case "marcada":
		v.Flash = "Manutenção marcada. A Central já conta a quem abre a aba Sistemas, e avisa no alto a partir da véspera."
	case "cancelada":
		v.Flash = "Manutenção cancelada. Se o sistema cair, volta a ser aviso."
	}
	a.render(w, r, http.StatusOK, "sistemas", v)
}

func checkSystemForm(s *store.System) error {
	s.Name = strings.Join(strings.Fields(protocol.CleanText(s.Name)), " ")
	s.Hint = strings.Join(strings.Fields(protocol.CleanText(s.Hint)), " ")
	if err := protocol.CheckSuggestionText(s.Name, 2, 60, false); err != nil {
		return fmt.Errorf("o nome: %w", err)
	}
	addr, err := uptime.Parse(s.Address)
	if err != nil {
		return err
	}
	s.Address = addr.String()
	if s.Hint != "" {
		if err := protocol.CheckSuggestionText(s.Hint, 2, protocol.MaxSystemHint, false); err != nil {
			return fmt.Errorf("o que fazer enquanto isso: %w", err)
		}
	}
	return nil
}

// systemSaveAction: POST /painel/sistemas/gravar (id vazio: um novo; nome, endereco, enquanto, central, balao).
func (a *api) systemSaveAction(w http.ResponseWriter, r *http.Request, s panel.Session) {
	r.Body = http.MaxBytesReader(w, r.Body, 32<<10)
	if err := r.ParseForm(); err != nil {
		http.Error(w, "formulário inválido", http.StatusBadRequest)
		return
	}
	x := store.System{Name: r.PostFormValue("nome"), Address: r.PostFormValue("endereco"), Hint: r.PostFormValue("enquanto"),
		Shown: r.PostFormValue("central") == "1", Balloon: r.PostFormValue("balao") == "1", UpdatedAt: a.now(), UpdatedBy: s.Username}
	if v := r.PostFormValue("id"); v != "" {
		id, err := strconv.ParseInt(v, 10, 64)
		if err != nil || id < 1 {
			http.Error(w, "sistema inválido", http.StatusBadRequest)
			return
		}
		x.ID = id
	}
	problem := checkSystemForm(&x)
	if problem == nil {
		_, err := a.store.SaveSystem(r.Context(), x)
		switch {
		case errors.Is(err, store.ErrSystemName), errors.Is(err, store.ErrSystemsFull), errors.Is(err, store.ErrNoSystem):
			problem = err
		case err != nil:
			a.internalError(w, r, "gravar o sistema", err)
			return
		}
	}
	if problem != nil {
		v, err := a.systemsData(r.Context(), a.baseFor(r.Context(), s, "Sistemas da instituição", "sistemas"), x.ID)
		if err != nil {
			a.internalError(w, r, "ler os sistemas", err)
			return
		}
		if !v.Editing { // é novo, ou acabou de ser apagado
			v.Maint = a.maintFormOf(nil)
		}
		v.Form, v.Editing, v.Problem, v.Refresh = x, x.ID > 0, problem.Error(), 0
		a.render(w, r, http.StatusUnprocessableEntity, "sistemas", v)
		return
	}
	shown := "só para a TI"
	if x.Shown {
		shown = "na Central"
	}
	if x.Shown && x.Balloon {
		shown += ", com balão"
	}
	a.audit(r, s, "sistema.cadastro", x.Name, x.Address+" · "+shown)
	a.chromeStale()
	http.Redirect(w, r, systemsURL+"?feito=gravado", http.StatusSeeOther)
}

// maintFormOf preenche o formulário: a marcada, ou a sugestão de hoje à noite. O fuso é o das horas desta página.
func (a *api) maintFormOf(m *store.Maintenance) maintForm {
	loc, now := a.tgLocation(), a.now()
	f := maintForm{Zone: "fuso " + loc.String()}
	if loc == time.Local {
		f.Zone = "fuso do servidor"
	}
	if m != nil && now.Before(m.Until) {
		f.From, f.Until, f.Note, f.Set = m.From.In(loc).Format(scheduleInput), m.Until.In(loc).Format(scheduleInput), m.Note, true
		return f
	}
	n := now.In(loc)
	start := time.Date(n.Year(), n.Month(), n.Day(), 20, 0, 0, 0, loc)
	if !start.After(n) {
		start = start.AddDate(0, 0, 1)
	}
	f.From, f.Until = start.Format(scheduleInput), start.Add(2*time.Hour).Format(scheduleInput)
	return f
}

// readMaintenance lê a manutenção do formulário.
func (a *api) readMaintenance(from, until, note string) (store.Maintenance, error) {
	loc, now := a.tgLocation(), a.now()
	m := store.Maintenance{Note: strings.Join(strings.Fields(protocol.CleanText(note)), " ")}
	var err1, err2 error
	m.From, err1 = time.ParseInLocation(scheduleInput, from, loc)
	m.Until, err2 = time.ParseInLocation(scheduleInput, until, loc)
	switch {
	case err1 != nil || err2 != nil:
		return m, errors.New("diga o dia e a hora do começo e do fim")
	case !m.Until.After(m.From):
		return m, errors.New("o fim tem de ser depois do começo")
	case !m.Until.After(now):
		return m, errors.New("essa hora já passou")
	case m.Until.Sub(m.From) > maintLimit:
		return m, fmt.Errorf("uma manutenção vai até %d dias; para mais que isso, desmarque “Mostrar na Central”", int(maintLimit.Hours()/24))
	case m.From.Sub(now) > maintAhead:
		return m, fmt.Errorf("dá para marcar com até %d dias de antecedência", int(maintAhead.Hours()/24))
	}
	if m.Note != "" {
		if err := protocol.CheckSuggestionText(m.Note, 2, protocol.MaxSystemHint, false); err != nil {
			return m, fmt.Errorf("o que dizer a quem usa: %w", err)
		}
	}
	return m, nil
}

// systemMaintenanceAction: POST /painel/sistemas/{id}/manutencao (inicio, fim e recado; ou cancelar=1).
func (a *api) systemMaintenanceAction(w http.ResponseWriter, r *http.Request, s panel.Session) {
	id, ok := helpID(r)
	if !ok {
		http.NotFound(w, r)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 32<<10)
	if err := r.ParseForm(); err != nil {
		http.Error(w, "formulário inválido", http.StatusBadRequest)
		return
	}
	list, err := a.store.Systems(r.Context())
	if err != nil {
		a.internalError(w, r, "ler os sistemas", err)
		return
	}
	i := slices.IndexFunc(list, func(x store.System) bool { return x.ID == id })
	if i < 0 {
		http.NotFound(w, r)
		return
	}
	var maint *store.Maintenance
	done, detail := "cancelada", "cancelada"
	if r.PostFormValue("cancelar") != "1" {
		m, problem := a.readMaintenance(r.PostFormValue("inicio"), r.PostFormValue("fim"), r.PostFormValue("recado"))
		if problem != nil {
			v, err := a.systemsData(r.Context(), a.baseFor(r.Context(), s, "Sistemas da instituição", "sistemas"), id)
			if err != nil {
				a.internalError(w, r, "ler os sistemas", err)
				return
			}
			v.Problem, v.Maint.From, v.Maint.Until, v.Maint.Note = problem.Error(), r.PostFormValue("inicio"), r.PostFormValue("fim"), r.PostFormValue("recado")
			a.render(w, r, http.StatusUnprocessableEntity, "sistemas", v)
			return
		}
		maint, done, detail = &m, "marcada", a.stamp(m.From)+" a "+a.stamp(m.Until)
	}
	if err := a.store.SetSystemMaintenance(r.Context(), id, maint, s.Username, a.now()); err != nil {
		a.internalError(w, r, "marcar a manutenção", err)
		return
	}
	a.audit(r, s, "sistema.manutencao", list[i].Name, detail)
	a.chromeStale()
	http.Redirect(w, r, systemsURL+"?"+url.Values{"feito": {done}}.Encode(), http.StatusSeeOther)
}

// systemDeleteAction: POST /painel/sistemas/{id}/apagar.
func (a *api) systemDeleteAction(w http.ResponseWriter, r *http.Request, s panel.Session) {
	id, ok := helpID(r)
	if !ok {
		http.NotFound(w, r)
		return
	}
	list, err := a.store.Systems(r.Context())
	if err != nil {
		a.internalError(w, r, "ler os sistemas", err)
		return
	}
	if i := slices.IndexFunc(list, func(x store.System) bool { return x.ID == id }); i >= 0 {
		if _, err := a.store.DeleteSystem(r.Context(), id); err != nil {
			a.internalError(w, r, "apagar o sistema", err)
			return
		}
		a.audit(r, s, "sistema.cadastro", list[i].Name, "apagado")
		a.chromeStale()
	}
	http.Redirect(w, r, systemsURL+"?"+url.Values{"feito": {"apagado"}}.Encode(), http.StatusSeeOther)
}

// systemsStrip: a faixa das páginas de quem atende.
// As de surpresa vêm antes (systemsDown): a primeira diz a cor da faixa.
const systemsStrip = `{{define "sistemas-fora"}}{{with .}}{{$first := index . 0}}<p class="aviso {{if $first.Until}}atencao{{else}}erro{{end}}" role="status">{{if $first.Until}}🔧{{else}}🔴{{end}} {{if gt (len .) 1}}<b>{{len .}} sistemas {{if $first.Until}}em manutenção{{else}}fora do ar{{end}}:</b> {{range $i, $s := .}}{{if $i}}; {{end}}{{$s.Name}}, {{if $s.Until}}em manutenção até {{$s.Until}}{{else}}desde {{$s.Since}}{{end}}{{end}}.{{else}}{{with $first}}{{if .Until}}<b>{{.Name}} está em manutenção programada</b> até {{.Until}}.{{else}}<b>{{.Name}} está fora do ar</b> desde {{.Since}} (há {{.For}}): {{.Reason}}.{{end}}{{end}}{{end}} <a href="/painel/sistemas">Ver os sistemas</a></p>{{end}}{{end}}`

var _ = template.Must(pages.New("sistemas").Parse(`{{template "topo" .}}
<h1>Os sistemas estão no ar?</h1>
<p class="muted">O servidor confere cada um a cada minuto. Quando um cai, a Central avisa quem usa os computadores que a TI já sabe, e o canal do Telegram avisa a equipe.</p>
{{if .Blind}}<p class="aviso atencao" role="status"><b>Nenhum sistema responde a este servidor desde {{.Blind}}.</b> Parece a rede dele, e não os sistemas: nada foi dado como fora do ar, e ninguém foi avisado.</p>{{end}}
{{if .Rows}}<div class="card"><div class="tabela"><table><thead><tr><th>Sistema</th><th>Situação</th><th>Resposta</th><th>Últimos 30 dias</th><th>Certificado</th>{{if .Admin}}<th></th>{{end}}</tr></thead><tbody>
{{range .Rows}}<tr><td><b>{{.Name}}</b><br><small class="muted">{{.Address}}</small>{{if not .Shown}}<br><small class="muted">só para a TI</small>{{end}}</td>
<td class="col-texto"><span class="job {{.Class}}">{{.State}}</span>{{with .Detail}}<br><small>{{.}}</small>{{end}}{{with .Note}}<br><small class="muted">{{.}}</small>{{end}}{{with .Maint}}<br><small>🔧 {{.}}</small>{{end}}</td>
<td class="nowrap">{{or .Took "—"}}</td><td class="nowrap">{{or .Uptime "—"}}{{with .UptimeNote}}<br><small class="muted">{{.}}</small>{{end}}</td>
<td class="nowrap">{{if .CertClass}}<span class="job {{.CertClass}}">{{.Cert}}</span>{{else}}{{or .Cert "—"}}{{end}}</td>
{{if $.Admin}}<td class="nowrap"><a class="btn sec" href="/painel/sistemas?editar={{.ID}}#cadastro" aria-label="Alterar {{.Name}}">Alterar</a></td>{{end}}</tr>{{end}}</tbody></table></div></div>
{{else}}<p class="vazio"><strong>Nenhum sistema cadastrado ainda</strong>{{if .Admin}}Comece pelos que mais geram ligação quando caem: o processo eletrônico, o e-mail, o ponto.{{else}}Um administrador cadastra.{{end}}</p>{{end}}
{{if .Admin}}<div class="card" id="cadastro"><div class="card-cab"><h2>{{if .Editing}}Alterar{{else}}Incluir um sistema{{end}}</h2></div>
{{if .Problem}}<p class="aviso erro" role="alert"><b>Nada foi gravado:</b> {{.Problem}}.</p>{{end}}
<form class="formulario" method="post" action="/painel/sistemas/gravar">{{if .Editing}}<input type="hidden" name="id" value="{{.Form.ID}}">{{end}}
<div class="campo"><label for="si-nome">Nome, como as pessoas o chamam</label><input id="si-nome" name="nome" value="{{.Form.Name}}" minlength="2" maxlength="60" required placeholder="Ex.: Processo eletrônico"></div>
<div class="campo"><label for="si-endereco">Endereço</label><input id="si-endereco" name="endereco" value="{{.Form.Address}}" maxlength="300" required placeholder="https://processo.exemplo.local/"><small class="muted">A página (https://…), ou servidor:porta para conferir só se a porta responde. Use o endereço interno que este servidor alcança.</small></div>
<div class="campo"><label for="si-enquanto">O que fazer enquanto isso <span class="muted">(opcional)</span></label><input id="si-enquanto" name="enquanto" value="{{.Form.Hint}}" maxlength="{{.MaxHint}}" placeholder="Ex.: Prazos: use o formulário de indisponibilidade da intranet."></div>
<div class="campo"><label class="caixa"><input type="checkbox" name="central" value="1"{{if .Form.Shown}} checked{{end}}> Mostrar na Central, para quem usa os computadores</label>
<label class="caixa"><input type="checkbox" name="balao" value="1"{{if .Form.Balloon}} checked{{end}}> Quando cair, avisar também num balão perto do relógio</label></div>
<p class="acoes"><button type="submit">Gravar</button>{{if .Editing}} <a class="btn sec" href="/painel/sistemas">Cancelar</a>{{end}}</p></form>
{{if .Editing}}<form class="formulario separado" method="post" action="/painel/sistemas/{{.Form.ID}}/manutencao" id="manutencao"><h3>Manutenção programada</h3><p class="muted">Quem usa fica sabendo antes, e a queda dentro desse horário não vira aviso no canal nem conta nos 30 dias. Se a hora passar e ele não voltar, o canal avisa.</p>
<div class="campo"><label for="si-inicio">Começa <span class="muted">({{.Maint.Zone}})</span></label><input id="si-inicio" type="datetime-local" name="inicio" value="{{.Maint.From}}" required></div>
<div class="campo"><label for="si-fim">Termina</label><input id="si-fim" type="datetime-local" name="fim" value="{{.Maint.Until}}" required></div>
<div class="campo"><label for="si-recado">O que dizer a quem usa <span class="muted">(opcional)</span></label><input id="si-recado" name="recado" value="{{.Maint.Note}}" maxlength="{{.MaxHint}}" placeholder="Ex.: Volta com a versão nova. Prazos não correm nesse período."></div>
<p class="acoes"><button type="submit">{{if .Maint.Set}}Remarcar{{else}}Marcar{{end}}</button>{{if .Maint.Set}} <button class="sec" type="submit" name="cancelar" value="1" formnovalidate>Cancelar a manutenção</button>{{end}}</p></form>
<form class="formulario separado" method="post" action="/painel/sistemas/{{.Form.ID}}/apagar"><p class="acoes"><button class="perigo" type="submit">Apagar este sistema</button> <span class="muted">Deixa de ser conferido, some da Central e leva junto o histórico de quedas.</span></p></form>{{end}}</div>{{end}}
{{if .Outages}}<div class="card"><div class="card-cab"><h2>Quedas nos últimos 30 dias</h2></div><div class="tabela"><table><thead><tr><th>Sistema</th><th>Começou</th><th>Durou</th><th>Motivo</th></tr></thead><tbody>
{{range .Outages}}<tr><td>{{.Name}}</td><td class="nowrap">{{.Start}}</td><td class="nowrap">{{if .Open}}<span class="job {{if .Planned}}adiado{{else}}falhou{{end}}">há {{.For}}</span>{{else}}{{.For}}{{end}}</td><td class="col-texto">{{if .Planned}}<b>Manutenção programada.</b> {{end}}{{.Reason}}</td></tr>{{end}}</tbody></table></div></div>{{end}}
{{template "fim"}}`))

// --- No Telegram ----------------------------------------------------------------------------

const (
	tgSystemRecent = 2 * time.Hour // a queda mais velha não é novidade (o robô ficou parado, o canal acabou de ligar)
	tgSystemKey    = "telegram:sistema:"
	tgCertKey      = "telegram:certificado:"
)

// tgCertDays: com quantos dias para vencer o canal lembra do certificado. Um aviso em cada.
var tgCertDays = []int{1, 7, 30}

// tgSystems conta ao canal o que caiu, o que voltou e o certificado que vai vencer.
func (a *api) tgSystems(ctx context.Context, c *telegram.Client, chat string) error {
	if chat == "" || !a.tgChannelWants(alerts.KindSystems) {
		return nil
	}
	now := a.now()
	list, err := a.store.SystemOutages(ctx, now.Add(-tgSystemRecent), 200)
	if err != nil {
		return err
	}
	list = slices.DeleteFunc(list, func(o store.SystemOutage) bool { return o.Planned }) // dentro da manutenção, ninguém se surpreende
	slices.Reverse(list)                                                                 // a mais antiga primeiro
	var keys []string
	for _, o := range list {
		keys = append(keys, fmt.Sprintf("%s%d:fora", tgSystemKey, o.ID), fmt.Sprintf("%s%d:voltou", tgSystemKey, o.ID))
	}
	sent := map[string]bool{}
	if len(keys) > 0 {
		if sent, err = a.tgStateNow().sent.Sent(ctx, a.store, keys); err != nil {
			return err
		}
	}
	var down, back []store.SystemOutage
	var downKeys, backKeys []string
	for i, o := range list {
		fell, returned := keys[2*i], keys[2*i+1]
		switch {
		case o.End == nil && !sent[fell] && now.Sub(o.Start) < tgSystemRecent:
			down, downKeys = append(down, o), append(downKeys, fell)
		case o.End != nil && sent[fell] && !sent[returned]: // da queda que ninguém soube, não se conta a volta
			back, backKeys = append(back, o), append(backKeys, returned)
		}
	}
	say := func(h telegram.HTML, kb telegram.Keyboard, keys []string) error {
		if err := a.tgChannelSend(ctx, c, chat, h, kb, false); err != nil {
			return err
		}
		return a.tgStateNow().sent.Mark(ctx, a.store, keys, now)
	}
	if len(down) > 0 {
		h := telegram.HTML("")
		for i, o := range down {
			if i > 0 {
				h += "\n"
			}
			h += telegram.Fmt("🔴 <b>%s está fora do ar</b> desde %s\n%s", o.Name, a.clock(o.Start), o.Reason)
		}
		told := "Quem abre a Central já vê que a TI sabe."
		if !slices.ContainsFunc(down, func(o store.SystemOutage) bool { return o.Shown }) {
			told = "Não aparece na Central (cadastrado só para a TI)."
		}
		if err := say(h+"\n\n"+tgHint(told+" Aviso aqui quando voltar."), nil, downKeys); err != nil {
			return err
		}
	}
	if len(back) > 0 {
		h := telegram.HTML("")
		for i, o := range back {
			if i > 0 {
				h += "\n"
			}
			h += telegram.Fmt("🟢 <b>%s voltou</b> às %s. Ficou %s fora do ar.", o.Name, a.clock(*o.End), span(o.End.Sub(o.Start)))
		}
		if err := say(h, nil, backKeys); err != nil {
			return err
		}
	}
	return a.tgCertificates(ctx, now, say)
}

func (a *api) tgCertificates(ctx context.Context, now time.Time, say func(telegram.HTML, telegram.Keyboard, []string) error) error {
	list, err := a.store.Systems(ctx)
	if err != nil {
		return err
	}
	var due []store.System
	var keys []string
	for _, s := range list {
		left := s.State.CertUntil.Sub(now)
		if s.State.CertUntil.IsZero() || left <= 0 { // vencido, o sistema já conta como fora do ar
			continue
		}
		for _, d := range tgCertDays {
			if left <= time.Duration(d)*24*time.Hour {
				due, keys = append(due, s), append(keys, fmt.Sprintf("%s%d:%s:%d", tgCertKey, s.ID, s.State.CertUntil.Format("2006-01-02"), d))
				break
			}
		}
	}
	if len(due) == 0 {
		return nil
	}
	sent, err := a.tgStateNow().sent.Sent(ctx, a.store, keys)
	if err != nil {
		return err
	}
	h, news := telegram.HTML("🔐 <b>Certificado para renovar</b>\n"), []string(nil)
	for i, s := range due {
		if !sent[keys[i]] {
			news = append(news, keys[i])
			h += telegram.Fmt("\n• <b>%s</b>: vence em %s (%s)", s.Name, s.State.CertUntil.In(a.tgLocation()).Format("02/01/2006"), daysLeft(s.State.CertUntil.Sub(now)))
		}
	}
	if len(news) == 0 {
		return nil
	}
	return say(h+"\n\n"+tgHint("Vencido, o navegador mostra um erro no lugar do sistema, para todo mundo ao mesmo tempo."), nil, news)
}

func daysLeft(d time.Duration) string {
	switch n := int(d.Hours() / 24); n {
	case 0:
		return "menos de 1 dia"
	case 1:
		return "1 dia"
	default:
		return fmt.Sprintf("%d dias", n)
	}
}

// systemWeek: as quedas da semana, para o relatório do canal: quem ficou mais tempo fora na frente.
func systemWeek(list []store.SystemOutage, from, to time.Time) []telegram.HTML {
	type total struct {
		name string
		n    int
		out  time.Duration
	}
	var all []total
	for _, o := range list {
		if o.Planned {
			continue
		}
		start, end := o.Start, to
		if o.End != nil && o.End.Before(to) {
			end = *o.End
		}
		if start.Before(from) {
			start = from
		}
		if !end.After(start) {
			continue
		}
		i := slices.IndexFunc(all, func(t total) bool { return t.name == o.Name })
		if i < 0 {
			i, all = len(all), append(all, total{name: o.Name})
		}
		all[i].n, all[i].out = all[i].n+1, all[i].out+end.Sub(start)
	}
	slices.SortStableFunc(all, func(x, y total) int { return cmp.Compare(y.out, x.out) })
	var out []telegram.HTML
	for _, t := range all[:min(len(all), 5)] {
		out = append(out, telegram.Fmt("<b>%s</b>: %d %s, %s fora do ar", t.name, t.n, plural(t.n, "queda", "quedas"), span(t.out)))
	}
	if n := len(all) - 5; n > 0 {
		out = append(out, telegram.Fmt("e mais %d %s", n, plural(n, "sistema", "sistemas")))
	}
	return out
}

// tgSystemsCommand: /sistemas.
func (a *api) tgSystemsCommand(ctx context.Context, c *telegram.Client, chat int64) {
	list, err := a.store.Systems(ctx)
	if err != nil {
		a.logger.Error("Telegram: sistemas", "error", err)
		a.tgSend(ctx, c, chat, tgWarn("Não deu para ler os sistemas agora; tente de novo em instantes."), nil)
		return
	}
	if len(list) == 0 {
		a.tgSend(ctx, c, chat, "Nenhum sistema cadastrado. Um administrador cadastra no painel, em <b>Sistemas</b>.", nil)
		return
	}
	h := telegram.HTML("🖥 <b>Os sistemas estão no ar?</b>\n")
	icon := map[string]string{"concluido": "🟢", "falhou": "🔴", "adiado": "🟡"}
	rows := make([]systemRow, len(list))
	for i, s := range list {
		rows[i] = a.systemRowOf(s, nil)
	}
	sortSystems(rows)
	for _, r := range rows {
		h += telegram.Fmt("\n%s <b>%s</b>: %s", cmp.Or(icon[r.Class], "⚪️"), r.Name, r.State)
		if r.Detail != "" {
			h += telegram.Fmt("\n<i>%s</i>", r.Detail)
		}
		if r.Maint != "" {
			h += telegram.Fmt("\n🔧 %s", r.Maint)
		}
		if r.CertClass != "" {
			h += telegram.Fmt("\n🔐 certificado %s", r.Cert)
		}
	}
	a.tgSend(ctx, c, chat, h, nil)
}
