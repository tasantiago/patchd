package api

import (
	"cmp"
	"context"
	"fmt"
	"html/template"
	"maps"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/tasantiago/patchd/internal/helpdesk"
	"github.com/tasantiago/patchd/internal/panel"
	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/store"
	"github.com/tasantiago/patchd/internal/telegram"
	"github.com/tasantiago/patchd/internal/texto"
)

// Avisos da TI (docs/avisos.md): "a internet do prédio caiu, volta às 14h", para quem usa os
// computadores ver na Central que a TI já sabe, em vez de abrir mais um pedido. Publicar é do
// admin (fala com o parque inteiro); todo aviso tem hora para sumir.

// noticeHours: por quanto tempo o aviso pode valer.
var noticeHours = []int{1, 2, 4, 8, 24, 72}

const (
	noticesOpen   = 10 // valendo ao mesmo tempo, no parque todo
	placesFresh   = 5 * time.Minute
	tgNoticeHours = 4 // o publicado pelo robô
)

// placeCache: onde fica cada máquina, para os avisos de um prédio só e as impressoras de perto.
type placeCache struct {
	mu     sync.Mutex
	at     time.Time
	places map[string]machineLoc
}

func (a *api) buildingOf(ctx context.Context, id string) (string, error) {
	l, err := a.placeOfMachine(ctx, id)
	return l.Building, err
}

// placeOfMachine: o prédio, o andar e a sala da máquina, lidos há até placesFresh.
func (a *api) placeOfMachine(ctx context.Context, id string) (machineLoc, error) {
	c := &a.places
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.places == nil || a.now().Sub(c.at) > placesFresh {
		all, _, err := a.fleetLocations(ctx)
		if err != nil {
			return machineLoc{}, err
		}
		c.places, c.at = make(map[string]machineLoc, len(all)), a.now()
		for _, e := range all {
			c.places[e.ID] = e.Loc
		}
	}
	return c.places[id], nil
}

// machineNotices: os avisos que valem agora para a máquina, os de problema antes. Os sistemas fora do ar
// entram junto (systems.go); balloon: só os que saem no balão perto do relógio.
func (a *api) machineNotices(ctx context.Context, id string, balloon bool) ([]protocol.SelfServiceNotice, error) {
	list, err := a.store.ActiveUserNotices(ctx, a.now())
	if err != nil {
		return nil, err
	}
	out := []protocol.SelfServiceNotice{}
	for _, n := range list {
		if n.Building != "" { // só o aviso de um prédio precisa saber onde a máquina fica
			b, err := a.buildingOf(ctx, id)
			if err != nil {
				return nil, err
			}
			if b != n.Building {
				continue
			}
		}
		out = append(out, protocol.SelfServiceNotice{ID: n.ID, Text: n.Text, Level: n.Level, At: n.CreatedAt, Until: n.Until})
	}
	down, err := a.systemNotices(ctx, balloon)
	if err != nil {
		return nil, err
	}
	out = append(out, down...)
	rank := map[string]int{protocol.NoticeWarn: 0, protocol.NoticeInfo: 1}
	slices.SortStableFunc(out, func(x, y protocol.SelfServiceNotice) int { return cmp.Compare(rank[x.Level], rank[y.Level]) })
	return out[:min(len(out), protocol.MaxNotices)], nil
}

// selfServiceNotices: POST /api/v1/agent/selfservice/notices, com quem abriu a Central, como as
// outras rotas dela (o aviso é da máquina: a conta só é conferida).
func (a *api) selfServiceNotices(w http.ResponseWriter, r *http.Request, id string) {
	var u protocol.SelfServiceUser
	if !decodeJSON(w, r, &u) {
		return
	}
	if err := u.Check(); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_user", err.Error())
		return
	}
	l, err := a.machineNotices(r.Context(), id, true)
	if err != nil {
		a.internalError(w, r, "ler os avisos da TI", err)
		return
	}
	writeJSON(w, http.StatusOK, protocol.SelfServiceNotices{Notices: l})
}

