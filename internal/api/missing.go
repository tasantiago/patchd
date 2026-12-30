package api

import (
	"cmp"
	"context"
	"fmt"
	"html/template"
	"net/http"
	"net/netip"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/tasantiago/patchd/internal/alerts"
	"github.com/tasantiago/patchd/internal/panel"
	"github.com/tasantiago/patchd/internal/posture"
	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/siem"
	"github.com/tasantiago/patchd/internal/store"
	"github.com/tasantiago/patchd/internal/telegram"
	"github.com/tasantiago/patchd/internal/texto"
)

// Computador roubado, perdido ou não localizado (docs/desaparecidos.md): quem atende marca, a
// página diz o que fazer agora e o que estava protegido, e o servidor passa a guardar de onde ele
// fala e avisa no canal. Nada é apagado nem travado à distância. Com o caso aberto a máquina não
// se aposenta (store.ErrMissing): a credencial deixaria de valer, e ela nunca mais daria sinal.

// missingFresh: por quanto tempo vale a lista das máquinas com caso aberto. O check-in a consulta
// sempre; o banco, uma vez a cada tanto (outro servidor no mesmo banco vê a marca nesse prazo).
const missingFresh = 30 * time.Second

type missingCache struct {
	mu  sync.Mutex
	at  time.Time
	ids map[string]bool
}

// missingStale faz a próxima consulta ler o banco: um caso abriu ou encerrou.
func (a *api) missingStale() {
	a.missing.mu.Lock()
	a.missing.at = time.Time{}
	a.missing.mu.Unlock()
}

// isMissing diz se a máquina tem um caso aberto. Com o banco falhando, vale a última lista lida.
func (a *api) isMissing(ctx context.Context, id string) (bool, error) {
	c := &a.missing
	c.mu.Lock()
	defer c.mu.Unlock()
	if now := a.now(); c.at.IsZero() || now.Sub(c.at) >= missingFresh || now.Before(c.at) {
		l, err := a.store.MissingCases(ctx, store.MissingFilter{Open: true, Limit: 5000})
		if err != nil {
			return c.ids[id], err
		}
		ids := make(map[string]bool, len(l))
		for _, m := range l {
			ids[m.MachineID] = true
		}
		c.ids, c.at = ids, now
	}
	return c.ids[id], nil
}

// noteMissing guarda de onde a máquina falou, se ela está desaparecida. É um extra do check-in:
// a falha vai para o log e ele segue; o próximo contato guarda.
func (a *api) noteMissing(r *http.Request, id string, st *protocol.MachineState) {
	ctx := r.Context()
	open, err := a.isMissing(ctx, id)
	if err != nil {
		a.logger.Error("desaparecidos: ler os casos abertos", "machine_id", id, "error", err, "request_id", RequestID(ctx))
	}
	if !open {
		return
	}
	s := store.MissingSighting{Last: a.now(), Relay: viaRelay(ctx)}
	if !s.Relay { // pelo relé, o endereço é o do próprio relé
		s.Addr = remoteIP(r)
	}
	s.Net, s.People = sightingFacts(st)
	if err := a.store.AddMissingSighting(ctx, id, s); err != nil {
		a.logger.Error("desaparecidos: guardar de onde a máquina falou", "machine_id", id, "error", err, "request_id", RequestID(ctx))
		return
	}
	a.security(ctx, store.SecurityEvent{Action: siem.MissingSeen, MachineID: id, Remote: s.Addr, Detail: "rede " + s.Net + "; com " + cmp.Or(s.People, "ninguém") + whichWay(r)})
	a.logger.Warn("computador desaparecido falou com o servidor", "machine_id", id, "pelo_rele", s.Relay, "endereco", s.Addr, "request_id", RequestID(ctx))
}

