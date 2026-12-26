package api

import (
	"cmp"
	"context"
	"fmt"
	"html/template"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/tasantiago/patchd/internal/diagnose"
	"github.com/tasantiago/patchd/internal/helpdesk"
	"github.com/tasantiago/patchd/internal/panel"
	"github.com/tasantiago/patchd/internal/perfeval"
	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/store"
	"github.com/tasantiago/patchd/internal/telegram"
	"github.com/tasantiago/patchd/internal/texto"
)

// Visita ao prédio (docs/visita.md): já que alguém vai até lá, o que precisa de mão naquele lugar, numa lista só,
// na ordem de andar, com o motivo e o que levar. Nada novo é lido: ela junta o que o painel já sabe.

const (
	visitURL       = "/painel/visita"
	visitSilent    = 7 * 24 * time.Hour  // sem contato há isto: precisa de alguém na frente dele
	visitHealthAge = 60 * 24 * time.Hour // o disco com defeito e a bateria gasta não melhoram sozinhos
	visitDropsAge  = 14 * 24 * time.Hour // e a rede que caía há mais tempo pode já ter sido consertada
	visitBattery   = 50                  // % da carga de nova
	visitNoPlace   = "-"                 // sem prédio no patrimônio
	tgVisitRows    = 15
)

// visitReason é um motivo para ir até o computador.
type visitReason struct {
	Level string // erro, atencao, info
	Text  string
	Do    string // o que fazer, ou levar
}

var visitLevels = []string{"erro", "atencao", "info"}

type visitRow struct {
	ID, Name, Tombo, Room, Floor, User, IP string
	Reasons                                []visitReason
}

type visitPlace struct {
	Name, Href string
	N, Urgent  int
	Total      int // computadores no prédio
}

type visitView struct {
	pageBase
	Places   []visitPlace
	Building string
	Rows     []visitRow
	Total    int
	Urgent   int
	Bring    []string
	Days     int
}

// fallDo: o que fazer com cada queda do próprio computador.
var fallDo = []struct{ kind, do string }{
	{protocol.DiagCrashHeat, "Limpe a ventoinha e as saídas de ar."},
	{protocol.DiagCrashDisk, "Copie os dados e confira o cabo e a saúde do disco."},
	{protocol.DiagCrashFiles, "Copie os dados e confira a saúde do disco."},
	{protocol.DiagCrashSystem, "Teste a memória e recoloque os pentes."},
	{protocol.DiagCrashPower, "Confira a tomada, o filtro de linha e a fonte."},
}

