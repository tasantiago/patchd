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

	"github.com/tasantiago/patchd/internal/coverage"
	"github.com/tasantiago/patchd/internal/identity"
	"github.com/tasantiago/patchd/internal/panel"
	"github.com/tasantiago/patchd/internal/patrimonio"
	"github.com/tasantiago/patchd/internal/provision"
	"github.com/tasantiago/patchd/internal/store"
	"github.com/tasantiago/patchd/internal/texto"
)

// Vários computadores de uma vez (docs/provisionamento.md): as fichas de uma planilha, e a autorização dos que não têm nenhum aviso.

const (
	maxBatchBody = 256 << 10
)

type batchRowView struct {
	provision.Order
	Line    int
	What    string // como a planilha o chama
	Known   string // o computador do parque, ou o bem do patrimônio
	Place   string
	Notes   []string
	Problem string // por que esta linha não vira ficha
}

type provisionBatchView struct {
	pageBase
	List, Unit, Building, Ticket, Reason string
	ImageID                              int64
	Images                               []provision.Image
	Units, Places                        []string
	Rows                                 []batchRowView
	Good, Bad                            int
}

// batchOrders monta a ficha de cada linha. d: o que vale para todas.
func (a *api) batchOrders(ctx context.Context, rows []provision.BatchRow, d provision.Order) ([]batchRowView, error) {
	all, err := a.fleetEquip(ctx)
	if err != nil {
		return nil, err
	}
	assets, err := a.assetMap(ctx)
	if err != nil {
		return nil, err
	}
	images, err := a.store.ProvisionImages(ctx)
	if err != nil {
		return nil, err
	}
	past, err := a.store.ProvisionOrders(ctx, store.ProvisionFilter{Limit: 5000})
	if err != nil {
		return nil, err
	}
	groups, err := a.standardGroups(ctx)
	if err != nil {
		return nil, err
	}
	byImage := map[int64]provision.Image{}
	for _, i := range images {
		byImage[i.ID] = i
	}
	byName, bySerial, byTombo, inName := map[string][]equip{}, map[string][]equip{}, map[string][]equip{}, map[string][]equip{}
	names := make([]string, 0, len(all))
	for _, e := range all {
		names = append(names, e.Name)
		n := strings.ToLower(firstLabel(e.Name))
		byName[n] = append(byName[n], e)
		if s, ok := identity.NormalizeSerial(e.Serial); ok {
			bySerial[s] = append(bySerial[s], e)
		}
		if e.Asset.Tombo != "" {
			byTombo[e.Asset.Tombo] = append(byTombo[e.Asset.Tombo], e)
		}
		for _, t := range nameTombos(e) {
			inName[t] = append(inName[t], e)
		}
	}
	busy := map[string]string{} // o que já está numa ficha aberta, ou numa linha de cima
	take := func(o provision.Order, who string) (clash string) {
		var keys []string
		if o.Tombo != "" {
			keys = append(keys, "o tombo\x00"+o.Tombo)
		}
		if o.Serial != "" {
			keys = append(keys, "a série\x00"+o.Serial)
		}
		keys = append(keys, "o nome\x00"+strings.ToLower(o.Hostname))
		for _, k := range keys {
			if w := busy[k]; w != "" {
				what, _, _ := strings.Cut(k, "\x00")
				return what + " já está " + w
			}
		}
		for _, k := range keys {
			busy[k] = who
		}
		return ""
	}
	for _, o := range past {
		if o.ClosedAt == nil {
			take(o, fmt.Sprintf("na ficha %d", o.ID))
		}
	}
	swapped := map[string]string{} // os antigos que já são trocados, e onde
	for _, o := range past {
		if o.ClosedAt == nil && o.ReplacesID != "" {
			swapped[o.ReplacesID] = fmt.Sprintf("na ficha %d", o.ID)
		}
	}
	out := make([]batchRowView, 0, len(rows))
	for _, r := range rows {
		v := batchRowView{Line: r.Line}
		tombo, serial, name := r.Tombo, r.Serial, r.Hostname
		if r.Any != "" { // sem cabeçalho, a coluna diz o que é pelo que se acha
			t := patrimonio.Normalize(r.Any)
			s, _ := identity.NormalizeSerial(r.Any)
			_, isAsset := assets[t]
			switch {
			case len(byName[strings.ToLower(firstLabel(r.Any))]) > 0:
				name = r.Any
			case t != "" && (isAsset || len(byTombo[t]) > 0):
				tombo = t
			case s != "" && len(bySerial[s]) > 0:
				serial = r.Any
			case t != "":
				tombo = t
			default:
				serial = r.Any
			}
		}
		v.What = strings.Join(slices.DeleteFunc([]string{tombo, serial, name}, func(s string) bool { return s == "" }), " · ")
		var hits []equip
		if tombo != "" {
			hits = byTombo[patrimonio.Normalize(tombo)]
		}
		if s, ok := identity.NormalizeSerial(serial); ok && len(hits) == 0 {
			hits = bySerial[s]
		}
		if t := patrimonio.Normalize(tombo); t != "" && len(hits) == 0 {
			if _, isAsset := assets[t]; !isAsset {
				hits = inName[t]
			}
		}
		if name != "" && len(hits) == 0 && tombo == "" && serial == "" {
			hits = byName[strings.ToLower(firstLabel(name))]
		}
		var o provision.Order
		osNow := ""
		switch {
		case len(hits) > 1:
			v.Problem = "mais de um computador do parque combina: " + equipNames(hits)
		case len(hits) == 1:
			o, osNow = orderFrom(hits[0]), strings.ToLower(hits[0].OS)
			o.Previous, v.Known = previousText(hits[0]), previousText(hits[0])
		case tombo != "":
			if as, ok := assets[patrimonio.Normalize(tombo)]; ok {
				o = provision.Order{Building: as.Building, Room: as.Room, Unit: as.Unit}
				v.Known = "no patrimônio, ainda sem o agente"
			}
		}
		if v.Known == "" && v.Problem == "" {
			v.Known = "computador novo"
		}
		// A linha errada da planilha: o tombo de um com a série de outro apagaria o computador errado.
		if s, ok := identity.NormalizeSerial(serial); ok && len(hits) == 1 && v.Problem == "" {
			if other := bySerial[s]; len(other) > 0 && !slices.ContainsFunc(other, func(e equip) bool { return e.ID == hits[0].ID }) {
				v.Problem = "o tombo é o do " + equipNames(hits) + ", e a série é a do " + equipNames(other)
			} else if had, ok := identity.NormalizeSerial(hits[0].Serial); ok && had != s {
				v.Notes = append(v.Notes, "no parque, a série dele é "+had)
			}
		}
		// A planilha manda; depois, o que vale para todas; depois, o que já se sabia.
		set := func(p *string, values ...string) {
			for _, s := range values {
				if s != "" {
					*p = s
					return
				}
			}
		}
		if r.Replaces != "" && v.Problem == "" { // o lugar do antigo vale mais do que onde o novo estava guardado, e menos do que a planilha diz
			switch old, _ := provisionFind(all, nil, r.Replaces); {
			case len(old) == 0:
				v.Problem = "o computador antigo, “" + texto.Clip(r.Replaces, 60) + "”, não está no parque"
			case len(old) > 1:
				v.Problem = "mais de um computador combina com o antigo: " + equipNames(old)
			case old[0].ID == o.MachineID:
				v.Problem = "o antigo e o novo são o mesmo computador"
			case swapped[old[0].ID] != "":
				v.Problem = "o antigo já é trocado " + swapped[old[0].ID]
			default:
				o.Building, o.Room, o.Unit, o.Person = "", "", "", ""
				takePlace(&o, old[0])
				v.Notes = append(v.Notes, "no lugar do "+cmp.Or(firstLabel(old[0].Name), short(old[0].ID)))
			}
		}
		set(&o.Tombo, tombo)
		set(&o.Serial, serial)
		set(&o.Hostname, name)
		set(&o.Building, r.Building, d.Building)
		set(&o.Unit, r.Unit, d.Unit)
		set(&o.Room, r.Room)
		set(&o.Person, r.Person)
		o.Ticket, o.Reason = r.Ticket, d.Reason
		set(&o.Ticket, r.Ticket, d.Ticket)
		if (r.Unit != "" || r.Building != "" || d.Unit != "" || d.Building != "") && r.Room == "" {
			o.Room = "" // a sala de antes não vale no lugar novo
		}
		o.Normalize()
		if o.Hostname == "" {
			o.Hostname = provision.SuggestName(o.Tombo, names, func(t string) bool { _, ok := assets[t]; return ok })
		}
		image := byImage[d.ImageID]
		if r.Image != "" {
			image = provision.Image{}
			for _, i := range images {
				if i.Active && coverage.Fold(i.Name) == coverage.Fold(r.Image) {
					image = i
				}
			}
			if image.ID == 0 && v.Problem == "" {
				v.Problem = "não há uma imagem em uso chamada “" + texto.Clip(r.Image, 60) + "”"
			}
		} else if image.ID == 0 {
			id, why := suggestImage(images, past, o.Unit, osNow)
			if image = byImage[id]; why != "" {
				v.Notes = append(v.Notes, "imagem: "+why)
			}
		}
		o.ImageID, o.ImageName, o.ImageOS = image.ID, image.Name, image.OS
		switch {
		case v.Problem != "":
		case o.Tombo == "" && o.Serial == "":
			v.Problem = "não achei no parque nem no patrimônio: diga o tombo ou a série"
		case image.ID == 0 || !image.Active:
			v.Problem = "escolha a imagem"
		default:
			if err := o.Validate(image.OS); err != nil {
				v.Problem = err.Error()
			} else {
				v.Problem = take(o, fmt.Sprintf("na linha %d", r.Line))
			}
			if v.Problem == "" && o.ReplacesID != "" {
				swapped[o.ReplacesID] = fmt.Sprintf("na linha %d", r.Line)
			}
		}
		o.Standards = suggestGroups(groups, past, o)
		if n := groupNames(groups, o.Standards); n != "" {
			v.Notes = append(v.Notes, "programas do setor: "+n)
		}
		if v.Problem == "" && o.Serial == "" {
			v.Notes = append(v.Notes, "sem a série, o pen drive não confere o computador")
		}
		v.Order, v.Place = o, provisionPlace(o)
		out = append(out, v)
	}
	return out, nil
}

