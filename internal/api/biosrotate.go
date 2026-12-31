package api

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"time"

	"github.com/tasantiago/patchd/internal/biosauto"
	"github.com/tasantiago/patchd/internal/biospw"
	"github.com/tasantiago/patchd/internal/biosver"
	"github.com/tasantiago/patchd/internal/jobs"
	"github.com/tasantiago/patchd/internal/store"
)

// A troca automática da senha da BIOS (docs/bios-rotacao.md): por prazo, depois de alguém ver, e a primeira de quem está sem nenhuma. Tudo desligado até o
// administrador escolher. Cada gravação é a de sempre (uma chamada ao fabricante, sem repetir); quem decide a vez e a parada é internal/biosauto.

const (
	// BIOSRotateKey: de quantos em quantos dias a senha da BIOS é trocada. "0": só a pedido.
	BIOSRotateKey = "PATCHD_BIOS_SENHA_DIAS"
	// BIOSRotateSeenKey: quantas horas depois de vista por alguém. "0": só a pedido.
	BIOSRotateSeenKey = "PATCHD_BIOS_SENHA_VISTA"
	// BIOSRotateNewKey: "1" define a senha em quem está sem nenhuma.
	BIOSRotateNewKey = "PATCHD_BIOS_SENHA_SEM"
	// BIOSAutoLimitKey: quantos computadores por dia, no máximo.
	BIOSAutoLimitKey = "PATCHD_BIOS_AUTO_DIA"

	biosAutoEvery = 10 * time.Minute
	biosAutoSeen  = 2 * time.Hour // só quem falou há pouco: a gravação chega logo, e o prazo do job não vence
	biosAutoRetry = 24 * time.Hour
	// biosAutoQuiet: quem acabou de ver a senha ainda pode estar na frente do computador.
	biosAutoQuiet = 8 * time.Hour
	biosAutoLimit = 50 // sem o parâmetro
	biosAutoBy    = "automático"
)

type biosAutoConfig struct {
	Days   int
	Seen   time.Duration
	New    bool
	PerDay int
}

func (c biosAutoConfig) on() bool { return c.Days > 0 || c.Seen > 0 || c.New }

func (a *api) biosAutoConfig() biosAutoConfig {
	c := biosAutoConfig{PerDay: biosAutoLimit}
	if a.params == nil {
		return c
	}
	num := func(key string) int {
		n, _ := strconv.Atoi(a.params.Value(key))
		return max(n, 0)
	}
	c.Days, c.Seen, c.New = num(BIOSRotateKey), time.Duration(num(BIOSRotateSeenKey))*time.Hour, a.params.Value(BIOSRotateNewKey) == "1"
	if n := num(BIOSAutoLimitKey); n > 0 {
		c.PerDay = n
	}
	return c
}

// biosDue: por que a senha deste computador deve mudar agora, e desde quando; vazio: não deve.
type biosDue struct {
	plan  lotePlan
	Why   string
	Since time.Time
	Rank  int // quem vai antes
	Model string
	Wait  string // por que ainda não foi (biosauto, ou o próprio computador)
	By    string // em nome de quem; vazio: a troca automática
}

const (
	dueSeen = "vista por alguém"
	dueNew  = "a BIOS está sem senha"
	dueLost = "tinha a da guarda, e hoje está sem senha"
	dueAge  = "passou do prazo"
)

// due decide pelo que a guarda e o inventário dizem, sem olhar quem mais está na fila.
func (c biosAutoConfig) due(p lotePlan, now time.Time) (d biosDue, ok bool) {
	d.plan = p
	switch p.Situation {
	case loteGuard:
		if !p.swappable() {
			return d, false
		}
		if at := p.active.LastRevealedAt; at != nil {
			if now.Sub(*at) < max(c.Seen, biosAutoQuiet) {
				return d, false
			}
			if c.Seen > 0 {
				d.Why, d.Since = dueSeen, at.Add(c.Seen)
				return d, true
			}
		}
		if limit := time.Duration(c.Days) * 24 * time.Hour; c.Days > 0 && now.Sub(p.active.UpdatedAt) >= limit {
			d.Why, d.Since, d.Rank = dueAge, p.active.UpdatedAt.Add(limit), 2
			return d, true
		}
	case loteDefine, loteLost:
		if c.New && !p.Failed {
			d.Why, d.Rank = dueNew, 1
			if p.Situation == loteLost {
				d.Why = dueLost
			}
			return d, true
		}
	}
	return d, false
}

// biosAutoHold: por que este computador espera, mesmo tendo chegado a vez dele.
func biosAutoHold(p lotePlan, escrowID string, seen, now time.Time, open bool) string {
	if open {
		return "há uma ficha de provisionamento aberta para ele"
	}
	i := slices.IndexFunc(p.row.Passwords, func(b store.BIOSPassword) bool { return b.State == store.BIOSPending })
	if i >= 0 {
		b := p.row.Passwords[i]
		switch {
		case b.JobID != 0:
			return "a gravação já está a caminho"
		case b.EscrowKeyID != escrowID:
			return "a senha pendente foi fechada com outra chave de guarda"
		case b.Result != "" && now.Sub(b.UpdatedAt) < biosAutoRetry:
			return "a última não chegou à BIOS; nova tentativa um dia depois (" + b.Result + ")"
		case b.CreatedBy != biosAutoBy && now.Sub(b.CreatedAt) < biosAutoRetry:
			return "alguém preparou uma senha hoje e ainda não a gravou"
		}
	}
	if now.Sub(seen) > biosAutoSeen {
		return "não falou com o servidor nas últimas horas"
	}
	return ""
}