// visitReasons: os motivos de cada máquina do parque, do mais grave para o menos. É a mesma conta na lista e no
// total de cada prédio.
func (a *api) visitReasons(ctx context.Context, fleet []locatedEquip) (map[string][]visitReason, error) {
	now, out := a.now(), map[string][]visitReason{}
	add := func(id, level, text, do string) { out[id] = append(out[id], visitReason{level, text, do}) }

	missing, err := a.store.MissingCases(ctx, store.MissingFilter{Open: true})
	if err != nil {
		return nil, err
	}
	sought := map[string]bool{}
	for _, m := range missing {
		sought[m.MachineID] = true
		add(m.MachineID, "erro", missingLabel(m.Kind)+", desde "+a.day(m.OpenedAt), "Se ele estiver aqui, confira o número de série e encerre o caso no painel.")
	}
	health, err := a.store.HealthReadings(ctx, now.Add(-visitHealthAge))
	if err != nil {
		return nil, err
	}
	mechanical := map[string]bool{}
	for _, h := range health {
		for _, d := range h.Disks {
			mechanical[h.MachineID] = mechanical[h.MachineID] || d.Kind == "HDD"
			if d.Failing != nil && *d.Failing {
				add(h.MachineID, "erro", strings.TrimSpace("O disco avisa que vai falhar: "+d.Model), "Copie os dados e troque o disco.")
			}
		}
		if b := h.Battery; b != nil && b.Health > 0 && b.Health < visitBattery {
			add(h.MachineID, "info", fmt.Sprintf("Bateria gasta: segura %d%% da carga de nova", b.Health), "Leve uma bateria do modelo.")
		}
		const cable = "Leve um cabo de rede. Continua? Teste outra tomada e outra porta do switch."
		if h.LinkMbps > 0 && h.LinkMbps <= 10 {
			add(h.MachineID, "atencao", fmt.Sprintf("Cabo de rede a %d Mbps", h.LinkMbps), cable)
		} else if h.Drops >= diagnose.ManyDrops && now.Sub(h.ReceivedAt) < visitDropsAge { // mais velho, pode já ter sido resolvido
			add(h.MachineID, "atencao", fmt.Sprintf("A rede caiu e voltou %d vezes em %d dias", h.Drops, protocol.DiagDropDays), cable)
		}
	}
	exp, err := a.store.Experiences(ctx, now.Add(-slowFresh))
	if err != nil {
		return nil, err
	}
	for _, m := range exp {
		if texts, _ := diagnose.Falls(m.Data); len(texts) > 0 {
			do := ""
			for _, f := range fallDo {
				if slices.ContainsFunc(m.Data.Crashes, func(c protocol.DiagCrash) bool { return c.Kind == f.kind }) {
					do = f.do
					break
				}
			}
			t := strings.Join(texts, "; ")
			add(m.MachineID, "erro", strings.ToUpper(t[:1])+t[1:]+" em 7 dias", do)
		}
		if b := m.Data.Boot; b != nil && b.Typical >= diagnose.BootVerySlow {
			do := "Veja o que abre junto com o computador."
			if mechanical[m.MachineID] {
				do = "O disco é mecânico: leve um SSD."
			}
			add(m.MachineID, "atencao", "Demora "+diagnose.BootTime(b.Typical)+" para ligar", do)
		}
	}
	alerts, err := a.store.PerfAlerts(ctx, store.PerfAlertFilter{Metric: perfeval.MetricDisk, OpenOnly: true, Limit: 5000})
	if err != nil {
		return nil, err
	}
	for _, p := range alerts {
		add(p.MachineID, "atencao", metricLabel(p.Metric, p.Target)+" com "+metricValue(p.Metric, p.Last), "Dá para limpar daqui; se já tentou, veja com a pessoa o que pode sair.")
	}
	for _, e := range fleet {
		if age := now.Sub(e.LastSeen); age >= visitSilent && !sought[e.ID] {
			add(e.ID, "atencao", "Sem contato "+ago(age), "Ligue, confira o cabo de rede e veja se ainda é usado.")
		}
	}
	if a.helpOn() {
		ts, err := a.store.HelpTickets(ctx, store.HelpFilter{Open: true, Limit: 2000})
		if err != nil {
			return nil, err
		}
		for _, t := range ts {
			if t.MachineID != "" {
				add(t.MachineID, "atencao", fmt.Sprintf("Pedido nº %d aberto, de %s: %s", t.ID, cmp.Or(t.Person, t.Account), protocol.HelpCategoryLabel(t.Category)), "")
			}
		}
	}
	notes, err := a.store.PinnedNotes(ctx)
	if err != nil {
		return nil, err
	}
	for _, n := range notes {
		add(n.MachineID, "info", "Anotação: "+texto.Clip(strings.Join(strings.Fields(n.Text), " "), 200), "")
	}
	for _, l := range out {
		slices.SortStableFunc(l, func(x, y visitReason) int {
			return cmp.Compare(slices.Index(visitLevels, x.Level), slices.Index(visitLevels, y.Level))
		})
	}
	return out, nil
}

// day: só o dia, no fuso do painel.
func (a *api) day(t time.Time) string { return t.In(a.panelLocation()).Format("02/01/2006") }