// provisionBatchPage: GET /painel/provisionamento/lote.
func (a *api) provisionBatchPage(w http.ResponseWriter, r *http.Request, s panel.Session) {
	a.renderBatch(w, r, http.StatusOK, provisionBatchView{pageBase: a.baseFor(r.Context(), s, "Preparar vários", "provisionamento")})
}

func (a *api) renderBatch(w http.ResponseWriter, r *http.Request, status int, v provisionBatchView) {
	images, err := a.store.ProvisionImages(r.Context())
	if err != nil {
		a.internalError(w, r, "ler as imagens", err)
		return
	}
	for _, i := range images {
		if i.Active {
			v.Images = append(v.Images, i)
		}
	}
	assets, err := a.assetMap(r.Context())
	if err != nil {
		a.internalError(w, r, "ler o patrimônio", err)
		return
	}
	v.Units, v.Places = assetNames(assets)
	a.render(w, r, status, "provisionamento-lote", v)
}

// provisionBatchAction: POST /painel/provisionamento/lote (lista, imagem, setor, predio, chamado, motivo; acao=criar grava). Sem a ação, só confere.
func (a *api) provisionBatchAction(w http.ResponseWriter, r *http.Request, s panel.Session) {
	r.Body = http.MaxBytesReader(w, r.Body, maxBatchBody)
	if err := r.ParseForm(); err != nil {
		http.Error(w, "formulário inválido, ou lista grande demais", http.StatusBadRequest)
		return
	}
	f := r.PostFormValue
	d := provision.Order{Unit: f("setor"), Building: f("predio"), Ticket: f("chamado"), Reason: f("motivo")}
	d.ImageID, _ = strconv.ParseInt(f("imagem"), 10, 64)
	d.Normalize()
	v := provisionBatchView{pageBase: a.baseFor(r.Context(), s, "Preparar vários", "provisionamento"), List: strings.TrimSpace(f("lista")), Unit: d.Unit, Building: d.Building, Ticket: d.Ticket, Reason: d.Reason, ImageID: d.ImageID}
	rows, err := provision.ParseBatch(v.List)
	if err != nil {
		v.Error = "Não li a lista: " + err.Error() + "."
		a.renderBatch(w, r, http.StatusUnprocessableEntity, v)
		return
	}
	if v.Rows, err = a.batchOrders(r.Context(), rows, d); err != nil {
		a.internalError(w, r, "conferir a lista", err)
		return
	}
	count := func() {
		v.Good, v.Bad = 0, 0
		for _, x := range v.Rows {
			if x.Problem == "" {
				v.Good++
			} else {
				v.Bad++
			}
		}
	}
	count()
	if f("acao") != "criar" {
		a.renderBatch(w, r, http.StatusOK, v)
		return
	}
	made := 0
	for i := range v.Rows {
		x := &v.Rows[i]
		if x.Problem != "" {
			continue
		}
		o := x.Order
		o.CreatedAt, o.CreatedBy = a.now(), s.Username
		o.ID, err = a.store.CreateProvisionOrder(r.Context(), o, strings.TrimSpace(o.Reason+" (lista de "+strconv.Itoa(len(rows))+")"))
		if errors.Is(err, store.ErrProvisionBusy) || errors.Is(err, store.ErrProvisionReplaced) { // alguém abriu a ficha dele neste meio-tempo
			x.Problem, err = err.Error(), nil
			continue
		}
		if err != nil {
			a.internalError(w, r, "abrir a ficha", err)
			return
		}
		made++
		a.audit(r, s, "provisionamento.preparar", o.MachineID, provisionAudit(o)+" · em lote")
	}
	a.provisionStale()
	a.logger.Info("fichas de provisionamento em lote", "fichas", made, "linhas", len(rows), "username", s.Username, "request_id", RequestID(r.Context()))
	if count(); v.Bad > 0 { // as que entraram já são fichas: ficam na tela só as que faltam
		v.Rows = slices.DeleteFunc(v.Rows, func(x batchRowView) bool { return x.Problem == "" })
		v.Good = 0
		v.Flash = countOf(made, "Uma ficha aberta", "%d fichas abertas") + ". Estas linhas ficaram de fora: corrija a lista e confira de novo."
		a.renderBatch(w, r, http.StatusOK, v)
		return
	}
	http.Redirect(w, r, provisionHref+"?"+url.Values{"feitas": {strconv.Itoa(made)}}.Encode(), http.StatusSeeOther)
}

