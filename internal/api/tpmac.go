package api

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"html/template"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/tasantiago/patchd/internal/delivery"
	"github.com/tasantiago/patchd/internal/jobs"
	"github.com/tasantiago/patchd/internal/panel"
	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/store"
	"github.com/tasantiago/patchd/internal/thirdparty"
	"github.com/tasantiago/patchd/internal/tpinstall"
)

// Programas dos Macs (docs/macos.md): o que os Macs têm e o patchd sabe atualizar pelo Installomator. Não há instalador guardado, porque
// cada Mac baixa do fabricante: o que se aprova é a partir de que versão ele conta como em dia. A aprovação dos Macs é à parte da do
// Windows (tpinstall.MacApproval).

const (
	macProgramsPath = "/painel/macs/programas"
	// macProgramTTL: o pedido alcança o notebook que só volta na segunda-feira.
	macProgramTTL = jobs.MaxTTL
)

// macRules: os programas que os Macs instalam pelo Installomator, por identificador.
func (a *api) macRules() map[string]thirdparty.App {
	out := map[string]thirdparty.App{}
	if a.tpManifest == nil {
		return out
	}
	for _, r := range a.tpManifest.For("macos") {
		if r.Install != nil && r.Install.Installomator != "" {
			out[r.ID] = r
		}
	}
	return out
}

// macVersions: a versão a alcançar em cada programa dos Macs (targets), a do fabricante (refs) e as aprovações.
func (a *api) macVersions(ctx context.Context) (targets, refs map[string]string, approvals []store.ThirdPartyApproval, err error) {
	if approvals, err = a.store.ThirdPartyApprovals(ctx); err != nil {
		return nil, nil, nil, err
	}
	list, err := a.store.ThirdPartyVersions(ctx)
	if err != nil {
		return nil, nil, nil, err
	}
	refs = map[string]string{}
	for _, r := range list {
		if r.OS == "macos" && tpVersionReadable(r.Version) {
			refs[r.App] = r.Version
		}
	}
	return tpinstall.MacTargets(approvals, list), refs, approvals, nil
}

func (a *api) macTargets(ctx context.Context) (map[string]string, error) {
	targets, _, _, err := a.macVersions(ctx)
	return targets, err
}

// macProgram é um programa que algum Mac tem.
type macProgram struct {
	ID, Name, Label   string
	Reference, Target string // a do fabricante e a que se quer alcançar; "" sem ela
	Approved          string // a aprovada mais nova: maior que o alvo quando o fabricante ainda não a publicou para o Mac
	By, At, Note      string // de quem é a aprovação
	Own               bool   // a aprovação é só dos Macs: revoga-se aqui
	Delivering        bool   // ela vai sozinha a cada Mac que precisa (delivery.go)
	Held              string // e parou, porque muitos não conseguiram
	Macs, Current     int
	Update            []string // os Macs abaixo da aprovada
	Behind            int      // os que a versão do fabricante atualizaria
	Stuck             int      // cópia repetida, na pasta da pessoa ou sem versão: o Installomator não resolve
}

// Waiting: aprovar a versão do fabricante atualizaria algum Mac.
func (p macProgram) Waiting() bool { return p.Behind > len(p.Update) }

// Sel e RevokeSel: o programa e a versão que a tela mostrou, para os formulários.
func (p macProgram) Sel() string       { return tpSel(p.ID, p.Reference) }
func (p macProgram) RevokeSel() string { return tpSel(p.ID, p.Approved) }

// Href: o programa na página dos Macs.
func (p macProgram) Href() string { return macProgramsPath + "#" + p.ID }

