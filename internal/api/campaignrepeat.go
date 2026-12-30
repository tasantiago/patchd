package api

import (
	"context"
	"errors"
	"fmt"
	"html/template"
	"log/slog"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/tasantiago/patchd/internal/campaign"
	"github.com/tasantiago/patchd/internal/jobs"
	"github.com/tasantiago/patchd/internal/panel"
	"github.com/tasantiago/patchd/internal/store"
	"github.com/tasantiago/patchd/internal/texto"
	"github.com/tasantiago/patchd/internal/window"
)

// Campanhas que repetem e executar de novo (docs/campanhas-que-repetem.md). Executar de novo abre
// a conferência de sempre, já preenchida com os dados da campanha: nada sai sem ela. A repetição
// cria, na data, uma campanha com os dados da última execução e os equipamentos do dia.

// repeatHour: a hora sugerida para a repetição.
const repeatHour = "08:00"

// runsShown: quantas execuções a página da campanha mostra.
const runsShown = 24

// repeatForm: os campos da repetição, no formulário da campanha nova e na página da campanha.
type repeatForm struct {
	Kind       string // "", ou os ritmos de campaign
	Days       []dayOpt
	MonthDay   int
	MonthDays  []int
	PatchDays  int
	PatchOpts  []int
	Hour, TZ   string
	All, Later bool // incluir os prédios novos; não executar agora
	New        bool // no formulário da campanha nova (com o "não repetir" e a primeira execução)
}

func (f repeatForm) with(tz string, isNew bool) repeatForm {
	f.TZ, f.New = tz, isNew
	if f.Hour == "" {
		f.Hour, f.MonthDay, f.PatchDays = repeatHour, 1, 3
	}
	if len(f.Days) == 0 {
		f.Days = repeatDays(1) // segunda-feira
	}
	f.MonthDays, f.PatchOpts = nil, nil
	for d := 1; d <= campaign.MaxRepeatDay; d++ {
		f.MonthDays = append(f.MonthDays, d)
	}
	for d := 0; d <= campaign.MaxPatchDays; d++ {
		f.PatchOpts = append(f.PatchOpts, d)
	}
	return f
}

func repeatDays(days window.Days) []dayOpt {
	out := make([]dayOpt, len(dayValues))
	for i, d := range dayValues {
		out[i] = dayOpt{Value: d.Value, Label: d.Label, Checked: days&(1<<i) != 0}
	}
	return out
}

// repeatFormOf: a repetição ligada, para mudar.
func repeatFormOf(r campaign.Repeat) repeatForm {
	f := repeatForm{Kind: r.Kind, Hour: fmt.Sprintf("%02d:%02d", int(r.Start/time.Hour), int(r.Start%time.Hour/time.Minute)),
		All: r.AllBuildings, MonthDay: 1, PatchDays: 3}
	switch r.Kind {
	case campaign.RepeatWeekly:
		f.Days = repeatDays(r.Days)
	case campaign.RepeatMonthly:
		f.MonthDay = r.Day
	case campaign.RepeatPatch:
		f.PatchDays = r.Day
	}
	return f
}

// parseRepeat lê a repetição do formulário. nil: não repete. A mensagem é para a tela.
func parseRepeat(form url.Values, loc *time.Location) (repeatForm, *campaign.Repeat, string) {
	f := repeatForm{Kind: form.Get("repetir"), Hour: strings.TrimSpace(form.Get("repetir_hora")), All: form.Get("repetir_todos") == "1", Later: form.Get("repetir_depois") == "1"}
	f.MonthDay, _ = strconv.Atoi(form.Get("repetir_mes"))
	f.PatchDays, _ = strconv.Atoi(form.Get("repetir_patch"))
	var days window.Days
	for _, v := range form["repetir_dia"] {
		for i, d := range dayValues {
			if d.Value == v {
				days |= 1 << i
			}
		}
	}
	f.Days = repeatDays(days)
	if f.Kind == "" {
		f.Later = false
		return f, nil, ""
	}
	r := campaign.Repeat{Kind: f.Kind, Location: loc, AllBuildings: f.All}
	switch f.Kind {
	case campaign.RepeatWeekly:
		r.Days = days
		if days == 0 {
			return f, nil, "Repetir toda semana: marque ao menos um dia."
		}
	case campaign.RepeatMonthly:
		r.Day = f.MonthDay
	case campaign.RepeatPatch:
		r.Day = f.PatchDays
	default:
		return f, nil, "Escolha da lista de quanto em quanto tempo a campanha repete."
	}
	start, err := window.ParseStart(f.Hour)
	if err != nil {
		return f, nil, "Repetir: a hora em HH:MM."
	}
	r.Start = start
	if err := r.Validate(); err != nil {
		return f, nil, "Repetir: " + err.Error() + "."
	}
	return f, &r, ""
}