// publishNotice confere e publica. refusal: por que não.
func (a *api) publishNotice(ctx context.Context, n store.UserNotice, hours int) (id int64, refusal string, err error) {
	n.Text = protocol.CleanText(n.Text)
	if err := protocol.CheckNotice(n.Text, n.Level); err != nil {
		return 0, err.Error(), nil
	}
	if !slices.Contains(noticeHours, hours) {
		return 0, "escolha até quando o aviso vale", nil
	}
	n.CreatedAt = a.now()
	n.Until = n.CreatedAt.Add(time.Duration(hours) * time.Hour)
	open, err := a.store.ActiveUserNotices(ctx, n.CreatedAt)
	switch {
	case err != nil:
		return 0, "", err
	case len(open) >= noticesOpen:
		return 0, fmt.Sprintf("já há %d avisos valendo: encerre um antes", len(open)), nil
	case slices.ContainsFunc(open, func(o store.UserNotice) bool { return o.Text == n.Text && o.Building == n.Building }):
		return 0, "este aviso já está valendo", nil
	}
	if n.Building != "" {
		all, err := a.fleetEquip(ctx)
		if err != nil {
			return 0, "", err
		}
		if !slices.ContainsFunc(all, func(e equip) bool { return e.Asset.Building == n.Building }) {
			return 0, "nenhum computador está nesse prédio", nil
		}
	}
	id, err = a.store.AddUserNotice(ctx, n)
	return id, "", err
}

func noticeSpan(h int) string {
	switch {
	case h == 1:
		return "1 hora"
	case h <= 24:
		return fmt.Sprintf("%d horas", h)
	}
	return fmt.Sprintf("%d dias", h/24)
}

func noticeScope(building string) string {
	if building == "" {
		return "todos os computadores"
	}
	return texto.PlaceName(building)
}

func noticeAudit(id int64, text, building string) string {
	return fmt.Sprintf("aviso %d · %s · %s", id, noticeScope(building), texto.Clip(strings.Join(strings.Fields(text), " "), 200))
}

type noticeRow struct {
	store.UserNotice
	When, UntilText, Scope, State, Class string
	Open                                 bool
}

type noticesView struct {
	pageBase
	Rows      []noticeRow
	Buildings []optView
	Hours     []durationOption
	Text      string // vem de um pedido parecido, ou do que não foi aceito
	Building  string
	Level     string
	MaxText   int
	HelpOn    bool
}

// noticesPage: GET /painel/avisos (texto e predio preenchem o formulário).
func (a *api) noticesPage(w http.ResponseWriter, r *http.Request) {
	ctx, q := r.Context(), r.URL.Query()
	v := noticesView{pageBase: a.base(r, "Avisos para quem usa os computadores", "atendimento"), MaxText: protocol.MaxNoticeText, HelpOn: a.helpOn(),
		Text: texto.Clip(protocol.CleanText(q.Get("texto")), protocol.MaxNoticeText), Building: texto.Clip(q.Get("predio"), 200), Level: q.Get("nivel")}
	if v.Level != protocol.NoticeInfo {
		v.Level = protocol.NoticeWarn
	}
	list, err := a.store.UserNotices(ctx, 50)
	if err != nil {
		a.internalError(w, r, "ler os avisos da TI", err)
		return
	}
	now := a.now()
	for _, n := range list {
		row := noticeRow{UserNotice: n, When: a.stamp(n.CreatedAt), UntilText: a.stamp(n.Until), Scope: noticeScope(n.Building), Open: n.Active(now), State: "venceu", Class: "expirado"}
		switch {
		case row.Open:
			row.State, row.Class = "valendo", "entregue"
		case n.EndedAt != nil:
			row.State = "encerrado por " + n.EndedBy
		}
		v.Rows = append(v.Rows, row)
	}
	if v.Admin {
		all, err := a.fleetEquip(ctx)
		if err != nil {
			a.internalError(w, r, "listar os prédios", err)
			return
		}
		seen := map[string]bool{}
		for _, e := range all {
			if b := e.Asset.Building; b != "" && !seen[b] {
				seen[b] = true
				v.Buildings = append(v.Buildings, optView{Value: b, Label: texto.PlaceName(b), Selected: b == v.Building})
			}
		}
		slices.SortFunc(v.Buildings, func(x, y optView) int { return cmp.Compare(x.Label, y.Label) })
		for _, h := range noticeHours {
			v.Hours = append(v.Hours, durationOption{Minutes: h, Label: noticeSpan(h)})
		}
	}
	switch {
	case q.Get("erro") != "":
		v.Error = "Nada foi publicado: " + shortError(q.Get("erro"), 200) + "."
	case q.Get("feito") == "publicado":
		v.Flash = "Aviso publicado. Quem abrir a Central já vê; o balão perto do relógio sai em até 15 minutos."
	case q.Get("feito") == "encerrado":
		v.Flash = "Aviso encerrado: some da Central na próxima consulta."
	}
	a.render(w, r, http.StatusOK, "avisos", v)
}