// macPrograms lê os programas dos Macs do parque, os que pedem alguém primeiro.
func (a *api) macPrograms(ctx context.Context) ([]macProgram, error) {
	rules := a.macRules()
	if a.compliance == nil || len(rules) == 0 {
		return nil, nil
	}
	list, err := a.complianceItems(ctx)
	if err != nil {
		return nil, fmt.Errorf("avaliar o parque: %w", err)
	}
	targets, refs, approvals, err := a.macVersions(ctx)
	if err != nil {
		return nil, fmt.Errorf("ler as versões: %w", err)
	}
	manifest := a.tpManifest.Get()
	by := map[string]*macProgram{}
	for _, m := range list {
		if !macOSName(m.OS) {
			continue
		}
		for _, d := range tpinstall.PlanMacItems(m.ThirdParty, manifest, func(app string) string { return refs[app] }) {
			p := by[d.App.ID]
			if p == nil {
				p = &macProgram{ID: d.App.ID, Name: d.App.Name, Label: d.App.Install.Installomator, Reference: refs[d.App.ID], Target: targets[d.App.ID]}
				by[d.App.ID] = p
			}
			p.Macs++
			if d.State == tpinstall.StateUpdate {
				p.Behind++
			}
		}
		for _, d := range tpinstall.PlanMacItems(m.ThirdParty, manifest, func(app string) string { return targets[app] }) {
			switch p := by[d.App.ID]; d.State {
			case tpinstall.StateUpdate:
				p.Update = append(p.Update, m.MachineID)
			case tpinstall.StateCurrent:
				p.Current++
			case tpinstall.StateNoPackage: // sem aprovação
			default:
				p.Stuck++
			}
		}
	}
	out := make([]macProgram, 0, len(by))
	for _, p := range by {
		for _, ap := range approvals {
			app, own := tpinstall.MacOnly(ap.AppID)
			if app == p.ID && (p.Approved == "" || compareTPVersion(ap.Version, p.Approved) > 0) {
				p.Approved, p.By, p.At, p.Note, p.Own, p.Delivering = ap.Version, ap.ApprovedBy, a.stamp(ap.ApprovedAt), ap.Note, own, ap.DeliverSince != nil
			}
		}
		out = append(out, *p)
	}
	slices.SortFunc(out, func(x, y macProgram) int {
		rank := func(p macProgram) int {
			switch {
			case p.Waiting():
				return 0
			case len(p.Update) > 0:
				return 1
			case p.Stuck > 0:
				return 2
			}
			return 3
		}
		return cmp.Or(cmp.Compare(rank(x), rank(y)), cmp.Compare(strings.ToLower(x.Name), strings.ToLower(y.Name)))
	})
	return out, nil
}

type macProgramsView struct {
	pageBase
	Rows                       []macProgram
	Waiting, Behind            int // programas que esperam aprovação; Macs com algo aprovado a atualizar
	Problem                    string
	CanApprove, CanAsk         bool
	Flash                      string
	FlashBad                   bool
	MaxNote                    int
	Programs, ProgramsUpToDate int
	DeliverText                string // quando vão sozinhos os aprovados; "": só quando alguém pede
	Deliver                    *deliverChoice
}

// macProgramsPage: GET /painel/macs/programas.
func (a *api) macProgramsPage(w http.ResponseWriter, r *http.Request) {
	v := macProgramsView{pageBase: a.base(r, "Programas dos Macs", "macs"), MaxNote: maxNoteLen}
	ctx, cancel := a.complianceCtx(r)
	defer cancel()
	rows, err := a.macPrograms(ctx)
	if a.canceled(r, err) {
		return
	}
	if err != nil {
		a.internalError(w, r, "ler os programas dos Macs", err)
		return
	}
	v.Rows, v.Programs = rows, len(rows)
	v.Waiting, v.Behind = macProgramCounts(rows)
	for _, p := range rows {
		if !p.Waiting() && len(p.Update) == 0 {
			v.ProgramsUpToDate++
		}
	}
	_, v.Problem = a.macScript()
	v.CanApprove = v.Admin && v.Waiting > 0
	v.CanAsk = v.Admin && a.jobKey != nil && v.Problem == "" && v.Behind > 0
	q := r.URL.Query()
	v.Flash, v.FlashBad = macProgramsFlash(q)
	if v.DeliverText = a.macDelivery(); v.DeliverText != "" {
		v.Deliver = &deliverChoice{Text: v.DeliverText}
		if q.Has("entrega") {
			v.Flash = deliveryFlash(q.Get("entrega"), v.DeliverText)
		} else if q.Has("vai") && !v.FlashBad {
			v.Flash += " Vai sozinho a cada Mac que precisa: " + v.DeliverText + "."
		}
		apps, err := a.store.ThirdPartyApprovals(ctx)
		if err != nil {
			a.internalError(w, r, "ler a entrega automática", err)
			return
		}
		for _, h := range delivery.Stops(nil, apps) {
			if i := slices.IndexFunc(v.Rows, func(p macProgram) bool {
				return p.Own && tpinstall.MacApproval(p.ID) == h.App && p.Approved == h.Version
			}); i >= 0 {
				v.Rows[i].Held = clipList(delivery.StopText(h.DeliveryStop), 300)
			}
		}
	}
	a.render(w, r, http.StatusOK, "macs-programas", v)
}

