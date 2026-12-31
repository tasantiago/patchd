package api

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"html/template"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/tasantiago/patchd/internal/jobs"
	"github.com/tasantiago/patchd/internal/panel"
	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/store"
	"github.com/tasantiago/patchd/internal/texto"
	"github.com/tasantiago/patchd/internal/uefiboot"
)

// Por onde o parque inicia (docs/bios-inicializacao.md): quem tenta um pen drive ou a rede antes do disco, e pôr o disco primeiro em vários.

const (
	bootFleetURL = "/painel/bios/inicializacao"
	maxBootRows  = 300
	bootAgain    = 30 * 24 * time.Hour // a ordem que voltou não entra de novo no lote antes disso
)

const (
	bootOut     = "fora"
	bootWaiting = "a-caminho"
	bootDisk    = "disco"
	bootUnknown = "sem"
)

var bootStates = []biosVerState{
	{bootOut, "Algo antes do disco", "algo antes do disco", "tenta pen drive, DVD ou rede primeiro", "nivel-atencao"},
	{bootWaiting, "Mudança a caminho", "mudança a caminho", "pedida, sem resposta ainda", ""},
	{bootDisk, "Disco primeiro", "disco primeiro", "nada a fazer", "nivel-ok"},
	{bootUnknown, "Não se sabe", "não se sabe", "modo antigo, ou agente por atualizar", ""},
}

// bootPlan é um computador diante da pergunta "o disco vem primeiro?".
type bootPlan struct {
	ID, Name, Tombo, Building, Place, Room string
	row                                    store.BootFleetRow
	State, Why                             string
	Gate                                   string // precisa, e não dá agora
}

// judgeBoot diz a situação de um computador.
func judgeBoot(r store.BootFleetRow, now time.Time) (state, why, gate string) {
	ok, known := uefiboot.DiskFirst(r.Boot)
	switch {
	case r.LastJob != 0 && !jobs.Final(r.LastState):
		return bootWaiting, fmt.Sprintf("job %d", r.LastJob), ""
	case r.Boot == nil && r.Mode == protocol.FirmwareLegacy:
		return bootUnknown, "modo antigo (legado): a placa não mostra a ordem", ""
	case r.Boot == nil && !r.Able:
		return bootUnknown, "o agente ainda não lê a ordem: atualize-o", ""
	case r.Boot == nil:
		return bootUnknown, "a placa não mostrou a ordem", ""
	case !known:
		return bootUnknown, "a placa não mostra um disco entre as entradas", ""
	case ok:
		return bootDisk, "", ""
	case !r.Able:
		gate = "o agente ainda não sabe mudar a ordem: atualize-o"
	case r.LastState == jobs.StateFailed && r.LastFinished != nil && now.Sub(*r.LastFinished) < stdFailureWindow:
		gate = fmt.Sprintf("a última mudança falhou (job %d): veja o motivo no computador", r.LastJob)
	case r.LastState == jobs.StateDone && r.LastFinished != nil && now.Sub(*r.LastFinished) < bootAgain:
		// O inventário que confere vai antes do resultado: se ainda está fora, a placa ou alguém a mudou de volta. Insistir em lote só suspenderia o BitLocker de novo.
		gate = fmt.Sprintf("já foi mudada (job %d), e a ordem voltou a ser outra: veja no computador", r.LastJob)
	}
	return bootOut, gate, gate
}

// Path resume a ordem: "pen drive → rede → disco interno".
func (p bootPlan) Path() string {
	if p.row.Boot == nil {
		return ""
	}
	var l []string
	for _, e := range p.row.Boot.Entries {
		if k := uefiboot.KindLabel(e.Kind); !e.Off && e.Kind != protocol.BootFirmware && (len(l) == 0 || l[len(l)-1] != k) {
			l = append(l, k)
		}
	}
	if len(l) > 6 {
		l = append(l[:6], "…")
	}
	return strings.Join(l, " → ")
}

