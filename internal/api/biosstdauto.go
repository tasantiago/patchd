package api

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/tasantiago/patchd/internal/biosauto"
	"github.com/tasantiago/patchd/internal/biosconfig"
	"github.com/tasantiago/patchd/internal/biosplain"
	"github.com/tasantiago/patchd/internal/biosstd"
	"github.com/tasantiago/patchd/internal/jobs"
	"github.com/tasantiago/patchd/internal/panel"
	"github.com/tasantiago/patchd/internal/store"
	"github.com/tasantiago/patchd/internal/texto"
)

// O padrão da BIOS mantido sozinho (docs/bios-rotacao.md): quem sai do que a casa escolheu volta, com o mesmo freio da troca da senha. Desligado até o
// administrador dizer quais objetivos.

const (
	// BIOSStdAutoKey: os objetivos que o patchd mantém sozinho, separados por vírgula. Vazio: nenhum.
	BIOSStdAutoKey = "PATCHD_BIOS_PADRAO_AUTO"

	biosStdAutoBy = "padrão automático"
	// biosStdMemory: até onde olhar o que ele já fez.
	biosStdMemory = 90 * 24 * time.Hour
	// O computador que volta a sair do padrão tantas vezes neste prazo tem alguém, ou a própria BIOS, desfazendo: insistir não resolve.
	biosStdTimes  = 3
	biosStdWithin = 30 * 24 * time.Hour
	// biosStdPerson: quanto tempo vale o que uma pessoa pediu pelo painel ao contrário do padrão.
	biosStdPerson = 7 * 24 * time.Hour
)

// biosStdAutoGoals: os objetivos ligados, na ordem do padrão.
func (a *api) biosStdAutoGoals() (out []string) {
	if a.params == nil {
		return nil
	}
	on := strings.Split(a.params.Value(BIOSStdAutoKey), ",")
	for _, g := range biosstd.Goals {
		if slices.Contains(on, g) {
			out = append(out, g)
		}
	}
	return out
}

// stdDue: um computador fora do padrão, com o que ele receberia.
type stdDue struct {
	target stdTarget
	Model  string
	Wait   string
}

// stdRotation é o retrato do padrão automático.
type stdRotation struct {
	Goals []string
	Due   []stdDue
	Gate  *biosauto.Gate
	Stops []biosauto.Stop
	Holds []biosauto.Hold
}

// stdAttempts: o que os pedidos automáticos já deram, e quantos cada computador recebeu há pouco. O que não chegou à BIOS não conta.
func stdAttempts(list []store.JobRow, model map[string]string, now time.Time) (out []biosauto.Attempt, recent map[string]int) {
	recent = map[string]int{}
	for _, j := range list {
		t := biosauto.Attempt{Model: model[j.MachineID], At: j.CreatedAt}
		switch {
		case !jobs.Final(j.State):
			t.Outcome = biosauto.Waiting
		case j.State == jobs.StateDone:
			t.Outcome = biosauto.Good
		case j.State == jobs.StateFailed || j.State == jobs.StateRejected:
			t.Outcome = biosauto.Bad
		default:
			continue
		}
		if t.Model == "" {
			continue // aposentado depois
		}
		if now.Sub(j.CreatedAt) < biosStdWithin {
			recent[j.MachineID]++
		}
		out = append(out, t)
	}
	return out, recent
}