// macProgramCounts: os programas que esperam aprovação e os Macs com algo aprovado a atualizar.
func macProgramCounts(rows []macProgram) (waiting, macs int) {
	seen := map[string]bool{}
	for _, p := range rows {
		if p.Waiting() {
			waiting++
		}
		for _, id := range p.Update {
			seen[id] = true
		}
	}
	return waiting, len(seen)
}

// macProgramsAction: POST /painel/macs/programas/{acao}.
func (a *api) macProgramsAction(w http.ResponseWriter, r *http.Request, s panel.Session) {
	r.Body = http.MaxBytesReader(w, r.Body, 64<<10)
	if err := r.ParseForm(); err != nil {
		http.Error(w, "formulário inválido", http.StatusBadRequest)
		return
	}
	var back url.Values
	var err error
	switch r.PathValue("acao") {
	case "aprovar":
		back, err = a.macProgramsApprove(r, s)
	case "revogar":
		back, err = a.macProgramRevoke(r, s)
	case "atualizar":
		back, err = a.macProgramsOrder(r, s)
	case "entrega":
		back, err = a.macProgramDelivery(r, s)
	default:
		http.NotFound(w, r)
		return
	}
	if err != nil {
		a.internalError(w, r, "programas dos Macs", err)
		return
	}
	http.Redirect(w, r, macProgramsPath+"?"+back.Encode(), http.StatusSeeOther)
}

func (a *api) macProgramsApprove(r *http.Request, s panel.Session) (url.Values, error) {
	note := strings.TrimSpace(r.PostFormValue("nota"))
	sels := r.PostForm["sel"]
	switch {
	case len(sels) == 0:
		return url.Values{"erro": {"nada-marcado"}}, nil
	case utf8.RuneCountInString(note) > maxNoteLen:
		return url.Values{"erro": {"nota"}}, nil
	}
	count, deliver := map[string]int{}, a.deliverNow(r)
	for _, v := range slices.Compact(slices.Sorted(slices.Values(sels))) {
		app, ver, ok := parseTPSel(v)
		if !ok {
			count["mudou"]++
			continue
		}
		problem, err := a.approveMacProgram(r.Context(), app, ver, s.Username, note, deliver)
		if err != nil {
			return nil, err
		}
		if problem != "" {
			count[problem]++
			continue
		}
		count["aprovados"]++
		a.logger.Info("programa aprovado para os Macs", "app", app, "version", ver, "username", s.Username, "request_id", RequestID(r.Context()))
		a.audit(r, s, "terceiros.aprovar", app, ver+" · nos Macs"+deliverMark(deliver))
	}
	back := countValues("aprovados", count)
	if deliver != nil && count["aprovados"] > 0 {
		back.Set("vai", "1")
	}
	return back, nil
}

// macProgramDelivery liga, para ou retoma a entrega de um programa aprovado só para os Macs: o nome do botão é o pedido.
func (a *api) macProgramDelivery(r *http.Request, s panel.Session) (url.Values, error) {
	for _, action := range []string{"ligar", "parar", "retomar"} {
		if app, ver, ok := parseTPSel(r.PostFormValue(action)); ok {
			what, err := a.changeTPDelivery(r, s, tpinstall.MacApproval(app), ver, action)
			return url.Values{"entrega": {what}}, err
		}
	}
	return url.Values{"erro": {"nada-marcado"}}, nil
}

// approveMacProgram aprova a versão do fabricante só para os Macs. problem: "mudou" (o fabricante já publicou outra, ou o programa não
// tem mais regra) ou "ja-aprovado".
func (a *api) approveMacProgram(ctx context.Context, app, ver, by, note string, deliver *time.Time) (problem string, err error) {
	_, refs, _, err := a.macVersions(ctx)
	if err != nil {
		return "", err
	}
	if _, ok := a.macRules()[app]; !ok || refs[app] == "" || refs[app] != ver {
		return "mudou", nil
	}
	created, err := a.store.ApproveThirdParty(ctx, store.ThirdPartyApproval{AppID: tpinstall.MacApproval(app), Version: ver, ApprovedBy: by, Note: note, DeliverSince: deliver})
	if err != nil || created {
		a.delivery.Reset()
		return "", err
	}
	return "ja-aprovado", nil
}