// bootFleet lê o parque inteiro, sem os Macs e sem os que estão fora do controle da BIOS.
func (a *api) bootFleet(ctx context.Context) ([]bootPlan, error) {
	rows, err := a.store.BootFleet(ctx, protocol.CapabilityBoot)
	if err != nil {
		return nil, err
	}
	fleet, _, err := a.fleetLocations(ctx)
	if err != nil {
		return nil, err
	}
	open, err := a.store.Exceptions(ctx, store.ExceptionFilter{Kind: store.ExceptionBIOS, Open: true, Limit: 5000})
	if err != nil {
		return nil, err
	}
	exempt := map[string]bool{}
	for _, x := range open {
		exempt[x.MachineID] = true
	}
	now := a.now()
	out := make([]bootPlan, 0, len(fleet))
	for _, e := range fleet {
		r, ok := rows[e.ID]
		if !ok || exempt[e.ID] || biosSkip(store.MachineHardware{Manufacturer: e.Manufacturer, Model: e.Model}) {
			continue
		}
		p := bootPlan{ID: e.ID, Name: cmp.Or(e.Name, short(e.ID)), Tombo: e.Asset.Tombo, Building: e.Loc.Building, Place: placeOrNone(cmp.Or(e.Loc.Building, visitNoPlace)), Room: texto.PlaceName(e.Loc.Room), row: r}
		p.State, p.Why, p.Gate = judgeBoot(r, now)
		out = append(out, p)
	}
	rank := func(s string) int {
		return slices.IndexFunc(bootStates, func(x biosVerState) bool { return x.Key == s })
	}
	slices.SortStableFunc(out, func(x, y bootPlan) int {
		return cmp.Or(cmp.Compare(rank(x.State), rank(y.State)), compareText(x.Name, y.Name), cmp.Compare(x.ID, y.ID))
	})
	return out, nil
}

type bootFleetFilter struct {
	Building string
	Limit    int
}

func parseBootFleet(q url.Values) bootFleetFilter {
	f := bootFleetFilter{Building: loteBuilding(q), Limit: 1}
	if n, err := strconv.Atoi(q.Get("limite")); err == nil && slices.Contains(loteSizes, n) {
		f.Limit = n
	}
	return f
}

func (f bootFleetFilter) pick(plans []bootPlan) (out []bootPlan) {
	for _, p := range plans {
		if p.State == bootOut && p.Gate == "" && (f.Building == "" || p.Building == f.Building) && len(out) < f.Limit {
			out = append(out, p)
		}
	}
	return out
}

// bootDigest: a lista conferida. Muda se entrar ou sair alguém, ou se a ordem de um deles for outra.
func bootDigest(l []bootPlan) string {
	h := sha256.New()
	for _, p := range l {
		h.Write([]byte(p.ID))
		for _, e := range p.row.Boot.Entries {
			h.Write([]byte("\x00" + uefiboot.Ref(e)))
		}
		h.Write([]byte{'\n'})
	}
	return hex.EncodeToString(h.Sum(nil)[:16])
}

// sizeOptions: quantos computadores levar agora, a começar por um.
func sizeOptions(limit int) (out []loteOption) {
	for _, n := range loteSizes {
		label := strconv.Itoa(n) + " computadores"
		if n == 1 {
			label = "1 computador (comece assim)"
		}
		out = append(out, loteOption{Value: strconv.Itoa(n), Label: label, Selected: limit == n})
	}
	return out
}

type bootFleetView struct {
	pageBase
	KPIs                 []renewalKPI
	Total                int
	See, SeeLabel        string
	Rows                 []bootPlan
	More                 int
	NoJobs, Checking     bool
	Can                  int // quantos dá para corrigir agora
	Buildings, Sizes     []loteOption
	Building, Limit      string
	Chosen               []bootPlan
	ChosenN, ChosenMore  int
	Digest               string
	MinReason, MaxReason int
}