// sightingFacts: os endereços das placas e quem está com a sessão ativa. As redes que só existem
// dentro da máquina (contêiner, máquina virtual) só entram se não houver outra: a placa Wi-Fi com
// endereço aleatório tem a mesma marca.
func sightingFacts(st *protocol.MachineState) (network, people string) {
	if st == nil {
		return "", ""
	}
	addrs := func(local bool) (out []string) {
		for _, n := range st.Interfaces {
			if !n.Up || n.LocalMAC != local {
				continue
			}
			for _, s := range n.IPv4 {
				p, err := netip.ParsePrefix(s)
				if err == nil && !p.Addr().IsLoopback() && !p.Addr().IsLinkLocalUnicast() && !slices.Contains(out, p.Addr().String()) {
					out = append(out, p.Addr().String())
				}
			}
		}
		slices.Sort(out)
		return out[:min(len(out), 4)]
	}
	l := addrs(false)
	if len(l) == 0 {
		l = addrs(true)
	}
	var who []string
	for _, u := range st.Users {
		if n := personText(u); u.Active && !slices.Contains(who, n) {
			who = append(who, n)
		}
	}
	slices.Sort(who)
	return strings.Join(l, ", "), texto.Clip(strings.Join(who[:min(len(who), 5)], ", "), 300)
}

func personText(u protocol.LoggedUser) string {
	if u.DisplayName != "" {
		return u.DisplayName + " (" + u.Account + ")"
	}
	return u.Account
}

var missingKinds = []struct{ ID, Label string }{
	{store.MissingStolen, "Roubado ou furtado"}, {store.MissingLost, "Perdido"}, {store.MissingUnfound, "Não localizado (conferência do patrimônio)"},
}

func missingLabel(kind string) string {
	for _, k := range missingKinds {
		if k.ID == kind {
			return strings.TrimSuffix(k.Label, " (conferência do patrimônio)")
		}
	}
	return kind
}

// minCloseNote: encerrar pede o que aconteceu.
const minCloseNote = 3

func missingText(s string, least int) (string, string) {
	s = protocol.CleanText(s)
	if least == 0 && s == "" {
		return s, ""
	}
	if err := protocol.CheckSuggestionText(s, max(least, 1), store.MaxMissingNote, true); err != nil {
		return s, "o texto: " + err.Error()
	}
	return s, ""
}

// openMissing confere e abre o caso. refusal: por que não.
func (a *api) openMissing(ctx context.Context, id, kind, note, by string) (caseID int64, refusal string, err error) {
	if !slices.ContainsFunc(missingKinds, func(k struct{ ID, Label string }) bool { return k.ID == kind }) {
		return 0, "diga se foi roubado, perdido ou não localizado", nil
	}
	note, refusal = missingText(note, 0)
	if refusal != "" {
		return 0, refusal, nil
	}
	caseID, ok, err := a.store.OpenMissingCase(ctx, store.MissingCase{MachineID: id, Kind: kind, Note: note, OpenedAt: a.now(), OpenedBy: by})
	if err == nil && !ok {
		return 0, "este computador já está marcado, ou não está mais no parque", nil
	}
	a.missingStale()
	return caseID, "", err
}

func missingAudit(c store.MissingCase, note string) string {
	d := fmt.Sprintf("caso %d · %s", c.ID, missingLabel(c.Kind))
	if note = strings.Join(strings.Fields(note), " "); note != "" {
		d += " · " + texto.Clip(note, 300)
	}
	return d
}

// missingOpenAction: POST /painel/maquinas/{id}/desaparecido (tipo, nota).
func (a *api) missingOpenAction(w http.ResponseWriter, r *http.Request, s panel.Session) {
	id := r.PathValue("id")
	if !machineIDPattern.MatchString(id) {
		http.NotFound(w, r)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 32<<10)
	if err := r.ParseForm(); err != nil {
		http.Error(w, "formulário inválido", http.StatusBadRequest)
		return
	}
	kind, note := r.PostFormValue("tipo"), r.PostFormValue("nota")
	n, refusal, err := a.openMissing(r.Context(), id, kind, note, s.Username)
	if err != nil {
		a.internalError(w, r, "marcar o computador como desaparecido", err)
		return
	}
	if refusal != "" {
		http.Redirect(w, r, machinePath(id)+"?"+url.Values{"desaparecido-erro": {refusal}}.Encode(), http.StatusSeeOther)
		return
	}
	a.logger.Warn("computador marcado como desaparecido", "machine_id", id, "caso", n, "tipo", kind, "username", s.Username, "request_id", RequestID(r.Context()))
	a.audit(r, s, "desaparecido.abrir", id, missingAudit(store.MissingCase{ID: n, Kind: kind}, note))
	http.Redirect(w, r, fmt.Sprintf("%s/%d?feito=aberto", missingHref, n), http.StatusSeeOther)
}