// noticePublishAction: POST /painel/avisos/publicar (texto, nivel, predio, horas).
func (a *api) noticePublishAction(w http.ResponseWriter, r *http.Request, s panel.Session) {
	r.Body = http.MaxBytesReader(w, r.Body, 32<<10)
	if err := r.ParseForm(); err != nil {
		http.Error(w, "formulário inválido", http.StatusBadRequest)
		return
	}
	hours, _ := strconv.Atoi(r.PostFormValue("horas"))
	n := store.UserNotice{Text: r.PostFormValue("texto"), Level: r.PostFormValue("nivel"), Building: r.PostFormValue("predio"), CreatedBy: s.Username}
	id, refusal, err := a.publishNotice(r.Context(), n, hours)
	if err != nil {
		a.internalError(w, r, "publicar o aviso", err)
		return
	}
	if refusal != "" {
		u := url.Values{"erro": {refusal}, "texto": {texto.Clip(n.Text, protocol.MaxNoticeText)}, "predio": {n.Building}, "nivel": {n.Level}}
		http.Redirect(w, r, "/painel/avisos?"+u.Encode(), http.StatusSeeOther)
		return
	}
	a.logger.Info("aviso da TI publicado", "aviso", id, "predio", n.Building, "horas", hours, "username", s.Username, "request_id", RequestID(r.Context()))
	a.audit(r, s, "aviso.publicar", strconv.FormatInt(id, 10), noticeAudit(id, n.Text, n.Building))
	http.Redirect(w, r, "/painel/avisos?feito=publicado", http.StatusSeeOther)
}

// noticeEndAction: POST /painel/avisos/{id}/encerrar.
func (a *api) noticeEndAction(w http.ResponseWriter, r *http.Request, s panel.Session) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id < 1 {
		http.NotFound(w, r)
		return
	}
	ok, err := a.store.EndUserNotice(r.Context(), id, s.Username, a.now())
	if err != nil {
		a.internalError(w, r, "encerrar o aviso", err)
		return
	}
	if ok {
		a.audit(r, s, "aviso.encerrar", strconv.FormatInt(id, 10), fmt.Sprintf("aviso %d", id))
	}
	http.Redirect(w, r, "/painel/avisos?feito=encerrado", http.StatusSeeOther)
}