// Hidden: a repetição nos campos escondidos da conferência.
func (f repeatForm) Hidden() []optView {
	if f.Kind == "" {
		return nil
	}
	out := []optView{{Value: "repetir", Label: f.Kind}, {Value: "repetir_hora", Label: f.Hour},
		{Value: "repetir_mes", Label: strconv.Itoa(f.MonthDay)}, {Value: "repetir_patch", Label: strconv.Itoa(f.PatchDays)}}
	for _, d := range f.Days {
		if d.Checked {
			out = append(out, optView{Value: "repetir_dia", Label: d.Value})
		}
	}
	if f.All {
		out = append(out, optView{Value: "repetir_todos", Label: "1"})
	}
	if f.Later {
		out = append(out, optView{Value: "repetir_depois", Label: "1"})
	}
	return out
}

// --- Na data marcada ------------------------------------------------------------------

// RunRepeats cria as execuções que chegaram na hora. Roda no laço das campanhas, sob a trava dele.
func RunRepeats(ctx context.Context, st Store, logger *slog.Logger, now time.Time) error {
	if logger == nil {
		logger = slog.New(slog.DiscardHandler)
	}
	list, err := st.CampaignRepeats(ctx)
	if err != nil {
		return err
	}
	a := &api{store: st, logger: logger, now: func() time.Time { return now }}
	var o *deployOverview
	var errs []error
	for _, r := range list {
		if r.NextAt.After(now) {
			break // a lista vem pela data
		}
		if o == nil {
			if o, err = a.deployOverview(ctx); err != nil {
				return errors.Join(append(errs, err)...)
			}
		}
		if err := a.runRepeat(ctx, o, r, now); err != nil {
			errs = append(errs, fmt.Errorf("repetição da campanha %d: %w", r.OriginID, err))
		}
	}
	return errors.Join(errs...)
}