// visitData monta a página: sem prédio, todos; com ele, os computadores. found falso: o prédio não existe.
func (a *api) visitData(ctx context.Context, building string) (v visitView, found bool, err error) {
	fleet, _, err := a.fleetLocations(ctx)
	if err != nil {
		return v, false, err
	}
	why, err := a.visitReasons(ctx, fleet)
	if err != nil {
		return v, false, err
	}
	v.Days = int(visitSilent / (24 * time.Hour))
	places := map[string]*visitPlace{}
	for _, e := range fleet {
		b := cmp.Or(e.Loc.Building, visitNoPlace)
		p := places[b]
		if p == nil {
			p = &visitPlace{Name: placeOrNone(b), Href: visitURL + "?" + url.Values{"predio": {b}}.Encode()}
			places[b] = p
		}
		p.Total++
		reasons := why[e.ID]
		if len(reasons) == 0 {
			continue
		}
		p.N++
		if reasons[0].Level == "erro" {
			p.Urgent++
		}
		if b != building {
			continue
		}
		v.Rows = append(v.Rows, visitRow{ID: e.ID, Name: cmp.Or(e.Name, short(e.ID)), Tombo: e.Asset.Tombo, Room: texto.PlaceName(e.Loc.Room), Floor: e.Loc.Floor, User: strings.Join(whoUses(e.equip), ", "), IP: e.IP, Reasons: reasons})
	}
	if building != "" {
		p := places[building]
		if p == nil {
			return v, false, nil
		}
		v.Building, v.Total, v.Urgent = p.Name, p.Total, p.Urgent
		slices.SortStableFunc(v.Rows, func(x, y visitRow) int { // a ordem de andar: o andar, a sala, o nome
			return cmp.Or(compareText(x.Floor, y.Floor), compareText(x.Room, y.Room), compareText(x.Name, y.Name))
		})
		v.Bring = bring(v.Rows)
		return v, true, nil
	}
	for _, p := range places {
		if p.N > 0 {
			v.Places = append(v.Places, *p)
		}
	}
	slices.SortFunc(v.Places, func(x, y visitPlace) int {
		return cmp.Or(cmp.Compare(y.Urgent, x.Urgent), cmp.Compare(y.N, x.N), compareText(x.Name, y.Name))
	})
	return v, true, nil
}

func placeOrNone(b string) string {
	if b == visitNoPlace {
		return "Sem prédio no patrimônio"
	}
	return texto.PlaceName(b)
}

// bring: o que levar, somado: "2 discos", "1 bateria".
func bring(rows []visitRow) (out []string) {
	for _, x := range []struct{ do, one, many string }{{"troque o disco", "um disco, para trocar o que vai falhar", "%d discos, para trocar os que vão falhar"}, {"leve um SSD", "um SSD, no lugar do disco mecânico", "%d SSDs, no lugar dos discos mecânicos"},
		{"Leve uma bateria", "uma bateria de notebook", "%d baterias de notebook"}, {"Leve um cabo de rede", "um cabo de rede", "%d cabos de rede"}, {"Limpe a ventoinha", "ar comprimido", "ar comprimido"}} {
		n := 0
		for _, r := range rows {
			if slices.ContainsFunc(r.Reasons, func(y visitReason) bool { return strings.Contains(y.Do, x.do) }) {
				n++
			}
		}
		switch {
		case n == 1 || n > 1 && x.one == x.many:
			out = append(out, x.one)
		case n > 1:
			out = append(out, fmt.Sprintf(x.many, n))
		}
	}
	return out
}

// visitPage: GET /painel/visita (predio).
func (a *api) visitPage(w http.ResponseWriter, r *http.Request, s panel.Session) {
	v, found, err := a.visitData(r.Context(), texto.Clip(r.URL.Query().Get("predio"), 200))
	if err != nil {
		a.internalError(w, r, "montar a visita ao prédio", err)
		return
	}
	if !found {
		http.NotFound(w, r)
		return
	}
	v.pageBase = a.baseFor(r.Context(), s, "Visita ao prédio", "visita")
	a.render(w, r, http.StatusOK, "visita", v)
}