var _ = template.Must(pages.New("avisos").Parse(`{{template "topo" .}}
<h1>Avisos para quem usa os computadores</h1>
<p class="muted">Aparecem no topo da Central e num balão perto do relógio. Diga o que houve e quando volta: quem lê não precisa abrir um pedido. {{if .Tickets}}<a href="/painel/atendimento">Pedidos de ajuda</a>{{else}}Também: <a href="/painel/atendimento/guias">Como fazer</a> · <a href="/painel/atendimento/impressoras">Impressoras</a>{{end}}</p>
{{if .Admin}}<div class="card" id="publicar"><div class="card-cab"><h2>Publicar um aviso</h2></div><form class="formulario" method="post" action="/painel/avisos/publicar">
<div class="campo"><label for="av-texto">Texto</label><textarea id="av-texto" name="texto" rows="3" minlength="5" maxlength="{{.MaxText}}" required placeholder="Ex.: A internet do Anexo I caiu. A operadora já foi acionada; a previsão é voltar às 14h.">{{.Text}}</textarea></div>
<div class="campo"><label for="av-predio">Para quem</label><select id="av-predio" name="predio"><option value="">todos os computadores</option>{{range .Buildings}}<option value="{{.Value}}"{{if .Selected}} selected{{end}}>{{.Label}}</option>{{end}}</select></div>
<div class="campo"><label for="av-nivel">Tipo</label><select id="av-nivel" name="nivel"><option value="atencao"{{if eq .Level "atencao"}} selected{{end}}>algo fora do ar</option><option value="info"{{if eq .Level "info"}} selected{{end}}>informação</option></select></div>
<div class="campo"><label for="av-horas">Some sozinho em</label><select id="av-horas" name="horas">{{range .Hours}}<option value="{{.Minutes}}"{{if eq .Minutes 4}} selected{{end}}>{{.Label}}</option>{{end}}</select></div>
<p class="acoes"><button type="submit">Publicar</button></p></form></div>{{end}}
<div class="card">{{if .Rows}}<div class="tabela"><table><thead><tr><th>Aviso</th><th>Para quem</th><th>Publicado</th><th>Até</th><th>Situação</th>{{if .Admin}}<th></th>{{end}}</tr></thead><tbody>
{{range .Rows}}<tr><td class="col-texto"><span class="help-texto">{{.Text}}</span></td><td>{{.Scope}}</td><td class="nowrap">{{.When}}<br><small class="muted">{{.CreatedBy}}</small></td><td class="nowrap">{{.UntilText}}</td><td><span class="job {{.Class}}">{{.State}}</span></td>
{{if $.Admin}}<td>{{if .Open}}<form method="post" action="/painel/avisos/{{.ID}}/encerrar"><button class="perigo" type="submit">Encerrar</button></form>{{end}}</td>{{end}}</tr>{{end}}</tbody></table></div>
{{else}}<p class="vazio"><strong>Nenhum aviso ainda</strong>{{if .Admin}}Publique o primeiro acima.{{else}}Um administrador publica.{{end}}</p>{{end}}</div>
{{template "fim"}}`))

// --- Vários pedidos, um problema só ------------------------------------------------------

type clusterView struct {
	Text string
	Href string // o formulário do aviso, já preenchido
	IDs  []int64
	More int // pedidos além dos mostrados
	// Batch: responder a todos de uma vez.
	Batch string
}

// clusterShown: quantos pedidos o quadro cita.
const clusterShown = 8

// helpClusters: os pedidos parecidos da última hora, com o lugar de cada máquina.
func (a *api) helpClusters(list []helpdesk.Ticket, where map[string]equip) []helpdesk.Cluster {
	return helpdesk.Clusters(list, func(t helpdesk.Ticket) string {
		if e, ok := where[t.MachineID]; ok {
			return placeOf(e)
		}
		return ""
	}, a.now())
}

func clusterText(c helpdesk.Cluster) string {
	where := "em vários lugares"
	if c.Place != "" {
		where = "em " + c.Place
	}
	return fmt.Sprintf("%d pedidos de “%s” %s na última hora", len(c.IDs), protocol.HelpCategoryLabel(c.Category), where)
}

// buildingsByPlace: o prédio do patrimônio de cada lugar (a rede, sem patrimônio, não tem).
func buildingsByPlace(where map[string]equip) map[string]string {
	out := map[string]string{}
	for _, e := range where {
		if e.Asset.Building != "" {
			out[placeOf(e)] = e.Asset.Building
		}
	}
	return out
}

// clusterViews: o quadro da fila. O prédio só vai preenchido quando o lugar é um prédio.
func clusterViews(cs []helpdesk.Cluster, where map[string]equip) []clusterView {
	building := buildingsByPlace(where)
	var out []clusterView
	for _, c := range cs {
		u := url.Values{"nivel": {protocol.NoticeWarn}}
		if b := building[c.Place]; b != "" {
			u.Set("predio", b)
		}
		shown := min(len(c.IDs), clusterShown)
		out = append(out, clusterView{Text: clusterText(c), Href: "/painel/avisos?" + u.Encode(), IDs: c.IDs[:shown], More: len(c.IDs) - shown, Batch: batchHref(c.IDs)})
	}
	return out
}