// runRepeat cria a execução de r, ou diz por que ela não saiu.
func (a *api) runRepeat(ctx context.Context, o *deployOverview, r campaign.Repeat, now time.Time) error {
	next := r.Next(now)
	last, ok, err := a.store.LatestRun(ctx, r.OriginID)
	if err != nil {
		return err
	}
	if !ok || next.IsZero() {
		_, err := a.store.StopCampaignRepeat(ctx, r.OriginID)
		a.logger.Warn("repetição sem nenhuma campanha: desligada", "origem", r.OriginID)
		return err
	}
	skip := func(why string) error {
		ok, err := a.store.SkipCampaignRepeat(ctx, r.OriginID, r.NextAt, next, now, why)
		if ok {
			a.logger.Warn("a campanha que repete não executou", "origem", r.OriginID, "motivo", why)
			a.record(ctx, store.AuditEvent{At: now, Username: "patchd", Source: "automático", Action: "campanha.repeticao.pulada",
				Target: fmt.Sprintf("campanha %d", last.ID), Detail: last.Name + " · " + why})
		}
		return err
	}
	late := now.Sub(r.NextAt) > campaign.RepeatGrace
	switch {
	case last.PausedByPerson():
		return skip(fmt.Sprintf("a execução anterior (nº %d) está %s: retome ou cancele", last.ID, last.Detail))
	case last.State == campaign.StateRunning && late:
		return skip(fmt.Sprintf("a execução anterior (nº %d) ainda estava em andamento %d horas depois da hora marcada", last.ID, int(campaign.RepeatGrace/time.Hour)))
	case last.State == campaign.StateRunning:
		return nil // espera ela terminar
	case late:
		return skip("o servidor estava fora do ar na hora marcada")
	}
	sel := last.Scope.Selection()
	if r.AllBuildings {
		sel.Buildings = slices.Clone(sel.Buildings)
		for _, b := range o.Buildings {
			if b.Machines > 0 && !slices.ContainsFunc(sel.Buildings, func(x campaign.ScopeBuilding) bool { return x.ID == b.ID }) {
				sel.Buildings = append(sel.Buildings, campaign.ScopeBuilding{ID: b.ID, Name: b.Name})
			}
		}
	}
	sc, targets, problem := planScope(o, sel)
	if problem == "" && last.UseWindow {
		problem = windowProblem(o, targets)
	}
	if problem != "" {
		return skip(problem)
	}
	c := last.Again()
	c.Scope, c.CreatedBy = &sc, repeatBy+r.SetBy
	if err := c.Validate(); err != nil {
		return skip("os dados da campanha não valem mais: " + err.Error())
	}
	if last.State == campaign.StatePaused {
		// O servidor a pausou ao ver uma falha, e ninguém a retomou: a nova refaz a conta de cada
		// computador, e começa de novo pelo piloto.
		if _, err := campaign.Change(ctx, a.store, last, campaign.OpReplace, "repetição"); errors.Is(err, campaign.ErrChanged) {
			return nil
		} else if err != nil {
			return err
		}
	}
	id, ok, err := a.store.CreateRepeatedCampaign(ctx, c, targets, r.NextAt, next)
	if err != nil || !ok {
		return err
	}
	a.logger.Info("campanha criada pela repetição", "campaign_id", id, "anterior", last.ID, "tipo", c.Type, "alvos", len(targets), "proxima", next)
	a.record(ctx, store.AuditEvent{At: now, Username: "patchd", Source: "automático", Action: "campanha.repeticao.criar", Target: fmt.Sprintf("campanha %d", id),
		Detail: texto.Clip(fmt.Sprintf("%s · %s · %d equipamento(s) · depois da %d · %s, por %s", c.Name, typeLabel(c.Type), len(targets), last.ID, r.String(), r.SetBy), 2000)})
	if _, err := a.store.ArchiveCampaigns(ctx, []int64{last.ID}, true, now); err != nil {
		return fmt.Errorf("arquivar a anterior: %w", err)
	}
	return nil
}

// --- No painel -------------------------------------------------------------------------