// missingCase: o caso pelo número. ok: existe.
func (a *api) missingCase(ctx context.Context, id int64) (store.MissingCase, bool, error) {
	l, err := a.store.MissingCases(ctx, store.MissingFilter{ID: id})
	if err != nil || id < 1 || len(l) == 0 {
		return store.MissingCase{}, false, err
	}
	return l[0], true, nil
}

// machineMissing: o caso aberto da máquina (nil: nenhum).
func (a *api) machineMissing(ctx context.Context, id string) (*store.MissingCase, error) {
	l, err := a.store.MissingCases(ctx, store.MissingFilter{MachineID: id, Open: true, Limit: 1})
	if err != nil || len(l) == 0 {
		return nil, err
	}
	return &l[0], nil
}

// missingCloseAction: POST /painel/desaparecidos/{id}/encerrar (nota).
func (a *api) missingCloseAction(w http.ResponseWriter, r *http.Request, s panel.Session) {
	n, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	c, ok, err := a.missingCase(r.Context(), n)
	if err != nil {
		a.internalError(w, r, "ler o caso", err)
		return
	}
	if !ok {
		http.NotFound(w, r)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 32<<10)
	if err := r.ParseForm(); err != nil {
		http.Error(w, "formulário inválido", http.StatusBadRequest)
		return
	}
	back := fmt.Sprintf("%s/%d?", missingHref, n)
	note, refusal := missingText(r.PostFormValue("nota"), minCloseNote)
	if refusal != "" {
		http.Redirect(w, r, back+url.Values{"erro": {refusal}}.Encode(), http.StatusSeeOther)
		return
	}
	closed, err := a.store.CloseMissingCase(r.Context(), n, s.Username, note, a.now())
	if err != nil {
		a.internalError(w, r, "encerrar o caso", err)
		return
	}
	if closed {
		a.missingStale()
		a.audit(r, s, "desaparecido.encerrar", c.MachineID, missingAudit(c, note))
	}
	http.Redirect(w, r, back+"feito=encerrado", http.StatusSeeOther)
}

const missingHref = "/painel/desaparecidos"

type missingRow struct {
	store.MissingCase
	Name, Href, KindLabel, Local, Asset string
	Since, Seen, Closed                 string
	Open                                bool
}

func (a *api) missingRow(c store.MissingCase, e equip) missingRow {
	r := missingRow{MissingCase: c, Name: cmp.Or(e.Name, short(c.MachineID)), Href: fmt.Sprintf("%s/%d", missingHref, c.ID), KindLabel: missingLabel(c.Kind),
		Local: e.localText(), Asset: e.Asset.Tombo, Since: a.stamp(c.OpenedAt), Seen: "nenhum sinal", Open: c.ClosedAt == nil}
	if !c.LastSeen.IsZero() {
		r.Seen = ago(a.now().Sub(c.LastSeen)) + " (" + a.stamp(c.LastSeen) + ")"
	}
	if c.ClosedAt != nil {
		r.Closed = a.stamp(*c.ClosedAt)
	}
	return r
}

type missingListView struct {
	pageBase
	Open, Closed []missingRow
}

// missingListPage: GET /painel/desaparecidos.
func (a *api) missingListPage(w http.ResponseWriter, r *http.Request) {
	v := missingListView{pageBase: a.base(r, "Computadores desaparecidos", "desaparecidos")}
	l, err := a.store.MissingCases(r.Context(), store.MissingFilter{Limit: 200})
	if err != nil {
		a.internalError(w, r, "ler os desaparecidos", err)
		return
	}
	var where map[string]equip
	if len(l) > 0 {
		if where, err = a.equipByID(r.Context()); err != nil {
			a.internalError(w, r, "ler o inventário", err)
			return
		}
	}
	for _, c := range l {
		if row := a.missingRow(c, where[c.MachineID]); row.Open {
			v.Open = append(v.Open, row)
		} else {
			v.Closed = append(v.Closed, row)
		}
	}
	a.render(w, r, http.StatusOK, "desaparecidos", v)
}

// protection: uma defesa do computador, do que se sabia dele no último contato.
type protection struct{ Label, Text, Class string }

