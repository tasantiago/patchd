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
	"time"

	"github.com/tasantiago/patchd/internal/identity"
	"github.com/tasantiago/patchd/internal/panel"
)

// Quem tentou se registrar e não pôde (docs/registros-recusados.md): o cartão em Configuração › Agente diz quem, com qual token e por quê, e
// renova o token. O valor dele não muda: o instalador que já está na rede volta a servir, e quem esperava entra sozinho.

const (
	// refusedPerAddr: as recusas guardadas por endereço em 15 minutos; o resto fica só no log. Cada agente instalado tenta de 5 em 5 minutos, e
	// atrás do relé, ou de um NAT, todos têm o mesmo endereço.
	refusedPerAddr = 1000
	// refusedRecent: quem tentou há menos que isso ainda está à espera. Um fim de semana prolongado cabe.
	refusedRecent = 7 * 24 * time.Hour
	refusedNames  = 8
	refusedListed = 200
)

// noteRefused guarda a recusa para o painel e para os avisos. Falhar aqui não muda a resposta ao agente.
func (a *api) noteRefused(r *http.Request, m identity.NewMachine, err error) {
	var why *identity.RefusedError
	if !errors.As(err, &why) || a.limiter.take(a.now(), quota{"enr\x00" + limitAddr(remoteIP(r)), refusedPerAddr}) == 0 {
		return
	}
	x := identity.RefusedEnrollment{Computer: m.Keys.Computer(), TokenID: why.TokenID, Reason: why.Reason, Hostname: m.Evidence.Hostname,
		OSFamily: m.Evidence.OSFamily, AgentVersion: m.AgentVersion, ViaRelay: m.ViaRelay, LastAt: a.now().UTC()}
	if !x.ViaRelay {
		x.Address = remoteIP(r)
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), auditTimeout)
	defer cancel()
	if err := a.store.NoteRefusedEnrollment(ctx, x); err != nil {
		a.logger.Error("registro recusado não guardado", "error", err, "request_id", RequestID(r.Context()))
	}
}

// renewForm é o formulário de renovar um token.
type renewForm struct {
	ID            int64
	TTLs          []hourOption
	More, MaxUses int
	Single        bool // de uso único: não há quantidade a escolher
}

type refusedRow struct {
	Name, System, From, Why, Agent, First, Last string
	Tries                                       int
}

// refusedGroup são os computadores recusados com o mesmo token.
type refusedGroup struct {
	ID                                int64 // do token; zero: o servidor não o conhece
	Title, State, Names, Last, Advice string
	N, More                           int
	Renewed                           bool // o token já vale: é só esperar
	Renew                             *renewForm
	Rows                              []refusedRow
}

// canRenew: o token aceita prazo novo. O revogado não volta, e o do relé já usado também não: é de uso único.
func canRenew(t identity.EnrollmentToken) bool {
	return t.RevokedAt == nil && (!t.Relay || t.Uses == 0)
}

// renewTTLs: as validades de quem renova. O token que a porta da internet aceita tem vida curta.
func renewTTLs(t identity.EnrollmentToken) (list []int, usual int) {
	if t.Relay || t.Both {
		return []int{24, 72, relayTokenMaxHours}, relayTokenMaxHours
	}
	return []int{24, 72, 168, 720, 0}, 720
}

// renewal monta o formulário. waiting: quantos computadores esperam por este token.
func renewal(t identity.EnrollmentToken, waiting int) *renewForm {
	if !t.Renewable() {
		return nil
	}
	ttls, usual := renewTTLs(t)
	f := &renewForm{ID: t.ID, TTLs: tokenHours(ttls, usual), MaxUses: panelTokenMaxUses, Single: t.Relay}
	f.More = renewUses(t, waiting)
	return f
}

// renewUses: para quantos computadores mais o token vale, quando ninguém diz outra coisa. O que não tinha limite (0) continua assim.
func renewUses(t identity.EnrollmentToken, waiting int) int {
	if t.MaxUses == 0 {
		return 0
	}
	return min(max(1, waiting, t.MaxUses-t.Uses), panelTokenMaxUses)
}