// --- Autorizar vários ---------------------------------------------------------------------

type authRowView struct {
	provisionRow
	Version int64
	Warns   string // os avisos: esta se autoriza na página dela
}

type provisionAuthView struct {
	pageBase
	Ready, Look []authRowView
	Terms       []int
	More        int
	Unproven    []string // as imagens dos prontos com que ninguém foi entregue ainda
}

// provisionAuthPage: GET /painel/provisionamento/autorizar, só admin, mesmo com o parâmetro que deixa o atendimento autorizar um a um: as fichas que esperam autorização, com as que não têm aviso nenhum prontas para autorizar juntas.
func (a *api) provisionAuthPage(w http.ResponseWriter, r *http.Request, s panel.Session) {
	a.renderAuth(w, r, s, http.StatusOK, "", "")
}

func (a *api) renderAuth(w http.ResponseWriter, r *http.Request, s panel.Session, status int, flash, problem string) {
	v := provisionAuthView{pageBase: a.baseFor(r.Context(), s, "Autorizar vários", "provisionamento"), Terms: provision.Terms}
	v.Flash, v.Error = flash, problem
	l, err := a.store.ProvisionOrders(r.Context(), store.ProvisionFilter{Open: true, Limit: 5000})
	if err != nil {
		a.internalError(w, r, "ler as fichas", err)
		return
	}
	all, err := a.fleetEquip(r.Context())
	if err != nil {
		a.internalError(w, r, "ler os computadores", err)
		return
	}
	images, err := a.store.ProvisionImages(r.Context())
	if err != nil {
		a.internalError(w, r, "ler as imagens", err)
		return
	}
	before, err := a.triedSoFar(r.Context(), all)
	if err != nil {
		a.internalError(w, r, "somar os resultados do provisionamento", err)
		return
	}
	slices.Reverse(l) // a que espera há mais tempo primeiro
	for _, o := range l {
		if !o.Editable(a.now()) {
			continue
		}
		if len(v.Ready)+len(v.Look) == provision.MaxBatch {
			v.More++
			continue
		}
		checks, err := a.checksWith(r.Context(), o, all, images, before)
		if err != nil {
			a.internalError(w, r, "conferir o computador", err)
			return
		}
		x := authRowView{provisionRow: a.provisionRow(o), Version: o.UpdatedAt.UnixMicro()}
		var warns []string
		for _, c := range checks {
			if c.Level != checkOK {
				warns = append(warns, c.Label)
			}
		}
		if x.Warns = strings.Join(warns, "; "); x.Warns == "" {
			v.Ready = append(v.Ready, x)
			if slices.ContainsFunc(images, func(i provision.Image) bool { return i.ID == o.ImageID && i.Proven == 0 }) && !slices.Contains(v.Unproven, o.ImageName) {
				v.Unproven = append(v.Unproven, o.ImageName)
			}
		} else {
			v.Look = append(v.Look, x)
		}
	}
	a.render(w, r, status, "provisionamento-autorizar", v)
}