// tgHelpClusters avisa no canal que os pedidos parecem um problema só: uma vez a cada 4 horas por
// assunto e lugar.
func (a *api) tgHelpClusters(ctx context.Context, c *telegram.Client, chat string) error {
	now := a.now()
	list, err := a.store.HelpTickets(ctx, store.HelpFilter{Since: now.Add(-helpdesk.ClusterWindow), Limit: 500})
	if err != nil || len(list) < 3 {
		return err
	}
	where, err := a.equipByID(ctx)
	if err != nil {
		return err
	}
	buildings := buildingsByPlace(where)
	for _, g := range a.helpClusters(list, where) {
		key := fmt.Sprintf("telegram:parecidos:%s|%s|%s-%d", g.Category, g.Place, now.UTC().Format("2006-01-02"), now.UTC().Hour()/4)
		sent, err := a.tgStateNow().sent.Sent(ctx, a.store, []string{key})
		if err != nil {
			return err
		}
		if sent[key] {
			continue
		}
		ids := make([]string, 0, len(g.IDs))
		for _, id := range g.IDs[:min(len(g.IDs), 12)] {
			ids = append(ids, fmt.Sprintf("nº %d", id))
		}
		text := telegram.Fmt("🧩 <b>Parece um problema só</b>\n%s: %s.\n\n", clusterText(g), strings.Join(ids, ", ")) +
			tgHint("Um aviso na Central conta que a TI já sabe, antes de o próximo pedido nascer.")
		kb := telegram.Keyboard{{a.tgNoticeButton("📣 Avisar todos", "", tgChannelTTL)}}
		if b := buildings[g.Place]; b != "" {
			kb = append(telegram.Keyboard{{a.tgNoticeButton("📣 Avisar "+texto.PlaceName(b), b, tgChannelTTL)}}, kb...)
		}
		if err := a.tgChannelSend(ctx, c, chat, text, kb, false); err != nil {
			return err
		}
		if err := a.tgStateNow().sent.Mark(ctx, a.store, []string{key}, now); err != nil {
			return err
		}
	}
	return nil
}

// --- No robô -----------------------------------------------------------------------------

const (
	tgNoticeNew  = "aviso-novo"     // publica para todos ou para um prédio (A), com texto e código
	tgNoticeEnd  = "aviso-encerrar" // encerra (ID), com código
	tgNoticePick = "aviso-predios"  // escolhe o prédio do aviso
)

// tgNoticeLabel: o que o robô diz que vai publicar.
func tgNoticeLabel(building string) string {
	return fmt.Sprintf("Aviso para %s, por %d horas", noticeScope(building), tgNoticeHours)
}

// tgNoticeButton: o botão que publica para todos (building vazio) ou para um prédio.
func (a *api) tgNoticeButton(text, building string, ttl time.Duration) telegram.Button {
	now := a.now()
	tok := a.tgStateNow().put(tgAction{Kind: tgNoticeNew, A: building, Label: tgNoticeLabel(building), Expires: now.Add(ttl)}, now)
	return telegram.Button{Text: telegram.ClipTo(text, 60), Data: "a:" + tok}
}

// tgNoticeBuildingsMax: quantos prédios cabem na lista do robô; os outros, pelo nome.
const tgNoticeBuildingsMax = 20

// tgNoticeBuildings: os prédios para o aviso, um botão cada, os de mais computadores na frente. q:
// parte do nome (/avisos anexo).
func (a *api) tgNoticeBuildings(ctx context.Context, c *telegram.Client, chat int64, q string) {
	all, err := a.fleetEquip(ctx)
	if err != nil {
		a.logger.Error("Telegram: prédios do aviso", "error", err)
		a.tgSend(ctx, c, chat, tgWarn("Não deu para ler os prédios agora; tente de novo em instantes."), nil)
		return
	}
	needle, count := guideSearch(strings.TrimSpace(q)), map[string]int{}
	for _, e := range all {
		if b := e.Asset.Building; b != "" && strings.Contains(guideSearch(texto.PlaceName(b)), needle) {
			count[b]++
		}
	}
	names := slices.SortedFunc(maps.Keys(count), func(x, y string) int { return cmp.Or(cmp.Compare(count[y], count[x]), cmp.Compare(x, y)) })
	if len(names) == 0 {
		text := "Nenhum computador tem prédio: importe o patrimônio no painel."
		if needle != "" {
			text = fmt.Sprintf("Nenhum prédio com “%s” no nome.", telegram.ClipTo(q, 60))
		}
		a.tgSend(ctx, c, chat, tgWarn(text), nil)
		return
	}
	h := telegram.HTML("📣 <b>Aviso para qual prédio?</b>\n")
	if n := len(names) - tgNoticeBuildingsMax; n > 0 {
		names = names[:tgNoticeBuildingsMax]
		h += telegram.Fmt("<i>Os %d com mais computadores. Os outros %d: /avisos e uma parte do nome.</i>\n", len(names), n)
	}
	var kb telegram.Keyboard
	for _, b := range names {
		kb = append(kb, []telegram.Button{a.tgNoticeButton(fmt.Sprintf("%s (%d)", texto.PlaceName(b), count[b]), b, tgListTTL)})
	}
	a.tgSend(ctx, c, chat, h, kb)
}