type missingStep struct{ Title, Text string }

type sightingRow struct {
	store.MissingSighting
	FirstText, LastText, Where string
}

type missingView struct {
	pageBase
	Row        missingRow
	Contact    string // o último contato, desaparecido ou não
	Facts      []paramRow
	Protection []protection
	Checked    string // quando a segurança foi conferida
	Steps      []missingStep
	Sightings  []sightingRow
	RelayHint  string
	MaxNote    int
	MinNote    int
}

// missingPage: GET /painel/desaparecidos/{id}: o que fazer, o que estava protegido, os dados do
// equipamento para o boletim e de onde ele falou.
func (a *api) missingPage(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	n, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	c, ok, err := a.missingCase(ctx, n)
	if err != nil {
		a.internalError(w, r, "ler o caso", err)
		return
	}
	if !ok {
		http.NotFound(w, r)
		return
	}
	where, err := a.equipByID(ctx)
	if err != nil {
		a.internalError(w, r, "ler o inventário", err)
		return
	}
	e := where[c.MachineID]
	v := missingView{pageBase: a.base(r, "", "desaparecidos"), Row: a.missingRow(c, e), Contact: "nunca", MaxNote: store.MaxMissingNote, MinNote: minCloseNote}
	v.Title = v.Row.Name + ": " + strings.ToLower(v.Row.KindLabel)
	if !e.LastSeen.IsZero() {
		v.Contact = a.stamp(e.LastSeen)
	}
	host, _, err := a.store.HostState(ctx, c.MachineID)
	if err != nil {
		a.internalError(w, r, "ler o estado da máquina", err)
		return
	}
	inv, _, err := a.store.LatestInventory(ctx, c.MachineID)
	if err != nil {
		a.internalError(w, r, "ler o inventário da máquina", err)
		return
	}
	people := lastPeople(host.State)
	v.Facts = missingFacts(e, inv, host.State, people)
	var results []posture.Result
	p, has, err := a.store.Posture(ctx, c.MachineID)
	if err != nil {
		a.internalError(w, r, "ler a segurança da máquina", err)
		return
	}
	if has {
		results, v.Checked = posture.Evaluate(p.Data, postureMachine(p.Data.OS, inv.Hardware), a.posturePolicy()), a.stamp(p.SeenAt)
	}
	disk := posture.Unknown
	v.Protection, disk = missingProtection(results, inv.Hardware)
	v.Steps = missingSteps(c.Kind, people, disk)
	l, err := a.store.MissingSightings(ctx, store.SightingFilter{CaseID: n})
	if err != nil {
		a.internalError(w, r, "ler de onde a máquina falou", err)
		return
	}
	for _, s := range l {
		if s.Relay {
			v.RelayHint = alerts.RelayHint
		}
		v.Sightings = append(v.Sightings, sightingRow{s, a.stamp(s.First), a.stamp(s.Last), alerts.SightingText(s)})
	}
	switch q := r.URL.Query(); {
	case q.Get("erro") != "":
		v.Error = "O caso continua aberto: " + shortError(q.Get("erro"), 200) + "."
	case q.Get("feito") == "aberto" && v.Row.Open:
		v.Flash = "Marcado. Se este computador falar com o servidor, o canal avisa com o endereço e quem está usando."
	case q.Get("feito") == "encerrado" && !v.Row.Open:
		v.Flash = "Caso encerrado. O que foi guardado continua aqui."
	}
	a.render(w, r, http.StatusOK, "desaparecido", v)
}

// lastPeople: quem estava conectado no último contato.
func lastPeople(st *protocol.MachineState) (out []string) {
	if st == nil {
		return nil
	}
	for _, u := range st.Users {
		if n := personText(u); !slices.Contains(out, n) {
			out = append(out, n)
		}
	}
	return out
}