func (a *api) macProgramRevoke(r *http.Request, s panel.Session) (url.Values, error) {
	app, ver, ok := parseTPSel(r.PostFormValue("revogar"))
	if !ok {
		return url.Values{"erro": {"nada-marcado"}}, nil
	}
	removed, err := a.store.RevokeThirdParty(r.Context(), tpinstall.MacApproval(app), ver)
	if err != nil {
		return nil, err
	}
	if removed {
		a.logger.Info("aprovação para os Macs revogada", "app", app, "version", ver, "username", s.Username, "request_id", RequestID(r.Context()))
		a.audit(r, s, "terceiros.revogar", app, ver+" · nos Macs")
		a.dropDeliveries(r.Context(), delivery.AppTypes, app)
	}
	return url.Values{"revogado": {"1"}}, nil
}

// macProgramsOrder pede a atualização dos programas marcados em cada Mac que tem uma versão menor que a aprovada.
func (a *api) macProgramsOrder(r *http.Request, s panel.Session) (url.Values, error) {
	want := map[string]bool{}
	for _, v := range r.PostForm["sel"] {
		if app, _, ok := parseTPSel(v); ok {
			want[app] = true
		}
	}
	script, _ := a.macScript()
	switch {
	case a.jobKey == nil:
		return url.Values{"erro": {"sem-chave"}}, nil
	case len(want) == 0:
		return url.Values{"erro": {"nada-marcado"}}, nil
	case script == nil:
		return url.Values{"erro": {"sem-installomator"}}, nil
	}
	ctx, cancel := a.complianceCtx(r)
	defer cancel()
	rows, err := a.macPrograms(ctx)
	if err != nil {
		return nil, err
	}
	var ids, names []string
	for _, p := range rows {
		if want[p.ID] && len(p.Update) > 0 {
			ids, names = append(ids, p.Update...), append(names, p.Name)
		}
	}
	slices.Sort(ids)
	ids = slices.Compact(ids)
	able, err := a.store.MachinesWithCapability(ctx, protocol.CapabilityInstallomator)
	if err != nil {
		return nil, err
	}
	open, err := a.openPrograms(ctx)
	if err != nil {
		return nil, err
	}
	count := map[string]int{}
	for _, id := range ids {
		if !slices.Contains(able, id) {
			count["antigos"]++
			continue
		}
		if count["macs"] == maxMacBatch {
			count["sobra"]++
			continue
		}
		n, busy, err := a.orderMacPrograms(ctx, id, want, open[id], *script, s.Username)
		if err != nil {
			return nil, err
		}
		if n > 0 {
			count["macs"]++
		}
		count["pedidos"] += n
		count["abertos"] += busy
	}
	if count["pedidos"] > 0 {
		a.audit(r, s, "terceiros.macs", "", fmt.Sprintf("%s · %d pedido(s) em %d Mac(s)", strings.Join(names, ", "), count["pedidos"], count["macs"]))
	}
	return countValues("pedidos", count), nil
}

// orderMacPrograms cria um job por programa marcado que este Mac precisa atualizar; busy: os que já têm um pedido aberto.
func (a *api) orderMacPrograms(ctx context.Context, id string, want, open map[string]bool, script tpinstall.MacScript, by string) (made, busy int, err error) {
	ds, _, ok, err := a.tpPlan(ctx, id) // pelo inventário de agora, e não pela avaliação da página
	if err != nil || !ok {
		return 0, 0, err
	}
	for _, d := range ds {
		if !want[d.App.ID] || d.State != tpinstall.StateUpdate {
			continue
		}
		if open[d.App.ID] {
			busy++
			continue
		}
		p, err := tpinstall.MacJobParams(d, script)
		if err != nil {
			return made, busy, err
		}
		raw, err := json.Marshal(p)
		if err != nil {
			return made, busy, err
		}
		_, err = jobs.Issue(ctx, a.store, a.jobKey, jobs.Request{MachineID: id, Type: jobs.TypeThirdParty, TTL: macProgramTTL, By: by, Params: raw}, a.now())
		if errors.Is(err, jobs.ErrMachineUnavailable) {
			return made, busy, nil
		}
		if err != nil {
			return made, busy, err
		}
		made++
	}
	return made, busy, nil
}