// biosAttempts: o que as trocas automáticas já deram, para o freio.
func biosAttempts(plans []lotePlan, model func(lotePlan) string) (out []biosauto.Attempt) {
	for _, p := range plans {
		if p.Situation == loteExempt { // o que falhou numa máquina virtual não diz nada do modelo
			continue
		}
		for _, b := range p.row.Passwords {
			if b.CreatedBy != biosAutoBy {
				continue
			}
			t := biosauto.Attempt{Model: model(p), At: b.CreatedAt}
			switch b.State {
			case store.BIOSActive, store.BIOSReplaced:
				t.Outcome = biosauto.Good
			case store.BIOSFailed, store.BIOSUncertain:
				t.Outcome = biosauto.Bad
			case store.BIOSPending:
				if b.JobID == 0 {
					continue // não chegou à BIOS
				}
				t.Outcome = biosauto.Waiting
			}
			out = append(out, t)
		}
	}
	return out
}

// biosModels dá o nome do modelo de cada computador; sem ele, a marca: ela também separa quem vai primeiro.
func (a *api) biosModels(ctx context.Context) (func(lotePlan) string, error) {
	hw, err := a.store.FleetHardware(ctx)
	if err != nil {
		return nil, err
	}
	return func(p lotePlan) string {
		h := hw[p.row.MachineID]
		if _, name, ok := biosver.Model(h.Manufacturer, h.Model); ok {
			return name
		}
		return "modelo não informado (" + dash(vendorLabel(p.row.Interface)) + ")"
	}, nil
}

// biosRotation é o retrato da troca automática: quem está na hora, por que alguém espera, e o que parou.
type biosRotation struct {
	Config biosAutoConfig
	Due    []biosDue // na ordem em que vão
	Gate   *biosauto.Gate
	Stops  []biosauto.Stop // as que começam agora
	Holds  []biosauto.Hold
	Plans  []lotePlan
	Seen   map[string]time.Time
}

// biosRotationNow lê o parque e faz a conta, sem mudar nada.
func (a *api) biosRotationNow(ctx context.Context) (r biosRotation, err error) {
	r.Config = a.biosAutoConfig()
	if r.Plans, _, err = a.biosFleetPlans(ctx); err != nil {
		return r, err
	}
	model, err := a.biosModels(ctx)
	if err != nil {
		return r, err
	}
	if r.Holds, err = a.store.BIOSHolds(ctx, store.BIOSAutoPassword); err != nil {
		return r, err
	}
	machines, err := a.store.Machines(ctx)
	if err != nil {
		return r, err
	}
	r.Seen = make(map[string]time.Time, len(machines))
	for _, m := range machines {
		r.Seen[m.ID] = m.LastSeenAt
	}
	open, err := a.provisioningNow(ctx)
	if err != nil {
		return r, err
	}
	now := a.now()
	r.Gate, r.Stops = biosauto.Judge(biosAttempts(r.Plans, model), r.Holds, r.Config.PerDay, now)
	escrowID := ""
	if a.escrow != nil {
		escrowID = a.escrow.id
	}
	for _, p := range r.Plans {
		d, ok := r.Config.due(p, now)
		if !ok {
			continue
		}
		id := p.row.MachineID
		d.Model, d.Wait = model(p), biosAutoHold(p, escrowID, r.Seen[id], now, open[id])
		r.Due = append(r.Due, d)
	}
	slices.SortStableFunc(r.Due, func(x, y biosDue) int {
		return cmp.Or(cmp.Compare(x.Rank, y.Rank), x.Since.Compare(y.Since), cmp.Compare(x.plan.row.MachineID, y.plan.row.MachineID))
	})
	return r, nil
}

// provisioningNow: os computadores com uma ficha de provisionamento aberta. Quem está na bancada tem um técnico na frente, e a BIOS dele não muda sozinha.
func (a *api) provisioningNow(ctx context.Context) (map[string]bool, error) {
	orders, err := a.store.ProvisionOrders(ctx, store.ProvisionFilter{Open: true, Limit: 5000})
	if err != nil {
		return nil, err
	}
	out := map[string]bool{}
	for _, o := range orders {
		for _, id := range []string{o.MachineID, o.NewMachineID} {
			if id != "" {
				out[id] = true
			}
		}
	}
	return out, nil
}