// missingFacts: o que o boletim de ocorrência e o seguro pedem.
func missingFacts(e equip, inv protocol.InventoryReport, st *protocol.MachineState, people []string) []paramRow {
	rows := []paramRow{{Label: "Nome", Value: e.Name}, {Label: "Patrimônio", Value: e.Asset.Tombo, Mono: true}, {Label: "Descrição", Value: e.Asset.Description},
		{Label: "Local", Value: e.localText()}, {Label: "Unidade", Value: e.Asset.Unit}}
	if hw := inv.Hardware; hw != nil {
		rows = append(rows, paramRow{Label: "Fabricante e modelo", Value: texto.Model(hw.Manufacturer, hw.Model)},
			paramRow{Label: "Categoria", Value: category(hw.Manufacturer, hw.Model, hw.ChassisType)},
			paramRow{Label: "Número de série", Value: serialText(hw.SerialNumber), Mono: true}, paramRow{Label: "UUID", Value: hw.UUID, Mono: true})
	}
	rows = append(rows, paramRow{Label: "Sistema", Value: strings.TrimSpace(inv.OS.Name + " " + inv.OS.Version)})
	if st != nil {
		var macs []string
		for _, n := range st.Interfaces {
			if n.MAC != "" && !n.LocalMAC && !slices.Contains(macs, n.MAC) {
				macs = append(macs, n.MAC)
			}
		}
		rows = append(rows, paramRow{Label: "Endereços físicos (MAC)", Value: strings.Join(macs[:min(len(macs), 6)], ", "), Mono: true},
			paramRow{Label: "Quem usava", Value: strings.Join(people, ", ")})
	}
	return params(rows...)
}

// missingChecks: as conferências que dizem se quem está com o computador chega aos arquivos.
var missingChecks = []string{posture.Encryption, posture.AutoLogon, posture.NoPassword, posture.Lock, posture.Boot}

func missingProtection(results []posture.Result, hw *protocol.Hardware) ([]protection, posture.Level) {
	var out []protection
	disk := posture.Unknown
	for _, id := range missingChecks {
		for _, r := range results {
			if r.Check.ID != id || r.Level == posture.NA {
				continue
			}
			if id == posture.Encryption {
				disk = r.Level
			}
			out = append(out, protection{r.Check.Label, cmp.Or(r.Detail, r.Level.Label()), string(r.Level)})
		}
	}
	if hw != nil && hw.Firmware != nil && hw.Firmware.AdminPassword != nil {
		p := protection{"Senha da BIOS", "definida", string(posture.OK)}
		if !*hw.Firmware.AdminPassword {
			p.Text, p.Class = "não definida: dá para ligar por um pen drive", string(posture.Warn)
		}
		out = append(out, p)
	}
	return out, disk
}

// missingSteps: o que fazer agora, na ordem.
func missingSteps(kind string, people []string, disk posture.Level) []missingStep {
	who := "de quem usava o computador"
	if len(people) > 0 {
		who = "de " + strings.Join(people[:min(len(people), 3)], ", ")
	}
	diskStep := missingStep{"Avise quem cuida da proteção de dados.", "Não se sabe se o disco estava cifrado: trate os arquivos deste computador como expostos."}
	switch disk {
	case posture.OK:
		diskStep = missingStep{"O disco estava cifrado.", "Sem a senha, os arquivos não abrem em outro computador. Registre isso no caso."}
	case posture.Bad, posture.Warn:
		diskStep = missingStep{"Avise quem cuida da proteção de dados.", "O disco não estava todo cifrado: quem está com o computador lê os arquivos que ficaram nele."}
	}
	keep := missingStep{"Não aposente o computador.", "A credencial dele deixaria de valer e ele nunca mais daria sinal. O patchd não deixa aposentar com o caso aberto."}
	if kind == store.MissingUnfound {
		return []missingStep{
			{"Fale com quem usava.", "Procure " + strings.TrimPrefix(who, "de ") + " e o último local. O endereço do último contato ajuda a achar o andar."},
			{"Se ele der sinal dentro da rede,", "o endereço mostra onde ele está ligado."}, keep}
	}
	steps := []missingStep{
		{"Troque a senha " + who + ".", "No diretório, com o encerramento das sessões: e-mail, VPN e arquivos na nuvem continuam abertos no computador."},
		{"Cancele o acesso remoto dele.", "O certificado ou o perfil da VPN deste computador, se houver."}, diskStep}
	if kind == store.MissingStolen {
		steps = append(steps, missingStep{"Registre o boletim de ocorrência.", "Os dados do equipamento estão abaixo, com o número de série."},
			missingStep{"Se ele der sinal, não aborde ninguém.", "Leve o horário e o endereço à segurança institucional ou à polícia."})
	}
	return append(steps, keep)
}