// provisionAuthAction: POST /painel/provisionamento/autorizar (ficha=ID:versao, prazo, quantos). quantos: a pessoa escreve quantos computadores vai liberar.
func (a *api) provisionAuthAction(w http.ResponseWriter, r *http.Request, s panel.Session) {
	if !parseProvisionForm(w, r) {
		return
	}
	ids := r.PostForm["ficha"]
	days, _ := strconv.Atoi(r.PostFormValue("prazo"))
	typed, _ := strconv.Atoi(strings.TrimSpace(r.PostFormValue("quantos")))
	switch {
	case len(ids) == 0:
		a.renderAuth(w, r, s, http.StatusUnprocessableEntity, "", "Nada foi autorizado: marque os computadores.")
		return
	case typed != len(ids) || len(ids) > provision.MaxBatch:
		a.renderAuth(w, r, s, http.StatusUnprocessableEntity, "", fmt.Sprintf("Nada foi autorizado: você marcou %s, e escreveu %q.", countOf(len(ids), "um computador", "%d computadores"), texto.Clip(r.PostFormValue("quantos"), 20)))
		return
	}
	all, err := a.fleetEquip(r.Context())
	if err != nil {
		a.internalError(w, r, "ler os computadores", err)
		return
	}
	images, err := a.store.ProvisionImages(r.Context())
	if err != nil {
		a.internalError(w, r, "ler as imagens", err)
		return
	}
	before, err := a.triedSoFar(r.Context(), all)
	if err != nil {
		a.internalError(w, r, "somar os resultados do provisionamento", err)
		return
	}
	check := func(ctx context.Context, o provision.Order) ([]provisionCheck, error) {
		return a.checksWith(ctx, o, all, images, before)
	}
	done := 0
	var refused []string
	for _, x := range ids {
		sid, sver, _ := strings.Cut(x, ":")
		id, _ := strconv.ParseInt(sid, 10, 64)
		version, _ := strconv.ParseInt(sver, 10, 64)
		var l []provision.Order
		var err error
		if id > 0 {
			if l, err = a.store.ProvisionOrders(r.Context(), store.ProvisionFilter{ID: id}); err != nil {
				a.internalError(w, r, "ler a ficha", err)
				return
			}
		}
		if len(l) == 0 {
			refused = append(refused, "ficha "+texto.Clip(sid, 20)+": não existe")
			continue
		}
		// Sem dizer que está ciente: a que ganhou um aviso desde que a página abriu fica de fora.
		_, detail, refusal, err := a.authorizeWith(r.Context(), l[0], time.UnixMicro(version), days, false, s.Username, check)
		if err != nil {
			a.internalError(w, r, "autorizar a formatação", err)
			return
		}
		if refusal != "" {
			refused = append(refused, l[0].Hostname+": "+refusal)
			continue
		}
		done++
		a.audit(r, s, "provisionamento.autorizar", l[0].MachineID, texto.Clip(provisionAudit(l[0])+" · "+detail+" · em lote", 900))
	}
	a.logger.Info("formatações autorizadas em lote", "fichas", done, "recusadas", len(refused), "username", s.Username, "request_id", RequestID(r.Context()))
	flash, problem := "", ""
	if done > 0 {
		flash = countOf(done, "Uma formatação autorizada.", "%d formatações autorizadas.")
	}
	if len(refused) > 0 {
		problem = "Não foi autorizado: " + texto.Clip(strings.Join(refused, "; "), 1500) + "."
	}
	a.renderAuth(w, r, s, http.StatusOK, flash, problem)
}