// openPrograms: os programas com pedido aberto em cada máquina.
func (a *api) openPrograms(ctx context.Context) (map[string]map[string]bool, error) {
	list, err := a.store.OpenJobPayloads(ctx, jobs.TypeThirdParty)
	if err != nil {
		return nil, err
	}
	out := map[string]map[string]bool{}
	for id, payloads := range list {
		out[id] = map[string]bool{}
		for _, raw := range payloads {
			var j jobs.Job
			var p struct{ App string }
			if json.Unmarshal([]byte(raw), &j) == nil && json.Unmarshal(j.Params, &p) == nil {
				out[id][p.App] = true
			}
		}
	}
	return out, nil
}

// countValues: as contagens para o aviso da volta; o resultado principal vai mesmo que seja zero.
func countValues(main string, count map[string]int) url.Values {
	v := url.Values{main: {"0"}}
	for k, n := range count {
		if n > 0 {
			v.Set(k, strconv.Itoa(n))
		}
	}
	return v
}

func macProgramsFlash(v url.Values) (text string, bad bool) {
	switch v.Get("erro") {
	case "":
	case "nada-marcado":
		return "Nenhum programa marcado.", true
	case "nota":
		return fmt.Sprintf("A observação tem no máximo %d caracteres.", maxNoteLen), true
	case "sem-chave":
		return "O servidor está sem a chave dos jobs: nada foi pedido.", true
	default:
		return "O servidor não tem o Installomator pronto: nada foi pedido.", true
	}
	num := func(k string) int { n, _ := strconv.Atoi(v.Get(k)); return min(max(n, 0), 1_000_000) }
	switch {
	case v.Has("revogado"):
		return "Aprovação revogada. Os pedidos já feitos seguem.", false
	case v.Has("aprovados"):
		n := num("aprovados")
		if text = counted(n, "programa aprovado para os Macs.", "programas aprovados para os Macs."); n == 0 {
			text, bad = "Nada foi aprovado.", true
		}
		if k := num("ja-aprovado"); k > 0 {
			text += " " + counted(k, "já estava aprovado.", "já estavam aprovados.")
		}
		if k := num("mudou"); k > 0 {
			text += " " + counted(k, "ficou de fora: o fabricante já publicou outra versão. Confira e aprove de novo.", "ficaram de fora: o fabricante já publicou outra versão. Confira e aprove de novo.")
		}
		return text, bad
	case v.Has("pedidos"):
		n := num("pedidos")
		if text = counted(n, "atualização pedida", "atualizações pedidas") + ", em " + counted(num("macs"), "Mac.", "Macs.") + " Com o programa aberto, o Mac adia e o pedido termina: peça de novo, ou use uma campanha, que insiste sozinha."; n == 0 {
			text, bad = "Nada foi pedido.", true
		}
		if k := num("abertos"); k > 0 {
			text += " " + counted(k, "já tinha um pedido a caminho.", "já tinham um pedido a caminho.")
		}
		if k := num("antigos"); k > 0 {
			text += " " + counted(k, "Mac ficou de fora: atualize o agente dele.", "Macs ficaram de fora: atualize o agente deles.")
		}
		if k := num("sobra"); k > 0 {
			text += " " + counted(k, "Mac ficou para o próximo pedido.", "Macs ficaram para o próximo pedido.")
		}
		return text, bad
	}
	return "", false
}