// missingBanner: a faixa no topo da página da máquina.
type missingBanner struct {
	Href, Text string
}

func (a *api) missingBanner(c store.MissingCase) *missingBanner {
	t := fmt.Sprintf("Marcado como %s em %s por %s. ", strings.ToLower(missingLabel(c.Kind)), a.stamp(c.OpenedAt), c.OpenedBy)
	if c.LastSeen.IsZero() {
		t += "Nenhum sinal desde então."
	} else {
		t += "Último sinal: " + ago(a.now().Sub(c.LastSeen)) + "."
	}
	return &missingBanner{Href: fmt.Sprintf("%s/%d", missingHref, c.ID), Text: t}
}

func init() {
	template.Must(pages.New("desaparecidos").Parse(`{{template "topo" .}}
<h1>{{.Title}}</h1>
<p class="muted">Roubados, perdidos ou não localizados. Se um deles falar com o servidor, de dentro ou de fora da rede, o canal avisa com o endereço e quem está usando.{{if .Support}} Para marcar um: abra o computador no <a href="/painel/inventario">Inventário</a>, aba Resumo, <b>Perdido ou roubado</b>.{{end}}</p>
<div class="card"><div class="card-cab"><h2>Em aberto <span class="muted">({{len .Open}})</span></h2></div>
{{if .Open}}<div class="tabela"><table><thead><tr><th>Computador</th><th>Caso</th><th>Patrimônio e local</th><th>Desde</th><th>Último sinal</th></tr></thead><tbody>
{{range .Open}}<tr><td><a href="{{.Href}}">{{.Name}}</a></td><td><span class="nivel-pill grave">{{.KindLabel}}</span></td><td>{{if .Asset}}<code>{{.Asset}}</code> {{end}}{{.Local}}</td><td class="nowrap">{{.Since}}<br><small class="muted">{{.OpenedBy}}</small></td><td>{{if .Sightings}}<b>{{.Seen}}</b><br><small class="muted">{{.Sightings}} lugar(es)</small>{{else}}<span class="muted">{{.Seen}}</span>{{end}}</td></tr>{{end}}</tbody></table></div>
{{else}}<p class="vazio"><strong>Nenhum computador desaparecido</strong>É assim que se quer.</p>{{end}}</div>
{{if .Closed}}<div class="card"><div class="card-cab"><h2>Encerrados</h2></div><div class="tabela"><table><thead><tr><th>Computador</th><th>Caso</th><th>Desde</th><th>Encerrado</th><th>O que aconteceu</th></tr></thead><tbody>
{{range .Closed}}<tr><td><a href="{{.Href}}">{{.Name}}</a></td><td>{{.KindLabel}}</td><td class="nowrap">{{.Since}}</td><td class="nowrap">{{.Closed}}<br><small class="muted">{{.ClosedBy}}</small></td><td class="col-texto"><span class="help-texto">{{.CloseNote}}</span></td></tr>{{end}}</tbody></table></div></div>{{end}}
{{template "fim"}}`))

	template.Must(pages.New("desaparecido").Parse(`{{template "topo" .}}
<header class="maq-cab"><div class="maq-id"><h1>{{.Row.Name}} <span class="nivel-pill {{if .Row.Open}}grave{{else}}ok{{end}}">{{.Row.KindLabel}}{{if not .Row.Open}} · encerrado{{end}}</span></h1>
<p class="muted">Caso nº {{.Row.ID}}, aberto em {{.Row.Since}} por {{.Row.OpenedBy}}. Último contato: {{.Contact}}.</p></div><div class="maq-acoes"><a class="btn" href="/painel/maquinas/{{.Row.MachineID}}">Página do computador</a></div></header>
{{if .Row.Note}}<p class="aviso nota-fixa">{{.Row.Note}}</p>{{end}}
{{if not .Row.Open}}<p class="aviso ok">Encerrado em {{.Row.Closed}} por {{.Row.ClosedBy}}: {{.Row.CloseNote}}</p>{{end}}
{{if .Row.Open}}<div class="card"><div class="card-cab"><h2>O que fazer agora</h2></div><ol class="roteiro">{{range .Steps}}<li><b>{{.Title}}</b> {{.Text}}</li>{{end}}</ol></div>{{end}}
<div class="card" id="sinais"><div class="card-cab"><h2>De onde ele falou</h2><span class="muted">desde que o caso abriu</span></div>
{{if .Sightings}}<div class="tabela"><table><thead><tr><th>Último contato</th><th>Desde</th><th>Contatos</th><th>De onde, e quem usava</th></tr></thead><tbody>
{{range .Sightings}}<tr><td class="nowrap">{{.LastText}}</td><td class="nowrap">{{.FirstText}}</td><td class="num">{{.Contacts}}</td><td class="col-texto">{{.Where}}</td></tr>{{end}}</tbody></table></div>
{{if .RelayHint}}<p class="muted">{{.RelayHint}}</p>{{end}}
{{else}}<p class="muted">Nenhum sinal. Ele só fala se for ligado, com internet, e com o patchd instalado: se o disco for apagado, o agente vai junto.</p>{{end}}</div>
<div class="grade2"><div class="card"><div class="card-cab"><h2>Dados do equipamento</h2></div><dl class="dados">{{range .Facts}}<dt>{{.Label}}</dt><dd>{{if .Mono}}<code>{{.Value}}</code>{{else}}{{.Value}}{{end}}</dd>{{end}}</dl></div>
<div class="card"><div class="card-cab"><h2>O que protegia os arquivos</h2>{{if .Checked}}<span class="muted">conferido em {{.Checked}}</span>{{end}}</div>
{{if .Protection}}<ul class="seg-itens">{{range .Protection}}<li><span class="nivel-pill {{.Class}}">{{.Label}}</span>{{.Text}}</li>{{end}}</ul>{{else}}<p class="muted">O agente deste computador não informou a segurança. Trate os arquivos como expostos.</p>{{end}}</div></div>
{{if and .Support .Row.Open}}<div class="card"><div class="card-cab"><h2>Encerrar o caso</h2></div><form class="formulario" method="post" action="/painel/desaparecidos/{{.Row.ID}}/encerrar"><div class="campo"><label for="des-fim">O que aconteceu</label><textarea id="des-fim" name="nota" rows="2" minlength="{{.MinNote}}" maxlength="{{.MaxNote}}" required placeholder="Ex.: devolvido pela portaria; conferido e entregue a quem usava."></textarea></div><p class="acoes"><button class="perigo" type="submit">Encerrar</button></p></form></div>{{end}}
{{template "fim"}}`))

	template.Must(pages.New("desaparecido-marcar").Parse(`{{define "desaparecido-marcar"}}<details class="card acao-rara" id="desaparecido"><summary><b>Perdido ou roubado</b> <span class="muted">marcar o computador e ser avisado se ele der sinal</span></summary>
<p class="muted">Marca o computador, diz o que fazer agora e avisa no canal se ele der sinal, de dentro ou de fora da rede. Nada é apagado nem travado.</p>
<form class="formulario" method="post" action="/painel/maquinas/{{.D.MachineID}}/desaparecido"><div class="campo"><label for="des-tipo">O que houve</label><select id="des-tipo" name="tipo">{{range .MissingKinds}}<option value="{{.ID}}">{{.Label}}</option>{{end}}</select></div>
<div class="campo"><label for="des-nota">Onde, quando e quem avisou</label><textarea id="des-nota" name="nota" rows="2" maxlength="1000" placeholder="Ex.: levado do carro na noite de 21/12; quem usava ligou às 8h. Não escreva senhas."></textarea></div>
<p class="acoes"><button class="perigo" type="submit">Marcar</button></p></form></details>{{end}}`))
}