// biosStdAutoNow faz a conta sobre um parque já lido, sem mudar nada.
func (a *api) biosStdAutoNow(ctx context.Context, plans []stdPlan) (r stdRotation, err error) {
	r.Goals = a.biosStdAutoGoals()
	if r.Holds, err = a.store.BIOSHolds(ctx, store.BIOSAutoStandard); err != nil {
		return r, err
	}
	if len(r.Goals) == 0 {
		return r, nil
	}
	modelOf, err := a.biosModels(ctx)
	if err != nil {
		return r, err
	}
	now := a.now()
	done, err := a.store.BIOSSettingsBy(ctx, biosStdAutoBy, now.Add(-biosStdMemory))
	if err != nil {
		return r, err
	}
	machines, err := a.store.Machines(ctx)
	if err != nil {
		return r, err
	}
	open, err := a.provisioningNow(ctx)
	if err != nil {
		return r, err
	}
	seen := make(map[string]time.Time, len(machines))
	for _, m := range machines {
		seen[m.ID] = m.LastSeenAt
	}
	model := make(map[string]string, len(plans))
	for _, p := range plans {
		model[p.lote.row.MachineID] = modelOf(p.lote)
	}
	attempts, recent := stdAttempts(done, model, now)
	r.Gate, r.Stops = biosauto.Judge(attempts, r.Holds, a.biosAutoConfig().PerDay, now)
	for _, p := range plans {
		changes, id := p.changes(r.Goals), p.lote.row.MachineID
		if len(changes) == 0 || len(changes) > biosconfig.MaxChanges {
			continue
		}
		d := stdDue{target: stdTarget{plan: p, changes: changes}, Model: model[id]}
		switch risky := slices.ContainsFunc(changes, func(c biosconfig.Change) bool { rule, _ := biosconfig.Lookup(c.Name); return rule.Risk }); {
		case risky:
			d.Wait = "a mudança é de risco alto: só pela tela do computador"
		case open[id]:
			d.Wait = "há uma ficha de provisionamento aberta para ele"
		case p.settings.LastState == jobs.StateFailed || p.settings.LastState == jobs.StateRejected:
			d.Wait = fmt.Sprintf("a última alteração falhou (job %d): alguém precisa ver o motivo", p.settings.LastJob)
		case p.settings.LastState == jobs.StateExpired && p.settings.LastFinished != nil && now.Sub(*p.settings.LastFinished) < biosAutoRetry:
			d.Wait = "a última não chegou a tempo; nova tentativa um dia depois"
		case p.settings.LastState == jobs.StateCanceled && p.settings.LastFinished != nil && now.Sub(*p.settings.LastFinished) < biosAutoRetry:
			d.Wait = fmt.Sprintf("alguém cancelou a última (job %d); nova tentativa um dia depois", p.settings.LastJob)
		case stdOpposite(p, changes, now):
			d.Wait = fmt.Sprintf("alguém pediu o contrário pelo painel (job %d): fica assim por 7 dias", p.settings.LastJob)
		case recent[id] >= biosStdTimes:
			d.Wait = fmt.Sprintf("já voltou ao padrão %d vezes em 30 dias, e saiu de novo: veja quem o muda", recent[id])
		case now.Sub(seen[id]) > biosAutoSeen:
			d.Wait = "não falou com o servidor nas últimas horas"
		default:
			ok, err := a.stdTookEffect(ctx, p, changes)
			if err != nil {
				return r, err
			}
			if !ok {
				d.Wait = fmt.Sprintf("a BIOS aceitou a mudança (job %d) e continua com o valor antigo: confira na tela dela", p.settings.LastJob)
			}
		}
		r.Due = append(r.Due, d)
	}
	return r, nil
}

// stdOpposite: a última alteração, há pouco, pôs uma destas configurações em outro valor. O automático nunca faz isso: foi uma pessoa.
func stdOpposite(p stdPlan, changes []biosconfig.Change, now time.Time) bool {
	if p.settings.LastState != jobs.StateDone || p.settings.LastFinished == nil || now.Sub(*p.settings.LastFinished) >= biosStdPerson {
		return false
	}
	last, err := jobPayloadBIOSSettings(p.settings.LastPayload)
	return err == nil && slices.ContainsFunc(changes, func(c biosconfig.Change) bool {
		return slices.ContainsFunc(last.Changes, func(x biosconfig.Change) bool { return x.Name == c.Name && x.Value != c.Value })
	})
}

// stdTookEffect: a última alteração já tinha estas mudanças? Então elas só valem de novo se o inventário mostrou o valor sair do padrão depois dela.
func (a *api) stdTookEffect(ctx context.Context, p stdPlan, changes []biosconfig.Change) (bool, error) {
	if p.settings.LastState != jobs.StateDone || p.settings.LastFinished == nil {
		return true, nil
	}
	last, err := jobPayloadBIOSSettings(p.settings.LastPayload)
	if err != nil {
		return true, nil
	}
	same := func(c biosconfig.Change) bool { return slices.Contains(last.Changes, c) }
	if !slices.ContainsFunc(changes, same) {
		return true, nil
	}
	log, err := a.store.BIOSChanges(ctx, store.BIOSChangeFilter{MachineID: p.lote.row.MachineID, Since: *p.settings.LastFinished, Limit: 500})
	if err != nil {
		return false, err
	}
	for _, c := range changes {
		if same(c) && !slices.ContainsFunc(log, func(x store.BIOSChange) bool { return x.Name == c.Name && x.From == c.Value }) {
			return false, nil
		}
	}
	return true, nil
}