// bootFleetPage: GET /painel/bios/inicializacao (ver; predio, limite e conferir, para o lote).
func (a *api) bootFleetPage(w http.ResponseWriter, r *http.Request) {
	plans, err := a.bootFleet(r.Context())
	if a.canceled(r, err) {
		return
	}
	if err != nil {
		a.internalError(w, r, "ler por onde o parque inicia", err)
		return
	}
	q := r.URL.Query()
	f := parseBootFleet(q)
	v := bootFleetView{pageBase: a.base(r, "Inicialização", "bios"), Total: len(plans), See: q.Get("ver"), NoJobs: a.jobKey == nil, Sizes: sizeOptions(f.Limit), Building: f.Building,
		Limit: strconv.Itoa(f.Limit), MinReason: minReasonLength, MaxReason: maxReasonLength}
	if n, err := strconv.Atoi(q.Get("feitas")); err == nil {
		v.Flash = "Mudança pedida para " + count(n, "computador", "computadores") + ". Cada um grava no próximo contato, e vale quando ele reiniciar."
		if sk, _ := strconv.Atoi(q.Get("puladas")); sk > 0 {
			v.Flash += fmt.Sprintf(" %d ficaram de fora: o motivo está no log do servidor.", sk)
		}
	}
	v.Error = biosLoteErrors()[q.Get("erro")]
	count, buildings := map[string]int{}, map[string]bool{}
	for _, p := range plans {
		count[p.State]++
		if p.State == bootOut && p.Gate == "" {
			v.Can++
			if p.Building != "" {
				buildings[p.Building] = true
			}
		}
	}
	if !slices.ContainsFunc(bootStates, func(s biosVerState) bool { return s.Key == v.See }) {
		v.See = bootOut
		if count[bootOut] == 0 { // nada a corrigir: mostra o que falta saber
			v.See = bootUnknown
		}
	}
	for _, s := range bootStates {
		if s.Key == v.See {
			v.SeeLabel = s.Label
		}
		v.KPIs = append(v.KPIs, renewalKPI{Label: s.Label, Sub: s.Sub, Class: s.Class, N: count[s.Key], Href: bootFleetURL + "?ver=" + s.Key, Active: s.Key == v.See})
	}
	for _, p := range plans {
		if p.State != v.See {
			continue
		}
		if len(v.Rows) == maxBootRows {
			v.More++
			continue
		}
		v.Rows = append(v.Rows, p)
	}
	v.Buildings = loteBuildingOptions(buildings, f.Building)
	if v.Admin && q.Get("conferir") == "1" {
		l := f.pick(plans)
		v.Checking, v.ChosenN, v.Digest = true, len(l), bootDigest(l)
		v.Chosen = l[:min(len(l), lotePreviewRows)]
		v.ChosenMore = len(l) - len(v.Chosen)
	}
	a.render(w, r, http.StatusOK, "bios-inicializacao", v)
}

// biosLoteErrors: por que um lote da BIOS não saiu.
func biosLoteErrors() map[string]string {
	return map[string]string{
		"sem-jobs":  "O servidor está sem a chave de jobs (PATCHD_JOB_SIGNING_KEY_FILE): a alteração vai como job assinado.",
		"vazio":     "Nenhum computador entra neste lote. Nada foi pedido.",
		"motivo":    fmt.Sprintf("Informe o motivo (de %d a %d caracteres): o chamado ou a ordem de serviço.", minReasonLength, maxReasonLength),
		"mudou":     "A lista mudou desde a conferência. Confira de novo e repita o pedido.",
		"auditoria": "A trilha de auditoria não gravou: nada foi enviado.",
	}
}