// refusedGroups junta por token quem não conseguiu se registrar, do que tentou por último para trás.
func (a *api) refusedGroups(list []identity.RefusedEnrollment, tokens []identity.EnrollmentToken) []refusedGroup {
	byID := make(map[int64]identity.EnrollmentToken, len(tokens))
	for _, t := range tokens {
		byID[t.ID] = t
	}
	type key struct {
		token int64
		port  bool // recusado pela porta por onde veio, e não pelo token
	}
	var order []key
	groups := map[key][]identity.RefusedEnrollment{}
	for _, r := range list {
		k := key{r.TokenID, r.Reason == identity.RefusedPort}
		if groups[k] == nil {
			order = append(order, k)
		}
		groups[k] = append(groups[k], r)
	}
	now := a.now()
	out := make([]refusedGroup, 0, len(order))
	for _, k := range order {
		rows := groups[k]
		g := refusedGroup{N: len(rows), Last: ago(now.Sub(rows[0].LastAt)), Names: refusedNamesText(rows)}
		for i, r := range rows {
			if i == refusedListed {
				g.More = len(rows) - i
				break
			}
			from := r.Address
			if r.ViaRelay {
				from = "pelo relé"
			}
			g.Rows = append(g.Rows, refusedRow{Name: refusedLabel(r), System: refusedSystem(r.OSFamily), From: dash(from), Why: refusedWhy(r.Reason), Agent: dash(r.AgentVersion),
				First: a.stamp(r.FirstAt), Last: ago(now.Sub(r.LastAt)), Tries: r.Tries})
		}
		t, known := byID[k.token]
		g.describe(a, t, known, k.port, now)
		out = append(out, g)
	}
	return out
}

// describe diz o que houve com o token e o que fazer.
func (g *refusedGroup) describe(a *api, t identity.EnrollmentToken, known, port bool, now time.Time) {
	if !known {
		g.Title, g.State = "Um token que este servidor não conhece", "desconhecido"
		g.Advice = "O instalador é de outro servidor, ou o token foi digitado errado. Crie um token aqui, baixe o instalador e use-o nestes computadores."
		return
	}
	g.ID, g.Title = t.ID, tokenTitle(t)
	const another = "crie outro token, baixe o instalador de novo e troque o arquivo."
	st := t.Status(now)
	switch {
	case port && t.Relay:
		g.State, g.Advice = "só vale fora da rede, pelo relé", "Estes computadores estão dentro da rede. Use neles o instalador de um token comum."
	case port:
		g.State, g.Advice = "só vale dentro da rede", "Estes computadores estão fora, pelo relé. Crie um token que valha também pelo relé e use neles o instalador dele."
	case st == identity.RefusedRevoked:
		g.State, g.Advice = "revogado em "+a.stamp(*t.RevokedAt), "Um token revogado não volta: "+another+" Se ninguém deveria estar usando este, veja abaixo de onde os pedidos vêm."
	case !t.Renewable():
		g.State, g.Advice = "já usado", "O token do relé serve para um computador só: "+another
	case st == identity.RefusedExpired:
		g.State = "venceu em " + a.stamp(t.ExpiresAt)
	case st == identity.RefusedUsedUp:
		g.State = fmt.Sprintf("já registrou %s", countOf(t.MaxUses, "o computador que podia", "os %d computadores que podia"))
	default:
		g.State, g.Renewed = "valendo", true
	}
	switch {
	case g.Renewed:
		g.Advice = "O token voltou a valer. O Windows que já tem o agente instalado entra sozinho em até 5 minutos, se estiver ligado; os outros, quando o instalador rodar de novo."
	case g.Advice == "":
		g.Renew = renewal(t, g.N)
		g.Advice = "Renove o token, sem trocar o instalador: o Windows que já tem o agente instalado entra sozinho em até 5 minutos, e os outros, quando o instalador rodar de novo."
	}
}

// leftText: quanto falta, como se diz.
func leftText(d time.Duration) string {
	if days := int(d.Hours() / 24); days > 0 {
		return countOf(days, "1 dia", "%d dias")
	}
	return "menos de um dia"
}

func countOf(n int, one, many string) string {
	if n == 1 {
		return one
	}
	return fmt.Sprintf(many, n)
}

func refusedNamesText(rows []identity.RefusedEnrollment) string {
	var names []string
	for _, r := range rows[:min(len(rows), refusedNames)] {
		names = append(names, refusedLabel(r))
	}
	s := strings.Join(names, ", ")
	if n := len(rows) - len(names); n > 0 {
		s += fmt.Sprintf(" e mais %d", n)
	}
	return s
}

// refusedLabel é o nome do computador ou, sem ele, de onde o pedido veio.
func refusedLabel(r identity.RefusedEnrollment) string {
	return cmp.Or(r.Hostname, r.Address, "(sem nome)")
}