const visitCSS = `
.mes{max-width:52rem}.mes-frase{font-size:1.15rem}.mes td.num,.mes thead th.num{width:9.5rem}.mes tbody th{text-align:left;background:none;padding-top:1.1rem;text-transform:none;letter-spacing:0;font-weight:400}.mes tbody h2{margin:0;font-size:1rem}
@media print{.mes h1{margin:0}.mes>p{margin:.4rem 0}.mes .mes-frase{font-size:1rem}.mes td{font-size:.8rem;line-height:1.3}.mes td,.mes thead th{padding:.16rem .3rem}.mes tbody th{padding:.45rem .3rem .1rem}.mes li{font-size:.8rem}.mes h2{margin:.7rem 0 .2rem}.mes ul{margin:0}}
.visita .motivos-v{list-style:none;margin:0;padding:0}.visita .motivos-v li{margin:.15rem 0}.visita .motivos-v small{display:block}.visita td.feito{width:2.2rem}.visita td.feito span{display:inline-block;width:1rem;height:1rem;border:1.5px solid var(--muted);border-radius:3px}
.visita .card{padding-top:0;overflow:hidden}.visita .card>ul{margin:.4rem 0 1rem}.folha-f .card{padding-top:1rem}.folha-f form{margin:0 0 1.2rem}.assinaturas{display:none}@media print{.entrega .assinaturas{display:grid;grid-template-columns:2fr 2fr 1fr;gap:1.5rem;margin-top:3.2rem;break-inside:avoid}.assinaturas p{border-top:1px solid #000;padding-top:.3rem;margin:0;font-size:.85rem}.assinaturas span{display:block;font-weight:600}.entrega h1{margin:0}.entrega>p{margin:.35rem 0}.entrega .card{margin:.8rem 0 0;padding-top:0}.entrega .card h2{margin:0 0 .3rem;font-size:.95rem}.entrega .card p{margin:.2rem 0}.entrega dl.dados{gap:.12rem 1rem;font-size:.8rem;line-height:1.35}.entrega td,.entrega thead th{padding:.2rem .5rem .2rem 0;font-size:.8rem;line-height:1.35}.entrega .nivel-pill{border:1px solid #888;font-size:.68rem;padding:0 .4rem}.entrega .programas-f{margin:.2rem 0 0;font-size:.76rem;line-height:1.35}.entrega .aviso{padding:.4rem .7rem;font-size:.85rem}}.programas-f{columns:3 15rem;padding-left:1.1rem;font-size:.92em}
@media screen and (max-width:600px){.visita .lista-v thead,.visita .lista-v td.feito{display:none}.visita .lista-v tr{display:block;padding:.7rem 1.1rem;border-bottom:1px solid var(--borda)}.visita .lista-v tr:last-child{border:0}.visita .lista-v td{display:block;border:0;padding:.1rem 0}.visita .lista-v td br{display:none}.visita .lista-v td>small{margin-left:.6rem}}
@media print{body:has(.visita) .lado,body:has(.visita) .barra-topo,body:has(.visita) .so-tela{display:none!important}body:has(.visita),body:has(.visita) main,body:has(.visita) .area{background:#fff;margin:0;padding:0;max-width:none;display:block;min-height:0;height:auto}.visita .card{border:0;box-shadow:none;padding:0;overflow:visible}.visita .tabela{overflow:visible;margin:0}.visita tr{break-inside:avoid}.visita a{color:#000;text-decoration:none}}
`

func init() {
	template.Must(pages.New("visita").Parse(`{{template "topo" .}}<div class="visita">
{{if .Building}}<h1>Visita: {{.Building}}</h1>
<p class="muted">{{if .Rows}}{{if eq (len .Rows) 1}}1 de {{.Total}} computador{{if gt .Total 1}}es{{end}} precisa de alguém na frente dele{{else}}{{len .Rows}} de {{.Total}} computadores precisam de alguém na frente deles{{end}}{{if .Urgent}}; <b>{{.Urgent}}</b> com urgência{{end}}. Na ordem de andar.{{else if eq .Total 1}}O único computador daqui não precisa de visita.{{else}}Nenhum dos {{.Total}} computadores precisa de visita.{{end}} <span class="so-tela"><a href="/painel/visita">Outro prédio</a>{{if .Rows}}. Para o papel: Ctrl+P (⌘P no Mac).{{end}}</span></p>
{{if .Bring}}<p class="aviso ok"><b>Leve:</b> {{range $i, $b := .Bring}}{{if $i}}; {{end}}{{$b}}{{end}}.</p>{{end}}
{{if .Rows}}<div class="card"><div class="tabela lista-v"><table><thead><tr><th><span class="sr">Feito</span></th><th>Onde</th><th>Computador</th><th>Por que ir</th></tr></thead><tbody>
{{range .Rows}}<tr><td class="feito"><span aria-hidden="true"></span></td><td>{{if .Floor}}{{.Floor}}<br>{{end}}{{if .Room}}{{.Room}}{{else if not .Floor}}<span class="muted">—</span>{{end}}</td><td><a href="/painel/maquinas/{{.ID}}">{{.Name}}</a>{{if .Tombo}}<br><small class="muted">tombo {{.Tombo}}</small>{{end}}{{if .User}}<br><small class="muted">{{.User}}</small>{{end}}</td>
<td><ul class="motivos-v">{{range .Reasons}}<li><span class="nivel-{{.Level}}">{{.Text}}</span>{{if .Do}}<small class="muted">{{.Do}}</small>{{end}}</li>{{end}}</ul></td></tr>{{end}}</tbody></table></div></div>{{end}}
{{else}}<h1>Visita ao prédio</h1><p class="muted">Vai a algum lugar? Veja o que mais precisa de mão por lá: disco que vai falhar, computador que cai, rede que cai, sem contato há {{.Days}} dias, bateria gasta, anotações fixadas.</p>
{{if .Places}}<div class="card"><div class="tabela"><table><thead><tr><th>Prédio</th><th>Precisam de visita</th><th>Com urgência</th><th>Computadores</th></tr></thead><tbody>
{{range .Places}}<tr><td><a href="{{.Href}}">{{.Name}}</a></td><td class="num">{{.N}}</td><td class="num">{{if .Urgent}}<b class="nivel-erro">{{.Urgent}}</b>{{else}}—{{end}}</td><td class="num">{{.Total}}</td></tr>{{end}}</tbody></table></div></div>
{{else}}<p class="vazio"><strong>Nenhum computador precisa de visita.</strong></p>{{end}}{{end}}</div>
{{template "fim" .}}`))
}