// campaignValues: a campanha como o formulário a mandaria, para a conferência de "executar de
// novo". gone: os prédios e andares da escolha que hoje não têm equipamento.
func (a *api) campaignValues(ctx context.Context, o *deployOverview, c campaign.Campaign) (v url.Values, gone []string, problem string, err error) {
	hours := func(d time.Duration) string { return strconv.Itoa(int(d / time.Hour)) }
	minutes := func(d time.Duration) string { return strconv.Itoa(int(d / time.Minute)) }
	v = url.Values{"origem": {strconv.FormatInt(c.ID, 10)}, "nome": {c.Name}, "tipo": {c.Type}, "fontes": {strings.Join(c.Sources, ", ")},
		"observacao": {hours(c.Observe)}, "prazo": {hours(c.TTL)}, "aviso": {minutes(c.RebootDelay)}, "fechar": {minutes(c.CloseDelay)},
		"reenvios": {strconv.Itoa(c.AutoResend)}, "quando": {"prazo"}, "hora": {"02:00"}, "duracao": {"180"}}
	if c.TTL < time.Hour {
		v.Set("prazo", "24")
	}
	if c.RebootDelay == 0 {
		v.Set("aviso", "15")
	}
	if c.UseWindow {
		v.Set("quando", "janela")
	}
	if d := c.Daily; d != nil {
		v.Set("quando", "horario")
		v.Set("hora", fmt.Sprintf("%02d:%02d", int(d.Start/time.Hour), int(d.Start%time.Hour/time.Minute)))
		v.Set("duracao", minutes(d.Duration))
	}
	if c.MicrosoftFallback {
		v.Set("microsoft", "1")
	}
	if c.Wake {
		v.Set("ligar", "1")
	}
	switch c.Type {
	case jobs.TypeThirdParty:
		v.Set("programa", c.App+" "+c.Version)
	case jobs.TypeInstall:
		v.Set("programa_linux", c.App)
	case jobs.TypeUninstall:
		list, _, _, err := a.fleetPrograms(ctx)
		if err != nil {
			return nil, nil, "", err
		}
		so := c.Remove.OS
		if so == "" {
			so = "windows"
		}
		i := slices.IndexFunc(list, func(p fleetProgram) bool {
			return p.OS == so && p.Publisher == c.Remove.Publisher && slices.ContainsFunc(p.Names, func(n string) bool { return slices.Contains(c.Remove.Names, n) })
		})
		if i < 0 {
			return nil, nil, "sem-programa", nil
		}
		v.Set("remover_so", so)
		v.Set("remover_nome", list[i].Key)
		v.Set("remover_fab", list[i].Publisher)
		for ver := range list[i].Versions {
			if len(c.Remove.Versions) == 0 || slices.Contains(c.Remove.Versions, ver) {
				v.Add("versao", ver)
			}
		}
		slices.Sort(v["versao"])
		if len(v["versao"]) == 0 {
			return nil, nil, "sem-programa", nil
		}
	}
	for _, b := range c.Scope.Buildings {
		if _, ok := o.building(b.ID); ok {
			v.Add("predio", strconv.FormatInt(b.ID, 10))
		} else {
			gone = append(gone, texto.PlaceName(b.Name))
		}
	}
	for _, f := range c.Scope.Floors {
		b, ok := o.building(f.BuildingID)
		if ok {
			_, ok = b.floor(f.Key)
		}
		if ok {
			v.Add("andar", floorValue(f.BuildingID, f.Key))
		} else {
			gone = append(gone, texto.PlaceName(f.Building)+", "+f.Label)
		}
	}
	if c.Scope.Unlocated {
		v.Set("sem_local", "1")
		v.Set("sem_local_ok", "1")
	}
	if p := c.Scope.Pilot; p != nil {
		v.Set("piloto", p.Kind)
		v.Set("piloto_predio", strconv.FormatInt(p.BuildingID, 10))
		if p.Kind == campaign.PilotFloor {
			v.Set("piloto_andar", floorValue(p.BuildingID, p.FloorKey))
		}
	}
	return v, gone, "", nil
}

type goneKey struct{}

// campaignAgainAction: POST /painel/campanhas/{id}/de-novo. A conferência da campanha nova, com os
// dados desta. Nada é criado aqui.
func (a *api) campaignAgainAction(w http.ResponseWriter, r *http.Request, s panel.Session, c campaign.Campaign) {
	back := fmt.Sprintf("/painel/campanhas/%d", c.ID)
	if !c.Located() || !c.Finished() {
		http.Redirect(w, r, back+"?erro=estado", http.StatusSeeOther)
		return
	}
	o, err := a.deployOverview(r.Context())
	if err != nil {
		a.internalError(w, r, "listar os prédios", err)
		return
	}
	v, gone, problem, err := a.campaignValues(r.Context(), o, c)
	if err != nil {
		a.internalError(w, r, "ler os dados da campanha", err)
		return
	}
	if problem != "" {
		http.Redirect(w, r, back+"?erro="+problem, http.StatusSeeOther)
		return
	}
	n := r.Clone(context.WithValue(r.Context(), goneKey{}, gone))
	n.PostForm, n.Form = v, v
	a.newCampaignAction(w, n, s)
}