// biosStdAutoPass é uma passada. n: os pedidos.
func (a *api) biosStdAutoPass(ctx context.Context) (n int, err error) {
	if a.jobKey == nil || len(a.biosStdAutoGoals()) == 0 {
		return 0, nil
	}
	plans, err := a.biosStdPlans(ctx)
	if err != nil {
		return 0, err
	}
	r, err := a.biosStdAutoNow(ctx, plans)
	if err != nil {
		return 0, err
	}
	if err := a.holdBIOSAuto(ctx, store.BIOSAutoStandard, r.Stops); err != nil {
		return 0, err
	}
	var errs []error
	for _, d := range r.Due {
		if ctx.Err() != nil || len(errs) > 5 {
			break
		}
		if d.Wait != "" || r.Gate.Take(d.Model) != "" {
			continue
		}
		p, id := d.target.plan, d.target.plan.lote.row.MachineID
		busy, err := a.biosJobOpen(ctx, id)
		var job int64
		if err == nil && !busy {
			job, err = a.issueBIOSSettings(ctx, id, p.lote.facts, p.lote.active, d.target.changes, biosStdAutoBy)
		}
		if err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", short(id), err))
		}
		if job == 0 {
			r.Gate.Release(d.Model)
			continue
		}
		n++
		var what []string
		for _, c := range d.target.changes {
			what = append(what, c.Name+" → "+c.Value)
		}
		a.auditServer(ctx, "bios.config.job", id, texto.Clip(fmt.Sprintf("job %d; padrão automático; %s", job, strings.Join(what, "; ")), 1000))
	}
	return n, errors.Join(errs...)
}

// stdAutoView: o cartão do padrão automático.
type stdAutoView struct {
	Goals     []string
	Limit     int
	Left      int
	Holds     []biosHoldRow
	Rows      []stdMachineRow
	Going     int
	Waiting   int
	More      int
	MinReason int
	MaxReason int
}

func (a *api) biosStdAutoView(ctx context.Context, plans []stdPlan, machine func(stdPlan) stdMachineRow) (*stdAutoView, error) {
	r, err := a.biosStdAutoNow(ctx, plans)
	if err != nil {
		return nil, err
	}
	v := &stdAutoView{Limit: a.biosAutoConfig().PerDay, MinReason: minReasonLength, MaxReason: maxReasonLength}
	for _, g := range r.Goals {
		v.Goals = append(v.Goals, biosstd.GoalLabel[g])
	}
	for _, h := range r.Holds {
		if h.On() {
			v.Holds = append(v.Holds, biosHoldRow{h.Scope, biosHoldScope(h.Scope), h.Reason, a.stamp(h.HeldAt)})
		}
	}
	if r.Gate == nil {
		return v, nil
	}
	v.Left = r.Gate.Left()
	for _, d := range r.Due {
		row := machine(d.target.plan)
		for _, c := range d.target.changes {
			row.Changes = append(row.Changes, biosplain.Change(c.Name, c.Value))
		}
		if row.Detail = cmp.Or(d.Wait, r.Gate.Take(d.Model)); row.Detail == "" {
			v.Going++
		} else {
			v.Waiting++
		}
		if len(v.Rows) == lotePreviewRows {
			v.More++
			continue
		}
		v.Rows = append(v.Rows, row)
	}
	return v, nil
}

// biosStdResumeAction: POST /painel/bios/padrao/continuar (escopo, motivo).
func (a *api) biosStdResumeAction(w http.ResponseWriter, r *http.Request, s panel.Session) {
	r.Body = http.MaxBytesReader(w, r.Body, 4096)
	reason := strings.Join(strings.Fields(r.PostFormValue("motivo")), " ")
	if n := len([]rune(reason)); n < minReasonLength || n > maxReasonLength {
		http.Redirect(w, r, padraoBase+"?erro=motivo", http.StatusSeeOther)
		return
	}
	a.resumeBIOSAuto(w, r, s, store.BIOSAutoStandard, r.PostFormValue("escopo"), reason, padraoBase)
}