func init() {
	template.Must(pages.New("provisionamento-lote").Parse(`{{template "topo" .}}
<header class="maq-cab"><div class="maq-id"><h1>{{.Title}}</h1><p class="muted">Cole as colunas da planilha, ou um computador por linha. O patchd completa o que sabe e mostra tudo antes de abrir as fichas. Autorizar a formatação continua sendo outro passo.</p></div></header>
{{template "pv-abas" (abasProvisionamento "inicio")}}
{{if .Rows}}<div class="card" id="conferencia"><div class="card-cab"><h2>Conferência</h2><span class="muted">{{if .Good}}{{.Good}} {{if eq .Good 1}}pronta{{else}}prontas{{end}}{{end}}{{if and .Good .Bad}} · {{end}}{{if .Bad}}{{.Bad}} com problema{{end}}</span></div>
<ul class="pv-lista lt-lista">{{range .Rows}}<li class="pv-item{{if .Problem}} pv-atencao{{end}}">{{if .Problem}}{{template "pv-nivel" "atencao"}}{{else}}{{template "pv-nivel" "ok"}}{{end}}<div class="pv-quem"><b>{{.What}}</b><small class="muted">linha {{.Line}}{{if .Serial}} · série {{.Serial}}{{end}}</small>{{with .Known}}<small class="muted">{{.}}</small>{{end}}</div><div class="hi-que">{{if .Problem}}<b class="lt-fora">Fica de fora</b><small>{{.Problem}}</small>{{else}}<span>{{if .Hostname}}<code>{{.Hostname}}</code>{{end}}</span><small class="muted">{{.ImageName}}</small>{{range .Notes}}<small class="muted">{{.}}</small>{{end}}{{end}}</div><div class="pv-para">{{if .Place}}<span>{{.Place}}</span>{{end}}{{if .Person}}<small class="muted">{{.Person}}</small>{{end}}</div></li>{{end}}</ul>
{{if .Good}}<form class="lt-abrir" method="post" action="/painel/provisionamento/lote"><input type="hidden" name="acao" value="criar"><input type="hidden" name="lista" value="{{.List}}"><input type="hidden" name="imagem" value="{{.ImageID}}"><input type="hidden" name="setor" value="{{.Unit}}"><input type="hidden" name="predio" value="{{.Building}}"><input type="hidden" name="chamado" value="{{.Ticket}}"><input type="hidden" name="motivo" value="{{.Reason}}"><button type="submit">Abrir {{if eq .Good 1}}uma ficha{{else}}{{.Good}} fichas{{end}}</button></form>{{end}}</div>{{end}}
{{if .Images}}<form class="formulario pv-ficha" method="post" action="/painel/provisionamento/lote"><section class="card"><h2>{{if .Rows}}Corrigir a lista{{else}}A lista{{end}}</h2>
<div class="campo"><label for="lt-lista">Os computadores</label><textarea id="lt-lista" name="lista" rows="10" required spellcheck="false" placeholder="Tombo;Série;Setor&#10;41200;ABC1200;PROTOCOLO&#10;41201;ABC1201;BIBLIOTECA">{{.List}}</textarea><small class="muted">Copie da planilha com a linha dos títulos, na ordem que estiver, ou escreva só o tombo, a série ou o nome, um por linha. Até 200.</small></div>
<div class="lt-colunas"><p>Uma destas basta: <code>Tombo</code> <code>Série</code> <code>Nome</code></p><p>As outras, se houver: <code>Setor</code> <code>Sala</code> <code>Prédio</code> <code>Pessoa</code> <code>Chamado</code> <code>Imagem</code> <code>Antigo</code> <span class="muted">(o computador que sai, na troca)</span></p></div>
<div class="campo pv-nome"><label for="lt-imagem">Imagem</label>{{$sel := .ImageID}}<select id="lt-imagem" name="imagem"><option value="0">A que cada setor costuma receber</option>{{range .Images}}<option value="{{.ID}}"{{if eq .ID $sel}} selected{{end}}>{{.Name}}</option>{{end}}</select><small class="muted">Vale para as linhas que não dizem a imagem.</small></div>
<details class="pv-mais"{{if or .Unit .Building .Ticket .Reason}} open{{end}}><summary>O mesmo para todos: setor, prédio, chamado e motivo (opcional)</summary><div class="pv-campos dois">
<div class="campo"><label for="lt-setor">Setor</label><input type="text" id="lt-setor" name="setor" maxlength="200" list="lt-setores" value="{{.Unit}}"><datalist id="lt-setores">{{range .Units}}<option value="{{.}}"></option>{{end}}</datalist><small class="muted">Em branco, vale o da planilha ou o do patrimônio.</small></div>
<div class="campo"><label for="lt-predio">Prédio</label><input type="text" id="lt-predio" name="predio" maxlength="200" list="lt-predios" value="{{.Building}}"><datalist id="lt-predios">{{range .Places}}<option value="{{.}}"></option>{{end}}</datalist></div>
<div class="campo"><label for="lt-chamado">Chamado</label><input type="text" id="lt-chamado" name="chamado" maxlength="60" value="{{.Ticket}}"></div>
<div class="campo"><label for="lt-motivo">Motivo</label><input type="text" id="lt-motivo" name="motivo" maxlength="400" value="{{.Reason}}" placeholder="Troca para o Windows 11"></div></div></details>
<p class="acoes"><button type="submit"{{if .Good}} class="sec"{{end}}>Conferir</button></p></section></form>{{else}}<div class="card"><p class="muted">Primeiro, cadastre a imagem ou a mídia que vocês usam em <a href="/painel/imagens">Imagens de instalação</a>.</p></div>{{end}}
{{template "fim"}}`))

	template.Must(pages.New("provisionamento-autorizar").Parse(`{{template "topo" .}}
<header class="maq-cab"><div class="maq-id"><h1>{{.Title}}</h1><p class="muted">Formatar não tem volta. Aqui se autorizam juntos só os computadores sem nenhum aviso; os outros, um a um, na página de cada um.</p></div></header>
{{template "pv-abas" (abasProvisionamento "inicio")}}
{{if .Ready}}<form class="formulario pv-varios" method="post" action="/painel/provisionamento/autorizar">
<section class="card pv-agora"><div class="card-cab"><h2>Sem aviso nenhum <span class="muted">({{len .Ready}})</span></h2><span class="muted">Marque os que podem ser formatados</span></div>
{{with .Unproven}}<p class="aviso atencao" id="experimental"><b>Comece por um computador.</b> Nenhum foi entregue ainda com a revisão de agora de: {{range $i, $n := .}}{{if $i}}; {{end}}{{$n}}{{end}}. Um erro na imagem se repete em todos.</p>{{end}}
<ul class="pv-marcar">{{range .Ready}}<li><label><input type="checkbox" name="ficha" value="{{.ID}}:{{.Version}}" aria-label="Autorizar {{.Hostname}}"><span class="pv-quem"><b>{{.Hostname}}</b><small class="muted">{{if .Tombo}}tombo {{.Tombo}}{{if .Serial}} · {{end}}{{end}}{{if .Serial}}série {{.Serial}}{{end}}</small></span><span class="pv-para">{{if .Place}}{{.Place}}{{else}}<span class="muted">sem destino na ficha</span>{{end}}<small class="muted">{{.ImageName}}</small></span></label><a href="{{.Href}}" aria-label="Ficha de {{.Hostname}}">Ficha</a></li>{{end}}</ul>
<div class="pv-campos"><div class="campo"><label for="la-quantos">Quantos computadores você marcou?</label><input type="text" id="la-quantos" name="quantos" inputmode="numeric" maxlength="3" required autocomplete="off"><small class="muted">Escreva o número, para confirmar.</small></div>
<div class="campo"><label for="la-prazo">Vale por</label><select id="la-prazo" name="prazo">{{range .Terms}}<option value="{{.}}">{{.}} {{if eq . 1}}dia{{else}}dias{{end}}</option>{{end}}</select></div></div>
<p class="acoes"><button type="submit" class="perigo">Autorizar a formatação dos marcados</button></p><p class="muted">Autorizar não apaga nada: diz que o técnico pode formatar, até o prazo.</p></section></form>
{{else}}<div class="card"><p class="vazio"><strong>Nenhum computador espera autorização sem ter algum aviso.</strong></p></div>{{end}}
{{if .Look}}<div class="card"><div class="card-cab"><h2>Um a um <span class="muted">({{len .Look}})</span></h2><span class="muted">Têm algo para ler antes</span></div><ul class="pv-lista pv-achados">
{{range .Look}}<li class="pv-item pv-atencao">{{template "pv-nivel" "atencao"}}<div class="pv-quem"><a href="{{.Href}}">{{.Hostname}}</a><small class="muted">{{if .Tombo}}tombo {{.Tombo}} · {{end}}{{.ImageName}}</small></div><div class="pv-para"><span>{{.Warns}}</span></div><div class="pv-fazer"><a class="btn sec" href="{{.Href}}#autorizar" aria-label="Conferir {{.Hostname}}">Conferir</a></div></li>{{end}}</ul></div>{{end}}
{{if .More}}<p class="muted">Há mais {{.More}} esperando: aparecem conforme estas forem resolvidas.</p>{{end}}
{{template "fim"}}`))
}