// campaignOrigin lê de qual campanha o formulário veio, e devolve o conjunto dela (0: de nenhuma)
// com a repetição que ele já tem.
func (a *api) campaignOrigin(ctx context.Context, form url.Values) (int64, *campaign.Repeat, error) {
	id, err := strconv.ParseInt(form.Get("origem"), 10, 64)
	if err != nil || id <= 0 {
		return 0, nil, nil
	}
	c, ok, err := a.store.Campaign(ctx, id)
	if err != nil || !ok || !c.Located() {
		return 0, nil, err
	}
	rep, on, err := a.store.CampaignRepeat(ctx, c.Origin())
	if err != nil || !on {
		return c.Origin(), nil, err
	}
	return c.Origin(), &rep, nil
}

// setRepeat liga a repetição do conjunto origin e registra quem ligou.
func (a *api) setRepeat(ctx context.Context, who actor, rep campaign.Repeat, origin, id int64) error {
	now := a.now()
	rep.OriginID, rep.SetBy, rep.SetAt, rep.NextAt = origin, who.Name, now, rep.Next(now)
	if err := a.store.SetCampaignRepeat(ctx, rep); err != nil {
		return err
	}
	what := rep.String()
	if rep.AllBuildings {
		what += ", com os prédios novos"
	}
	a.logger.Info("repetição da campanha ligada", "campaign_id", id, "origem", origin, "ritmo", what, "proxima", rep.NextAt, "username", who.Name, "request_id", RequestID(ctx))
	who.audit("campanha.repetir", fmt.Sprintf("campanha %d", id), what+" · próxima: "+a.stamp(rep.NextAt))
	return nil
}

// repeatBy começa o "criada por" da execução que nasceu sozinha; depois dele vem quem ligou a repetição.
const repeatBy = "repetição · "

// campaignOwner: a conta de quem criou a campanha, ou de quem ligou a repetição que a criou.
func campaignOwner(c campaign.Campaign) string { return strings.TrimPrefix(c.CreatedBy, repeatBy) }

// stopRepeat desliga a repetição do conjunto de c. false: ele já não repetia.
func (a *api) stopRepeat(ctx context.Context, who actor, c campaign.Campaign) (bool, error) {
	ok, err := a.store.StopCampaignRepeat(ctx, c.Origin())
	if err != nil || !ok {
		return false, err
	}
	who.audit("campanha.repetir.parar", fmt.Sprintf("campanha %d", c.ID), c.Name)
	return true, nil
}

// campaignRepeatAction: POST /painel/campanhas/{id}/repetir e /parar-repeticao.
func (a *api) campaignRepeatAction(w http.ResponseWriter, r *http.Request, s panel.Session, c campaign.Campaign, stop bool) {
	back := fmt.Sprintf("/painel/campanhas/%d", c.ID)
	if !c.Located() {
		http.Redirect(w, r, back+"?erro=estado", http.StatusSeeOther)
		return
	}
	if stop {
		if _, err := a.stopRepeat(r.Context(), a.panelActor(r, s), c); err != nil {
			a.internalError(w, r, "parar a repetição", err)
			return
		}
		http.Redirect(w, r, back+"?feito=parar-repeticao#repetir", http.StatusSeeOther)
		return
	}
	_ = r.ParseForm()
	_, rep, problem := parseRepeat(r.PostForm, a.panelLocation())
	if problem != "" || rep == nil {
		http.Redirect(w, r, back+"?erro=repeticao#repetir", http.StatusSeeOther)
		return
	}
	if err := a.setRepeat(r.Context(), a.panelActor(r, s), *rep, c.Origin(), c.ID); err != nil {
		a.internalError(w, r, "gravar a repetição", err)
		return
	}
	http.Redirect(w, r, back+"?feito=repetir#repetir", http.StatusSeeOther)
}