// tgNotices: /avisos.
func (a *api) tgNotices(ctx context.Context, c *telegram.Client, chat int64) {
	now := a.now()
	list, err := a.store.ActiveUserNotices(ctx, now)
	if err != nil {
		a.logger.Error("Telegram: avisos da TI", "error", err)
		a.tgSend(ctx, c, chat, tgWarn("Não deu para ler os avisos agora; tente de novo em instantes."), nil)
		return
	}
	h := telegram.HTML("📣 <b>Avisos na Central</b>\n")
	var kb telegram.Keyboard
	st := a.tgStateNow()
	if len(list) == 0 {
		h += "\nNenhum aviso valendo.\n"
	}
	for _, n := range list {
		h += telegram.Fmt("\n• <b>%s</b>, até %s:\n%s\n", noticeScope(n.Building), a.stamp(n.Until), n.Text)
		tok := st.put(tgAction{Kind: tgNoticeEnd, ID: n.ID, Label: "Encerrar o aviso: " + texto.Clip(n.Text, 120), Expires: now.Add(tgListTTL)}, now)
		kb = append(kb, []telegram.Button{{Text: telegram.ClipTo("Encerrar: "+n.Text, 60), Data: "a:" + tok}})
	}
	pick := st.put(tgAction{Kind: tgNoticePick, Label: "Escolher o prédio", Expires: now.Add(tgListTTL)}, now)
	kb = append(kb, []telegram.Button{a.tgNoticeButton("📣 Publicar para todos", "", tgListTTL)}, []telegram.Button{{Text: "🏢 Publicar para um prédio", Data: "m:" + pick}})
	h += "\n" + tgHint(fmt.Sprintf("Pelo robô, o aviso vale por %d horas. Para outro tempo, use Pedidos de ajuda › Avisos, no painel.", tgNoticeHours))
	a.tgSend(ctx, c, chat, h, kb)
}

// tgNoticeExecute: publicar ou encerrar, já com o código conferido.
func (a *api) tgNoticeExecute(ctx context.Context, l store.TelegramLink, act tgAction) string {
	if act.Kind == tgNoticeEnd {
		ok, err := a.store.EndUserNotice(ctx, act.ID, l.Username, a.now())
		switch {
		case err != nil:
			a.logger.Error("Telegram: encerrar o aviso", "error", err, "aviso", act.ID)
			return "Erro ao gravar; nada mudou. Tente no painel."
		case !ok:
			return "Nada mudou: o aviso já não valia."
		}
		a.auditTelegram(ctx, l.Username, l.Source, "aviso.encerrar", strconv.FormatInt(act.ID, 10), fmt.Sprintf("aviso %d · %s", act.ID, tgViaTelegram))
		return "Encerrado por " + l.Username + "."
	}
	id, refusal, err := a.publishNotice(ctx, store.UserNotice{Text: act.Note, Level: protocol.NoticeWarn, Building: act.A, CreatedBy: l.Username}, tgNoticeHours)
	switch {
	case err != nil:
		a.logger.Error("Telegram: publicar o aviso", "error", err)
		return "Erro ao gravar; nada foi publicado. Tente no painel."
	case refusal != "":
		return "Nada foi publicado: " + refusal + "."
	}
	a.auditTelegram(ctx, l.Username, l.Source, "aviso.publicar", strconv.FormatInt(id, 10), noticeAudit(id, act.Note, act.A)+" · "+tgViaTelegram)
	return fmt.Sprintf("Publicado por %s para %s, por %d horas. /avisos encerra antes.", l.Username, noticeScope(act.A), tgNoticeHours)
}