// --- No robô do Telegram ---------------------------------------------------------------

const (
	tgMissingPick  = "desaparecido-tipo"     // o botão do /maquina: escolhe o que houve
	tgMissingOpen  = "desaparecido-abrir"    // A a máquina, B o tipo; com texto e código
	tgMissingClose = "desaparecido-encerrar" // ID o caso; com texto e código
)

// tgMissingLine: a linha do /maquina.
func (a *api) tgMissingLine(ctx context.Context, id string) (telegram.HTML, error) {
	c, err := a.machineMissing(ctx, id)
	if err != nil || c == nil {
		return "", err
	}
	return telegram.Fmt("🚨 <b>%s</b>", a.missingBanner(*c).Text), nil
}

// tgMissingButton: marcar, ou encerrar o caso aberto.
func (a *api) tgMissingButton(ctx context.Context, e equip) []telegram.Button {
	c, err := a.machineMissing(ctx, e.ID)
	if err != nil {
		return nil
	}
	if c == nil {
		return a.tgActionButton(e, "m:", tgMissingPick, "🚨 Perdido ou roubado", "")
	}
	now := a.now()
	tok := a.tgStateNow().put(tgAction{Kind: tgMissingClose, ID: c.ID, Label: "Encerrar o caso de " + machineTitle(e) + " (" + strings.ToLower(missingLabel(c.Kind)) + ")", Expires: now.Add(tgListTTL)}, now)
	return []telegram.Button{{Text: "✅ Encontrado: encerrar o caso", Data: "a:" + tok}}
}