// biosAutoLoop troca as senhas da BIOS que estão na hora, e devolve ao padrão quem saiu dele.
func (a *api) biosAutoLoop(ctx context.Context) {
	t := time.NewTicker(biosAutoEvery)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		if n, err := a.orderBIOSPass(ctx, ""); err != nil && ctx.Err() == nil {
			a.logger.Warn("senha da BIOS das fichas: a passada falhou; tento de novo na próxima", "error", err, "trocas", n)
		} else if n > 0 {
			a.logger.Info("senha da BIOS das fichas: trocas pedidas", "trocas", n)
		}
		// Uma depois da outra: a mudança de parâmetro leva a senha de hoje, e não pode cruzar com a troca dela.
		if n, err := a.biosRotatePass(ctx); err != nil && ctx.Err() == nil {
			a.logger.Warn("senha da BIOS: a passada automática falhou; tento de novo na próxima", "error", err, "trocas", n)
		} else if n > 0 {
			a.logger.Info("senha da BIOS: trocas automáticas pedidas", "trocas", n)
		}
		if n, err := a.biosStdAutoPass(ctx); err != nil && ctx.Err() == nil {
			a.logger.Warn("padrão da BIOS: a passada automática falhou; tento de novo na próxima", "error", err, "pedidos", n)
		} else if n > 0 {
			a.logger.Info("padrão da BIOS: mudanças automáticas pedidas", "pedidos", n)
		}
	}
}

// biosRotatePass é uma passada. n: as trocas pedidas.
func (a *api) biosRotatePass(ctx context.Context) (n int, err error) {
	if a.escrow == nil || a.jobKey == nil || !a.biosAutoConfig().on() {
		return 0, nil
	}
	r, err := a.biosRotationNow(ctx)
	if err != nil {
		return 0, err
	}
	if err := a.holdBIOSAuto(ctx, store.BIOSAutoPassword, r.Stops); err != nil {
		return 0, err // sem guardar a parada, nada mais sai
	}
	var errs []error
	for _, d := range r.Due {
		if ctx.Err() != nil || len(errs) > 5 {
			break
		}
		if d.Wait != "" || r.Gate.Take(d.Model) != "" {
			continue
		}
		ok, err := a.rotateBIOS(ctx, d)
		if err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", short(d.plan.row.MachineID), err))
		}
		if !ok {
			r.Gate.Release(d.Model)
			continue
		}
		n++
	}
	return n, errors.Join(errs...)
}

// holdBIOSAuto guarda as paradas novas e avisa: a trilha leva ao canal, ao e-mail e ao SIEM.
func (a *api) holdBIOSAuto(ctx context.Context, kind string, stops []biosauto.Stop) error {
	for _, s := range stops {
		ok, err := a.store.HoldBIOSAuto(ctx, kind, s, a.now())
		if err != nil {
			return err
		}
		if ok {
			a.logger.Warn("BIOS: o automático parou", "tipo", kind, "modelo", s.Scope, "motivo", s.Reason)
			a.auditServer(ctx, "bios.auto.parar", biosHoldScope(s.Scope), biosAutoKinds[kind]+": "+s.Reason)
		}
	}
	return nil
}

var biosAutoKinds = map[string]string{store.BIOSAutoPassword: "a troca automática das senhas da BIOS parou", store.BIOSAutoStandard: "o padrão automático da BIOS parou"}

func biosHoldScope(s string) string {
	if s == biosauto.All {
		return "todos os modelos"
	}
	return s
}

// rotateBIOS sorteia, guarda e pede a gravação num computador. false: não foi pedida.
func (a *api) rotateBIOS(ctx context.Context, d biosDue) (bool, error) {
	id, p := d.plan.row.MachineID, d.plan
	if busy, err := a.biosJobOpen(ctx, id); err != nil || busy {
		return false, err // uma mudança de parâmetro a caminho leva a senha de hoje
	}
	var cur biosCurrent
	source := "definição: a BIOS estava sem senha"
	if p.Situation == loteGuard {
		pw, err := biospw.Open(a.escrow.priv, id, p.active.Escrow)
		if err != nil {
			return false, errBIOSEnvelope
		}
		cur.pw, source = []byte(pw), fmt.Sprintf("troca, com a guarda #%d como a de hoje", p.active.ID)
	}
	by := cmp.Or(d.By, biosAutoBy)
	b, _, err := a.prepareBIOS(ctx, id, by)
	if err != nil {
		return false, err
	}
	if b.JobID != 0 || b.EscrowKeyID != a.escrow.id {
		return false, nil
	}
	job, ok, err := a.issueBIOSWrite(ctx, id, b, p.facts, cur, by)
	if err != nil || !ok {
		return false, err
	}
	a.auditServer(ctx, "bios.senha.gravar", id, fmt.Sprintf("guarda #%d, job %d, %s; motivo: %s", b.ID, job, source, d.Why))
	return true, nil
}

// biosJobOpen: há uma mudança da BIOS a caminho deste computador.
func (a *api) biosJobOpen(ctx context.Context, id string) (bool, error) {
	list, err := a.store.Jobs(ctx, id, 200)
	return slices.ContainsFunc(list, func(j store.JobRow) bool {
		return (j.Type == jobs.TypeBIOSSettings || j.Type == jobs.TypeBIOSPassword) && !jobs.Final(j.State)
	}), err
}