func refusedSystem(family string) string {
	return cmp.Or(map[string]string{"windows": "Windows", "linux": "Linux", "darwin": "macOS"}[family], "outro")
}

func refusedWhy(reason string) string {
	switch reason {
	case identity.RefusedUnknown:
		return "token desconhecido"
	case identity.RefusedExpired:
		return "token vencido"
	case identity.RefusedUsedUp:
		return "token esgotado"
	case identity.RefusedRevoked:
		return "token revogado"
	case identity.RefusedPort:
		return "o token não vale por onde ele veio"
	}
	return reason
}

// tokenHours: as validades de um token, com o zero dito como é.
func tokenHours(list []int, sel int) []hourOption {
	out := hourOptions(list, sel)
	for i := range out {
		if out[i].Hours == 0 {
			out[i].Label = "Sem vencimento"
		}
	}
	return out
}

// Os endereços e os recados da renovação.
const agentTab = "/painel/configuracao?aba=agente"

var renewProblems = map[string]string{
	"validade":   "Escolha a validade da lista.",
	"quantidade": fmt.Sprintf("Computadores: de 0 (sem limite) a %d.", panelTokenMaxUses),
	"token":      "Este token não pode ser renovado: ele foi revogado, já serviu ao único computador que podia ou não existe. Crie outro.",
}

// renewToken dá ao token prazo e quantidade novos, com o mesmo valor. more: para quantos computadores mais; 0: sem limite. problem diz, pela
// chave de renewProblems, por que não renovou.
func (a *api) renewToken(ctx context.Context, id int64, hours, more int) (r renewed, problem string, err error) {
	list, err := a.store.EnrollmentTokens(ctx)
	if err != nil {
		return r, "", err
	}
	i := slices.IndexFunc(list, func(t identity.EnrollmentToken) bool { return t.ID == id })
	if i < 0 || !list[i].Renewable() {
		return r, "token", nil
	}
	ttls, _ := renewTTLs(list[i])
	switch {
	case !slices.Contains(ttls, hours):
		return r, "validade", nil
	case more < 0 || more > panelTokenMaxUses:
		return r, "quantidade", nil
	case list[i].Relay: // de uso único
		more = 1
	}
	r.More = more
	if hours > 0 {
		r.Expires = a.now().Add(time.Duration(hours) * time.Hour).UTC()
	}
	ok, err := a.store.RenewEnrollmentToken(ctx, id, r.Expires, more)
	if err == nil && !ok {
		problem = "token"
	}
	return r, problem, err
}

// renewed é o que o token ganhou.
type renewed struct {
	Expires time.Time // zero: sem vencimento
	More    int       // zero: sem limite
}

// Detail: a renovação, na auditoria.
func (r renewed) Detail() string {
	s := fmt.Sprintf("mais %d computador(es)", r.More)
	if r.More == 0 {
		s = "sem limite de computadores"
	}
	return s + ", validade: " + tokenExpiry(r.Expires)
}

// renewTokenAction: POST /painel/configuracao/agente/token/{id}/renovar, só admin.
func (a *api) renewTokenAction(w http.ResponseWriter, r *http.Request, s panel.Session) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		http.NotFound(w, r)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxLoginBody)
	if err := r.ParseForm(); err != nil {
		http.Error(w, "formulário inválido", http.StatusBadRequest)
		return
	}
	hours, err := strconv.Atoi(r.PostFormValue("validade"))
	if err != nil {
		hours = -1
	}
	more := 1
	if v := r.PostForm["mais"]; len(v) > 0 { // o do relé não pergunta
		if more, err = strconv.Atoi(v[0]); err != nil {
			more = -1
		}
	}
	got, problem, err := a.renewToken(r.Context(), id, hours, more)
	switch {
	case err != nil:
		a.internalError(w, r, "renovar token", err)
		return
	case problem != "":
		http.Redirect(w, r, agentTab+"&renovar-erro="+problem, http.StatusSeeOther)
		return
	}
	a.logger.Info("token de registro renovado pelo painel", "token_id", id, "mais", got.More, "expires_at", got.Expires.Format(time.RFC3339), "username", s.Username, "request_id", RequestID(r.Context()))
	a.audit(r, s, "token.renovar", fmt.Sprintf("token %d", id), got.Detail())
	http.Redirect(w, r, fmt.Sprintf("%s&renovado=%d", agentTab, id), http.StatusSeeOther)
}