// bootFleetAction: POST /painel/bios/inicializacao: o disco primeiro, nos conferidos.
func (a *api) bootFleetAction(w http.ResponseWriter, r *http.Request, s panel.Session) {
	r.Body = http.MaxBytesReader(w, r.Body, 16<<10)
	if err := r.ParseForm(); err != nil {
		http.Error(w, "formulário inválido", http.StatusBadRequest)
		return
	}
	f := parseBootFleet(r.PostForm)
	back := func(why string) {
		q := url.Values{"erro": {why}, "limite": {strconv.Itoa(f.Limit)}, "conferir": {"1"}}
		if f.Building != "" {
			q.Set("predio", f.Building)
		}
		http.Redirect(w, r, bootFleetURL+"?"+q.Encode()+"#lote", http.StatusSeeOther)
	}
	ctx := r.Context()
	plans, err := a.bootFleet(ctx)
	if err != nil {
		a.internalError(w, r, "ler por onde o parque inicia", err)
		return
	}
	reason := strings.Join(strings.Fields(r.PostFormValue("motivo")), " ")
	chosen := f.pick(plans)
	switch n := len([]rune(reason)); {
	case a.jobKey == nil:
		back("sem-jobs")
		return
	case len(chosen) == 0:
		back("vazio")
		return
	case n < minReasonLength || n > maxReasonLength:
		back("motivo")
		return
	case bootDigest(chosen) != r.PostFormValue("lista"):
		back("mudou")
		return
	}
	if !a.auditLote(r, s, "bios.boot.lote", fmt.Sprintf("%d computador(es): o disco interno primeiro · %s · conferência %s · motivo: %s", len(chosen), loteBuildingText(f.Building), bootDigest(chosen), reason)) {
		back("auditoria")
		return
	}
	done, skipped := 0, 0
	p := jobs.BIOSBootParams{First: protocol.BootDisk}
	for _, c := range chosen {
		want, err := uefiboot.Plan(c.row.Boot, p.Order, p.First)
		var rec jobs.Record
		if err == nil {
			rec, err = a.issueBoot(ctx, c.ID, p, s.Username)
		}
		if err != nil {
			skipped++
			if !errors.Is(err, jobs.ErrMachineUnavailable) {
				a.logger.Warn("ordem de inicialização em lote: computador pulado", "machine_id", c.ID, "error", err, "request_id", RequestID(ctx))
			}
			continue
		}
		done++
		a.audit(r, s, "bios.boot.job", c.ID, fmt.Sprintf("job %d; em lote; motivo: %s; de: %s; para: %s", rec.ID, reason, uefiboot.Names(c.row.Boot.Entries), uefiboot.Names(want)))
	}
	http.Redirect(w, r, bootFleetURL+"?feitas="+strconv.Itoa(done)+"&puladas="+strconv.Itoa(skipped), http.StatusSeeOther)
}

// auditLote grava a trilha de um lote antes de ele sair. Falso: não gravou, e nada pode ser enviado.
func (a *api) auditLote(r *http.Request, s panel.Session, action, detail string) bool {
	ctx := r.Context()
	ev := store.AuditEvent{At: a.now(), Username: s.Username, Source: s.Source, Action: action, Target: "parque", Detail: texto.Clip(detail, 1000), Remote: remoteIP(r), RequestID: RequestID(ctx)}
	actx, cancel := context.WithTimeout(context.WithoutCancel(ctx), auditTimeout)
	defer cancel()
	if err := a.store.RecordAudit(actx, ev); err != nil {
		a.logger.Error("lote da BIOS não enviado: a auditoria não gravou", "acao", action, "error", err, "request_id", ev.RequestID)
		return false
	}
	a.logger.Warn("BIOS: alteração pedida em lote", "acao", action, "username", s.Username, "request_id", ev.RequestID)
	return true
}