// repeatView: o cartão "Repetir" da página da campanha.
type repeatView struct {
	ID                     int64
	On                     bool
	What, Next, By         string
	Waiting                bool   // chegou a hora, e a anterior ainda anda
	All                    bool   // leva os prédios novos
	Note                   string // por que a última não saiu
	Latest                 int64  // a execução mais nova, de onde sai a próxima
	Form                   repeatForm
	Runs                   []execRow
	CanEdit, CanAgain, Old bool // Old: esta não é a mais nova
}

type execRow struct {
	ID                           int64
	Created, State, Label, By    string
	Machines, Jobs, Done, Failed int
	This, Archived               bool
}

// runLabel: o estado para a tela; a que só guarda os dados da repetição não executou.
func runLabel(state, detail string) string {
	if campaign.IsStored(state, detail) {
		return "guardada para repetir"
	}
	return campaignLabel(state)
}

func (a *api) campaignRepeatView(ctx context.Context, c campaign.Campaign, admin bool) (*repeatView, error) {
	rep, on, err := a.store.CampaignRepeat(ctx, c.Origin())
	if err != nil {
		return nil, err
	}
	runs, err := a.store.CampaignRuns(ctx, c.Origin(), runsShown)
	if err != nil {
		return nil, err
	}
	v := &repeatView{ID: c.ID, On: on, CanEdit: admin && a.jobKey != nil, CanAgain: admin && a.jobKey != nil && c.Finished()}
	if on {
		v.What, v.Next, v.By, v.All, v.Form = rep.String(), a.stamp(rep.NextAt), rep.SetBy, rep.AllBuildings, repeatFormOf(rep)
		v.Waiting = !rep.NextAt.After(a.now())
		if rep.NoteAt != nil {
			v.Note = a.stamp(*rep.NoteAt) + ": " + rep.Note
		}
	} else {
		v.Form.Kind = campaign.RepeatWeekly
	}
	v.Form = v.Form.with(a.panelLocation().String(), false)
	for i, x := range runs {
		if i == 0 {
			v.Latest, v.Old = x.ID, x.ID != c.ID
		}
		v.Runs = append(v.Runs, execRow{ID: x.ID, Created: a.stamp(x.CreatedAt), State: x.State, Label: runLabel(x.State, x.Detail), By: x.CreatedBy,
			Machines: x.Machines, Jobs: x.Jobs, Done: x.Done, Failed: x.Failed, This: x.ID == c.ID, Archived: x.Archived})
	}
	if !v.CanEdit && !on && len(runs) < 2 {
		return nil, nil // nada a dizer a quem só lê
	}
	return v, nil
}

// repeatRow: uma campanha que repete, na lista.
type repeatRow struct {
	ID                                   int64
	Name, What, Next, Note, State, Label string
	Waiting                              bool
}

func (a *api) repeatRows(ctx context.Context) ([]repeatRow, error) {
	list, err := a.store.CampaignRepeats(ctx)
	if err != nil {
		return nil, err
	}
	var out []repeatRow
	for _, r := range list {
		c, ok, err := a.store.LatestRun(ctx, r.OriginID)
		if err != nil {
			return nil, err
		}
		if ok {
			out = append(out, repeatRow{ID: c.ID, Name: c.Name, What: r.String(), Next: a.stamp(r.NextAt), Note: r.Note, State: c.State,
				Label: runLabel(c.State, c.Detail), Waiting: !r.NextAt.After(a.now())})
		}
	}
	return out, nil
}