// tgMissingMenu: o que houve com o computador.
func (a *api) tgMissingMenu(ctx context.Context, c *telegram.Client, chat int64, id string) {
	e, found, err := a.tgMachine(ctx, id)
	switch {
	case err != nil:
		a.logger.Error("Telegram: ler a máquina", "error", err, "machine_id", id)
		a.tgSend(ctx, c, chat, tgWarn("Não deu para ler a máquina agora; tente de novo em instantes."), nil)
		return
	case !found:
		a.tgSend(ctx, c, chat, "A máquina não está mais no inventário.", nil)
		return
	}
	var kb telegram.Keyboard
	st, now := a.tgStateNow(), a.now()
	for _, k := range missingKinds {
		tok := st.put(tgAction{Kind: tgMissingOpen, A: id, B: k.ID, Label: "Marcar " + machineTitle(e) + ": " + strings.ToLower(k.Label), Expires: now.Add(tgListTTL)}, now)
		kb = append(kb, []telegram.Button{{Text: k.Label, Data: "a:" + tok}})
	}
	a.tgSend(ctx, c, chat, telegram.Fmt("🚨 <b>O que houve com %s?</b>\n", machineTitle(e))+
		tgHint("Nada é apagado nem travado: o canal avisa se ele der sinal, e o painel mostra o que fazer agora."), kb)
}

// tgMissingExecute: abrir ou encerrar, já com o texto e o código.
func (a *api) tgMissingExecute(ctx context.Context, l store.TelegramLink, act tgAction) string {
	if act.Kind == tgMissingClose {
		c, ok, err := a.missingCase(ctx, act.ID)
		if err == nil && ok {
			ok, err = a.store.CloseMissingCase(ctx, act.ID, l.Username, act.Note, a.now())
		}
		switch {
		case err != nil:
			a.logger.Error("Telegram: encerrar o caso", "error", err, "caso", act.ID)
			return "Erro ao gravar; nada mudou. Tente no painel."
		case !ok:
			return "Nada mudou: o caso já estava encerrado."
		}
		a.missingStale()
		a.auditTelegram(ctx, l.Username, l.Source, "desaparecido.encerrar", c.MachineID, missingAudit(c, act.Note)+" · "+tgViaTelegram)
		return "Caso encerrado por " + l.Username + "."
	}
	n, refusal, err := a.openMissing(ctx, act.A, act.B, act.Note, l.Username)
	switch {
	case err != nil:
		a.logger.Error("Telegram: marcar como desaparecido", "error", err, "machine_id", act.A)
		return "Erro ao gravar; nada mudou. Tente no painel."
	case refusal != "":
		return "Nada mudou: " + refusal + "."
	}
	a.auditTelegram(ctx, l.Username, l.Source, "desaparecido.abrir", act.A, missingAudit(store.MissingCase{ID: n, Kind: act.B}, act.Note)+" · "+tgViaTelegram)
	out := "Marcado por " + l.Username + ". O canal avisa se ele der sinal."
	if act.B != store.MissingUnfound {
		out += " Agora: troque a senha de quem usava e encerre as sessões."
	}
	if a.publicURL != "" {
		out += fmt.Sprintf(" O resto do roteiro: %s%s/%d", strings.TrimRight(a.publicURL, "/"), missingHref, n)
	}
	return out
}