func init() {
	template.Must(pages.New("bios-inicializacao").Parse(`{{template "topo" .}}
<h1>Por onde os computadores iniciam</h1>
<p class="muted">Com um pen drive, um DVD ou a rede na frente do disco, o computador tenta por ali toda vez que liga: demora mais, e quem tem um pen drive inicia outro sistema nele. Vale para qualquer marca, e não usa a senha da BIOS.</p>
{{if not .Total}}<p class="vazio"><strong>Nada para mostrar ainda</strong>A lista aparece quando os inventários chegarem. Macs ficam de fora.</p>{{else}}
<ul class="kpis">{{range .KPIs}}<li><a class="kpi{{if .Active}} ativo{{end}}" href="{{.Href}}"><span class="kpi-rot">{{.Label}}</span><span class="kpi-val {{if .N}}{{.Class}}{{else}}v-zero{{end}}">{{.N}}</span><span class="kpi-sub">{{.Sub}}</span></a></li>{{end}}</ul>
{{if and .Admin (or .Can .Checking)}}<div class="card" id="lote"><div class="card-cab"><h2>Pôr o disco interno primeiro</h2><span class="muted">{{.Can}} {{if eq .Can 1}}pode{{else}}podem{{end}} receber agora</span></div>
<form class="lote" method="get" action="/painel/bios/inicializacao#lote"><input type="hidden" name="conferir" value="1"><label>Prédio <select name="predio">{{range .Buildings}}<option value="{{.Value}}"{{if .Selected}} selected{{end}}>{{.Label}}</option>{{end}}</select></label>
<label>Quantos agora <select name="limite">{{range .Sizes}}<option value="{{.Value}}"{{if .Selected}} selected{{end}}>{{.Label}}</option>{{end}}</select></label><button class="sec" type="submit">Conferir</button><span class="muted">Nada é enviado ainda.</span></form>
{{if .Checking}}{{if .Chosen}}<div class="tabela"><table><thead><tr><th>Computador</th><th>Onde</th><th>Hoje tenta, nesta ordem</th></tr></thead><tbody>
{{range .Chosen}}<tr><td><a href="/painel/maquinas/{{.ID}}?aba=bios#boot">{{.Name}}</a></td><td>{{.Place}}</td><td>{{.Path}}</td></tr>{{end}}</tbody></table></div>{{if .ChosenMore}}<p class="muted">E mais {{.ChosenMore}}, na ordem do nome.</p>{{end}}
{{if .NoJobs}}<p class="aviso atencao">O servidor está sem a chave de jobs (PATCHD_JOB_SIGNING_KEY_FILE): a alteração vai como job assinado.</p>{{else}}<form class="lote" method="post" action="/painel/bios/inicializacao" autocomplete="off"><input type="hidden" name="predio" value="{{.Building}}"><input type="hidden" name="limite" value="{{.Limit}}"><input type="hidden" name="lista" value="{{.Digest}}">
<label for="bf-motivo">Motivo</label><input id="bf-motivo" name="motivo" required minlength="{{.MinReason}}" maxlength="{{.MaxReason}}" placeholder="chamado, ordem de serviço..."> <button type="submit">Pôr o disco primeiro em {{.ChosenN}}</button>
<span class="muted">Vale quando cada um reiniciar. Onde há BitLocker, ele fica suspenso até esse reinício: combine o reinício para logo.</span></form>{{end}}
{{else}}<p class="muted">Nenhum computador entra com esse filtro.</p>{{end}}{{end}}</div>{{end}}
<div class="card" id="lista"><div class="card-cab"><h2>{{.SeeLabel}}</h2></div>
{{if .Rows}}<div class="tabela"><table><thead><tr><th>Computador</th><th>Onde</th><th>Tenta, nesta ordem</th></tr></thead><tbody>
{{range .Rows}}<tr><td><a href="/painel/maquinas/{{.ID}}?aba=bios#boot">{{.Name}}</a>{{if .Tombo}}<br><small class="muted">tombo {{.Tombo}}</small>{{end}}</td><td>{{.Place}}{{with .Room}}<br><small class="muted">{{.}}</small>{{end}}</td><td>{{.Path}}{{if and .Path .Why}}<br>{{end}}{{with .Why}}<small class="muted">{{.}}</small>{{end}}</td></tr>{{end}}</tbody></table></div>
{{if .More}}<p class="muted">E mais {{.More}}, na ordem do nome.</p>{{end}}
{{else}}<p class="vazio">Nenhum computador nesta situação.</p>{{end}}</div>
<p class="muted">Para um computador só, a página dele, aba <b>BIOS</b>, muda a ordem inteira ou inicia uma vez pelo pen drive.</p>{{end}}
{{template "fim" .}}`))
}