// tgVisitCommand: /visita PRÉDIO (um pedaço do nome).
func (a *api) tgVisitCommand(ctx context.Context, c *telegram.Client, chat int64, arg string) {
	all, _, err := a.visitData(ctx, "")
	if err != nil {
		a.logger.Error("Telegram: a visita ao prédio", "error", err)
		a.tgSend(ctx, c, chat, tgWarn("Não deu para montar a lista agora; tente de novo em instantes."), nil)
		return
	}
	needle := strings.TrimSpace(texto.Clip(arg, 80))
	var hits []visitPlace
	for _, p := range all.Places {
		if needle == "" || helpdesk.Matches(needle, p.Name) {
			hits = append(hits, p)
		}
	}
	switch {
	case len(hits) == 0 && needle == "":
		a.tgSend(ctx, c, chat, "✅ Nenhum computador precisa de visita.", nil)
		return
	case len(hits) == 0:
		a.tgSend(ctx, c, chat, telegram.Fmt("Nenhum prédio com “%s” precisa de visita. Mande /visita para ver todos.", arg), nil)
		return
	case needle == "" || len(hits) > 1:
		h := telegram.HTML("🧰 <b>Visita ao prédio</b>")
		for _, p := range hits[:min(len(hits), tgVisitRows)] {
			h += telegram.Fmt("\n• <b>%s</b>: %d", p.Name, p.N)
			if p.Urgent > 0 {
				h += telegram.Fmt(", %d com urgência", p.Urgent)
			}
		}
		a.tgSend(ctx, c, chat, h+"\n"+tgHint("Mande /visita e um pedaço do nome para ver os computadores."), nil)
		return
	}
	u, _ := url.Parse(hits[0].Href)
	v, _, err := a.visitData(ctx, u.Query().Get("predio"))
	if err != nil {
		a.tgSend(ctx, c, chat, tgWarn("Não deu para montar a lista agora; tente de novo em instantes."), nil)
		return
	}
	h := "🧰 " + telegram.B(v.Building) + telegram.Fmt(": %d de %d precisam de visita", len(v.Rows), v.Total)
	if len(v.Bring) > 0 {
		h += telegram.Fmt("\n🎒 Leve: %s", strings.Join(v.Bring, "; "))
	}
	for _, r := range v.Rows[:min(len(v.Rows), tgVisitRows)] {
		h += "\n\n" + telegram.B(r.Name)
		for _, s := range []string{r.Floor, r.Room, r.User} {
			if s != "" {
				h += telegram.Fmt(" · %s", s)
			}
		}
		for _, w := range r.Reasons[:min(len(r.Reasons), 2)] {
			h += telegram.Fmt("\n%s %s", map[string]string{"erro": "🔴", "atencao": "🟡", "info": "⚪"}[w.Level], w.Text)
		}
	}
	if n := len(v.Rows) - tgVisitRows; n > 0 {
		h += "\n\n" + tgHint(fmt.Sprintf("E mais %d, no painel.", n))
	}
	a.tgSend(ctx, c, chat, h, nil)
}