// clearRefusedAction: POST /painel/configuracao/agente/recusados/limpar, só admin.
func (a *api) clearRefusedAction(w http.ResponseWriter, r *http.Request, s panel.Session) {
	n, err := a.store.ClearRefusedEnrollments(r.Context())
	if err != nil {
		a.internalError(w, r, "limpar os registros recusados", err)
		return
	}
	a.audit(r, s, "token.recusados_limpar", "", fmt.Sprintf("%d computador(es)", n))
	http.Redirect(w, r, agentTab+"&recusados=limpa", http.StatusSeeOther)
}

func refusedFlash(q url.Values, v *pageBase) {
	switch {
	case q.Has("renovado"):
		v.Flash = fmt.Sprintf("Token %s renovado, com o mesmo valor: o instalador que já está na rede serve de novo. O Windows que já tem o agente entra sozinho em até 5 minutos.", numOnly(q.Get("renovado")))
	case q.Has("renovar-erro"):
		v.Error = cmp.Or(renewProblems[q.Get("renovar-erro")], renewProblems["token"])
	case q.Get("recusados") == "limpa":
		v.Flash = "Lista limpa. Quem ainda tenta se registrar volta para ela em minutos."
	}
}

// refusedSignal: na página inicial de quem administra, quantos computadores esperam por um token que não vale mais.
func (a *api) refusedSignal(ctx context.Context) (dashboardSignal, error) {
	n, err := a.refusedNow(ctx)
	return dashboardSignal{Label: "Computadores que não conseguem se registrar", Detail: "O token do instalador venceu, acabou ou foi revogado.", N: n, Href: agentTab + "#recusados", Color: "atencao"}, err
}

// refusedNow: quantos computadores tentaram se registrar nos últimos dias e não puderam.
func (a *api) refusedNow(ctx context.Context) (n int, err error) {
	list, err := a.store.RefusedEnrollments(ctx)
	for _, r := range list {
		if a.now().Sub(r.LastAt) < refusedRecent {
			n++
		}
	}
	return n, err
}

const refusedCSS = `
.recusa+.recusa{border-top:1px solid var(--borda);margin-top:1.1rem;padding-top:.4rem}.recusa details{margin:.6rem 0}
`

var _ = template.Must(pages.New("recusados").Parse(`{{with .Refused}}<div class="card" id="recusados"><div class="card-cab"><h2>Computadores que não conseguem se registrar</h2>
<form class="inline" method="post" action="/painel/configuracao/agente/recusados/limpar"><button class="sec" type="submit">Limpar a lista</button></form></div>
{{range .}}<div class="recusa"><h3>{{.Title}} <span class="estado {{if .Renewed}}em_dia{{else}}faltando{{end}}">{{.State}}</span></h3>
<p><b>{{.N}} computador{{if gt .N 1}}es{{end}}</b>: {{.Names}}. Última tentativa {{.Last}}.</p>
<p>{{.Advice}}</p>{{with .Renew}}{{template "renovar-token" .}}{{end}}
<details><summary>{{if gt .N 1}}Ver os computadores{{else}}Ver o computador{{end}}</summary><div class="tabela"><table><thead><tr><th>Computador</th><th>Sistema</th><th>De onde</th><th>Motivo</th><th>Agente</th><th>Desde</th><th>Última tentativa</th><th>Tentativas</th></tr></thead>
<tbody>{{range .Rows}}<tr><td><b>{{.Name}}</b></td><td>{{.System}}</td><td><code>{{.From}}</code></td><td>{{.Why}}</td><td>{{.Agent}}</td><td class="nowrap">{{.First}}</td><td class="nowrap">{{.Last}}</td><td class="num">{{.Tries}}</td></tr>{{end}}</tbody></table></div>
{{if .More}}<p class="muted">e mais {{.More}}.</p>{{end}}</details></div>{{end}}
<p class="muted">O nome e o endereço são o que cada computador disse de si. Quem se registra sai da lista sozinho; quem para de tentar, em 30 dias.</p></div>{{end}}`))

var _ = template.Must(pages.New("renovar-token").Parse(`<form class="lote" method="post" action="/painel/configuracao/agente/token/{{.ID}}/renovar">
<label>Vale por mais <select name="validade">{{range .TTLs}}<option value="{{.Hours}}"{{if .Selected}} selected{{end}}>{{.Label}}</option>{{end}}</select></label>
{{if not .Single}}<label>para mais <input class="num" type="number" name="mais" min="0" max="{{.MaxUses}}" value="{{.More}}" required> computadores <span class="muted">(0: sem limite)</span></label>{{end}}
<button type="submit">Renovar o token</button></form>`))