var _ = template.Must(pages.New("campanha-repetir").Parse(`<fieldset class="campo repetir"><legend>{{if .New}}Repetir{{else}}De quanto em quanto tempo{{end}}</legend>
{{if .New}}<label class="opcao"><input type="radio" name="repetir" value="" {{if not .Kind}}checked{{end}}><span><b>Não repetir</b><small>dá para executar de novo, ou ligar a repetição, depois, na página da campanha</small></span></label>{{end}}
<label class="opcao"><input type="radio" name="repetir" value="semana" {{if eq .Kind "semana"}}checked{{end}}><span><b>Toda semana</b><small>nos dias marcados</small></span></label>
<label class="opcao"><input type="radio" name="repetir" value="mes" {{if eq .Kind "mes"}}checked{{end}}><span><b>Todo mês</b><small>num dia do mês</small></span></label>
<label class="opcao"><input type="radio" name="repetir" value="patch" {{if eq .Kind "patch"}}checked{{end}}><span><b>Todo mês, depois das atualizações da Microsoft</b><small>elas saem na segunda terça-feira do mês</small></span></label>
<div class="rep-semana deploy-dias" role="group" aria-label="dias da semana">{{range .Days}}<label><input type="checkbox" name="repetir_dia" value="{{.Value}}" {{if .Checked}}checked{{end}}> {{.Label}}</label>{{end}}</div>
<div class="rep-mes"><label>No dia <select name="repetir_mes">{{range .MonthDays}}<option value="{{.}}" {{if eq . $.MonthDay}}selected{{end}}>{{.}}</option>{{end}}</select></label></div>
<div class="rep-patch"><label>Quantos dias depois da segunda terça-feira <select name="repetir_patch">{{range .PatchOpts}}<option value="{{.}}" {{if eq . $.PatchDays}}selected{{end}}>{{if eq . 0}}no mesmo dia{{else}}{{.}}{{end}}</option>{{end}}</select></label></div>
<div class="rep-hora"><label>Às <input type="time" name="repetir_hora" value="{{.Hour}}" required></label> <small class="muted">fuso {{.TZ}}. É quando a nova execução é criada; cada computador recebe na hora escolhida em Quando</small></div>
<label class="rep-hora"><input type="checkbox" name="repetir_todos" value="1" {{if .All}}checked{{end}}> Levar também os prédios que ainda não estão no escopo, com os equipamentos que tiverem no dia</label>
{{if .New}}<label class="rep-hora"><input type="checkbox" name="repetir_depois" value="1" {{if .Later}}checked{{end}}> Não executar agora: a primeira execução sai na data</label>{{end}}
</fieldset>`))

var _ = template.Must(pages.New("campanha-repeticao").Parse(`{{with .Repeat}}<div class="card" id="repetir"><div class="card-cab"><h2>Executar de novo e repetir</h2>{{if .On}}<span class="muted">repete</span>{{end}}</div>
{{if .On}}<dl class="dados"><dt>Repete</dt><dd>{{.What}}{{if .All}}, com os prédios novos{{end}}</dd>
<dt>Próxima execução</dt><dd>{{if .Waiting}}esperando a anterior terminar (era para {{.Next}}){{else}}{{.Next}}{{end}}</dd>
<dt>Quem ligou</dt><dd>{{.By}}</dd></dl>
{{if .Note}}<p class="aviso atencao"><strong>A última não executou.</strong> {{.Note}}</p>{{end}}
{{if .Old}}<p class="muted">As próximas levam os dados da execução mais nova, a <a href="/painel/campanhas/{{.Latest}}">nº {{.Latest}}</a>.</p>{{end}}{{end}}
{{if .CanAgain}}<div class="lote"><form method="post" action="/painel/campanhas/{{.ID}}/de-novo"><button type="submit">Executar de novo</button></form> <span class="muted">Abre a conferência com os mesmos dados e os equipamentos de hoje; dá para corrigir antes de criar.</span></div>{{end}}
{{if .CanEdit}}{{if .On}}<div class="lote"><form method="post" action="/painel/campanhas/{{.ID}}/parar-repeticao"><button class="sec" type="submit">Parar de repetir</button></form> <span class="muted">A execução em andamento segue.</span></div>{{end}}
<details><summary>{{if .On}}Mudar a repetição{{else}}Repetir esta campanha{{end}}</summary>
<form class="campanha" method="post" action="/painel/campanhas/{{.ID}}/repetir">{{template "campanha-repetir" .Form}}
<p class="muted">Em cada data nasce uma execução com os mesmos dados e os equipamentos que estiverem no escopo no dia. Se a anterior ainda estiver em andamento, a nova espera até 6 horas; se alguém a pausou, a nova não sai, e o canal avisa.</p>
<div class="acoes"><button type="submit">{{if .On}}Salvar{{else}}Repetir{{end}}</button></div></form></details>{{end}}
{{if or .On (gt (len .Runs) 1)}}<h3>Execuções</h3><div class="tabela"><table><thead><tr><th>Campanha</th><th>Criada</th><th>Estado</th><th>Equipamentos</th><th>Jobs</th><th>Deram certo</th><th>Falharam</th><th>Por</th></tr></thead>
<tbody>{{range .Runs}}<tr><td class="num">{{if .This}}<b>{{.ID}}</b> (esta){{else}}<a href="/painel/campanhas/{{.ID}}">{{.ID}}</a>{{end}}</td><td class="nowrap">{{.Created}}</td><td><span class="job {{.State}}">{{.Label}}</span></td><td class="num">{{.Machines}}</td><td class="num">{{.Jobs}}</td><td class="num">{{.Done}}</td><td class="num">{{.Failed}}</td><td>{{.By}}</td></tr>{{end}}</tbody></table></div>{{end}}
</div>{{end}}`))