func init() {
	template.Must(pages.New("macs-programas").Parse(`{{template "topo" .}}
<h1>{{.Title}}</h1>
<p class="muted">Os programas que os Macs têm e o patchd sabe atualizar. Cada Mac baixa a versão mais nova do próprio fabricante, e o Installomator confere a assinatura dele. Aprovar uma versão diz a partir de qual o Mac conta como em dia: os que têm uma menor {{if .DeliverText}}recebem a atualização sozinhos, {{.DeliverText}}{{else}}passam a poder receber a atualização{{end}}. A aprovação daqui vale só para os Macs; a do Windows, feita em Atualizações, vale também para eles.</p>
{{if .Flash}}<p class="aviso {{if .FlashBad}}erro{{else}}ok{{end}}" role="status">{{.Flash}}</p>{{end}}
{{with .Problem}}<p class="aviso atencao">Os Macs ainda não atualizam programas: {{.}}.</p>{{end}}
{{if .Rows}}<ul class="kpis"><li><div class="kpi"><span class="kpi-rot">Esperam aprovação</span><span class="kpi-val {{if .Waiting}}v-laranja{{else}}v-zero{{end}}">{{.Waiting}}</span><span class="kpi-sub">programas com versão nova do fabricante</span></div></li>
<li><div class="kpi"><span class="kpi-rot">Macs para atualizar</span><span class="kpi-val {{if .Behind}}v-laranja{{else}}v-zero{{end}}">{{.Behind}}</span><span class="kpi-sub">com programa abaixo da versão aprovada</span></div></li>
<li><div class="kpi"><span class="kpi-rot">Em dia</span><span class="kpi-val v-verde">{{.ProgramsUpToDate}}</span><span class="kpi-sub">de {{.Programs}} programas</span></div></li></ul>
<div class="card" id="lista"><div class="card-cab"><h2>Programas <span class="muted">({{.Programs}})</span></h2>{{if .Admin}}<span class="grupo-btn"><a class="btn" href="/painel/macs/programas/incluir">Incluir outro programa</a></span>{{end}}</div>
<form method="post" action="/painel/macs/programas/aprovar"><div class="tabela"><table><thead><tr>{{if .Admin}}<th>Marcar</th>{{end}}<th>Programa</th><th>Situação</th><th>Macs</th><th>Do fabricante</th><th>Aprovada</th></tr></thead><tbody>
{{range .Rows}}<tr id="{{.ID}}">{{if $.Admin}}<td>{{if and .Reference (or .Waiting .Update)}}<input type="checkbox" name="sel" value="{{.Sel}}" aria-label="marcar {{.Name}}">{{end}}</td>{{end}}
<td><a href="/painel/patch/programa?app={{.ID}}">{{.Name}}</a></td>
<td class="mac-sit">{{if .Waiting}}<span class="nivel-pill atencao">Espera aprovação</span> A {{.Reference}} atualizaria {{.Behind}} {{if eq .Behind 1}}Mac{{else}}Macs{{end}}.{{else if .Update}}<span class="nivel-pill atencao">Para atualizar</span> {{len .Update}} {{if eq (len .Update) 1}}Mac tem{{else}}Macs têm{{end}} uma versão menor que a aprovada.{{else if not .Reference}}<span class="nivel-pill sem_dado">Sem a versão</span> O catálogo ainda não trouxe a versão do fabricante.{{else}}<span class="nivel-pill ok">Em dia</span>{{end}}{{if and .Waiting .Update}}<br><small class="muted">{{len .Update}} já {{if eq (len .Update) 1}}pode{{else}}podem{{end}} receber, pela {{.Target}} aprovada</small>{{end}}{{if .Stuck}}<br><small class="muted">{{.Stuck}} {{if eq .Stuck 1}}Mac precisa{{else}}Macs precisam{{end}} da TI: há duas cópias, a cópia fica na pasta da pessoa, ou a versão não se lê</small>{{end}}{{if .Held}}<br><small class="v-vermelho">{{.Held}}</small>{{else if and $.DeliverText .Delivering .Update}}<br><small class="muted">{{if eq (len .Update) 1}}recebe sozinho{{else}}recebem sozinhos{{end}}, {{$.DeliverText}}</small>{{end}}</td>
<td class="num">{{.Macs}}</td><td class="nowrap">{{if .Reference}}{{.Reference}}{{else}}—{{end}}</td>
<td>{{if .Approved}}{{.Approved}}<br><small class="muted">{{.By}} · {{.At}}{{if not .Own}} · a do Windows{{end}}</small>{{with .Note}}<br><small class="muted">{{.}}</small>{{end}}{{if and $.Admin .Own}}<br>{{if $.DeliverText}}{{if .Held}}<button class="sec" type="submit" form="entrega" name="retomar" value="{{.RevokeSel}}" aria-label="retomar a entrega de {{.Name}}">Retomar</button> {{end}}{{if .Delivering}}<button class="sec" type="submit" form="entrega" name="parar" value="{{.RevokeSel}}" aria-label="parar a entrega de {{.Name}}">Parar a entrega</button>{{else}}<button class="sec" type="submit" form="entrega" name="ligar" value="{{.RevokeSel}}" aria-label="entregar {{.Name}} sozinho">Entregar sozinha</button>{{end}} {{end}}<button class="perigo" type="submit" form="revogar" name="revogar" value="{{.RevokeSel}}" aria-label="revogar a aprovação de {{.Name}}">Revogar</button>{{end}}{{else}}—{{end}}</td></tr>{{end}}</tbody></table></div>
{{if or .CanApprove .CanAsk}}<div class="lote">{{if .CanApprove}}<input name="nota" maxlength="{{.MaxNote}}" placeholder="Observação (opcional), ex.: testado num Mac" aria-label="observação da aprovação"><button type="submit">Aprovar a versão dos marcados</button>{{template "entrega-pergunta" .Deliver}}{{end}}{{if .CanAsk}}<button type="submit" class="sec" formaction="/painel/macs/programas/atualizar">Atualizar agora nos Macs</button>{{end}}
<span class="muted">Daqui, o patchd não fecha programa de ninguém nem interrompe apresentação: nesses casos, o Mac adia. Para insistir até conseguir, com piloto e etapas, ou para fechar o programa com aviso, use uma <a href="/painel/campanhas">campanha</a>.</span></div>{{end}}</form>{{if .Admin}}<form id="revogar" method="post" action="/painel/macs/programas/revogar"></form><form id="entrega" method="post" action="/painel/macs/programas/entrega"></form>{{end}}</div>
{{else}}<p class="vazio"><strong>Nada para mostrar</strong>Quando um Mac tiver um dos programas que o patchd sabe atualizar, ele aparece aqui.{{if .Admin}} <a href="/painel/macs/programas/incluir">Ver o que mais os Macs têm</a>{{end}}</p>{{end}}
{{template "fim" .}}`))
	template.Must(pages.New("programa-nos-macs").Parse(`{{define "programa-nos-macs"}}{{with .Mac}}<div class="card" id="macs"><div class="card-cab"><h2>Nos Macs</h2><span class="muted">pelo Installomator, rótulo <code>{{.Label}}</code></span></div>
<p class="muted">Cada Mac baixa a versão mais nova do próprio fabricante: não há instalador a guardar.</p>
<dl class="dados"><dt>Do fabricante</dt><dd>{{if .Reference}}<code>{{.Reference}}</code>{{else}}—{{end}}</dd><dt>Aprovada</dt><dd>{{if .Approved}}<code>{{.Approved}}</code> <span class="muted">{{.By}} · {{.At}}{{if not .Own}} · a do Windows, que vale para os dois{{end}}</span>{{else}}nenhuma{{end}}</dd>
<dt>Macs</dt><dd>{{.Macs}} com o programa, {{len .Update}} para atualizar{{if .Waiting}} · a do fabricante atualizaria {{.Behind}}{{end}}</dd></dl>
<p><a class="btn" href="{{.Href}}">Aprovar e atualizar em Macs › Programas</a></p></div>{{end}}{{end}}`))
	template.Must(pages.New("macs-programas-resumo").Parse(`{{define "macs-programas-resumo"}}{{if .ProgTotal}}<div class="card" id="programas"><div class="card-cab"><h2>Programas dos Macs</h2><span class="grupo-btn"><a class="btn" href="/painel/macs/programas">Ver programas</a></span></div>
<p>{{if or .ProgWaiting .ProgBehind}}{{if .ProgWaiting}}<b class="v-laranja">{{.ProgWaiting}}</b> {{if eq .ProgWaiting 1}}programa espera{{else}}programas esperam{{end}} aprovação{{end}}{{if and .ProgWaiting .ProgBehind}}, e {{end}}{{if .ProgBehind}}<b class="v-laranja">{{.ProgBehind}}</b> {{if eq .ProgBehind 1}}Mac tem{{else}}Macs têm{{end}} algum abaixo da versão aprovada{{end}}.{{else}}Os {{.ProgTotal}} programas que o patchd atualiza nos Macs estão em dia.{{end}} <span class="muted">Chrome, Office, Zoom e outros, direto do fabricante.</span></p></div>{{end}}{{end}}`))
}