var _ = template.Must(pages.New("campanhas-que-repetem").Parse(`{{if .Repeats}}<div class="card" id="repetem"><div class="card-cab"><h2>Campanhas que repetem</h2><span class="muted">{{len .Repeats}}</span></div><div class="tabela"><table>
<thead><tr><th>Nome</th><th>Repete</th><th>Próxima execução</th><th>Última</th></tr></thead>
<tbody>{{range .Repeats}}<tr><td><a href="/painel/campanhas/{{.ID}}#repetir">{{.Name}}</a>{{if .Note}}<br><small class="muted">A última não executou: {{.Note}}</small>{{end}}</td><td>{{.What}}</td><td class="nowrap">{{if .Waiting}}esperando a anterior{{else}}{{.Next}}{{end}}</td><td><a href="/painel/campanhas/{{.ID}}">nº {{.ID}}</a> <span class="job {{.State}}">{{.Label}}</span></td></tr>{{end}}</tbody></table></div></div>{{end}}`))

// confirmRepeat: o que a conferência diz da repetição e do "executar de novo".
func (a *api) confirmRepeat(v *campaignConfirmView, p campaignPlan, gone []string) {
	c, f, repeating := p.C, p.Form, p.Repeating
	if len(gone) > 0 {
		v.Warnings = append(v.Warnings, "Ficaram fora do escopo, por não terem equipamentos hoje: "+texto.Clip(strings.Join(gone, "; "), 1500)+".")
	}
	if rep := f.repeat; rep != nil {
		v.RepeatL = rep.String() + "; a próxima em " + a.stamp(rep.Next(a.now()))
		if rep.AllBuildings {
			v.RepeatL += "; com os prédios novos"
		}
		switch c.Type {
		case jobs.TypeUpdate, jobs.TypeWinUpdate:
			v.Warnings = append(v.Warnings, "A repetição leva sempre estas mesmas atualizações. Para levar, a cada vez, o que tiver sido aprovado até o dia, escolha o tipo \"Todas as atualizações do sistema\".")
		case jobs.TypeThirdParty:
			v.Warnings = append(v.Warnings, "A repetição leva sempre esta mesma versão. Para levar, a cada vez, a versão aprovada mais nova, escolha o tipo \"Todos os programas de terceiros aprovados\".")
		}
		if c.Scope.Pilot != nil {
			v.Warnings = append(v.Warnings, "Cada execução começa pelo piloto. Se nesse dia nenhum computador do piloto precisar de nada, a campanha pausa e espera alguém, porque não há prova de que deu certo.")
		}
	}
	if repeating != nil {
		what := "Esta campanha repete " + repeating.String() + "."
		if f.repeat != nil {
			what += " A repetição escolhida aqui fica no lugar dessa."
		}
		v.Warnings = append(v.Warnings, what+" As próximas execuções levam os dados desta: o que for corrigido aqui vale para elas também.")
	}
}
