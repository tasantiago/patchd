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
	"strings"

	"github.com/tasantiago/patchd/internal/panel"
	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/store"
	"github.com/tasantiago/patchd/internal/texto"
)

// As impressoras da Central (docs/impressoras.md): o admin cadastra, uma a uma ou colando a lista; a
// pessoa vê primeiro as do andar e do prédio dela e adiciona com um clique.

const (
	printersURL      = "/painel/atendimento/impressoras"
	maxPrinterLines  = 500 // por vez
	maxPrinterErrors = 5   // linhas com problema citadas na tela
	printersInTicket = 3
)

// printerPlace: "Edifício Sede · 2º andar".
func printerPlace(p store.Printer) string {
	var l []string
	if p.Building != "" {
		l = append(l, texto.PlaceName(p.Building))
	}
	if p.Floor != "" {
		l = append(l, p.Floor)
	}
	return strings.Join(l, " · ")
}

// printersFor: as impressoras na ordem de quem está na máquina: as do andar, as do prédio e as outras.
func (a *api) printersFor(ctx context.Context, machineID string) ([]protocol.SelfServicePrinter, error) {
	list, err := a.store.Printers(ctx)
	if err != nil || len(list) == 0 {
		return nil, err
	}
	loc, err := a.placeOfMachine(ctx, machineID)
	if err != nil {
		return nil, err
	}
	rank := func(near string) int {
		return slices.Index([]string{protocol.PrinterFloor, protocol.PrinterBuilding, protocol.PrinterFar}, near)
	}
	out := make([]protocol.SelfServicePrinter, 0, len(list))
	for _, p := range list {
		x := protocol.SelfServicePrinter{ID: p.ID, Name: p.Name, Path: p.Path, Place: printerPlace(p), Note: p.Note}
		if p.Building != "" && strings.EqualFold(p.Building, loc.Building) {
			if x.Near = protocol.PrinterBuilding; p.Floor != "" && strings.EqualFold(p.Floor, loc.Floor) {
				x.Near = protocol.PrinterFloor
			}
		}
		out = append(out, x)
	}
	slices.SortStableFunc(out, func(x, y protocol.SelfServicePrinter) int { return cmp.Compare(rank(x.Near), rank(y.Near)) })
	return out, nil
}

// selfServicePrinters: POST /api/v1/agent/selfservice/printers.
func (a *api) selfServicePrinters(w http.ResponseWriter, r *http.Request, id string) {
	var u protocol.SelfServiceUser
	if !decodeJSON(w, r, &u) {
		return
	}
	if err := u.Check(); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_user", err.Error())
		return
	}
	l, err := a.printersFor(r.Context(), id)
	if err != nil {
		a.internalError(w, r, "ler as impressoras", err)
		return
	}
	writeJSON(w, http.StatusOK, protocol.SelfServicePrinters{Printers: l})
}

// printerOS: o sistema da máquina, para as impressoras: o Linux usa o endereço delas; os outros, a fila do servidor de impressão.
func (a *api) printerOS(ctx context.Context, machineID string) string {
	if h, found, err := a.store.HostState(ctx, machineID); err == nil && found && h.State != nil && h.State.Linux != nil {
		return "linux"
	}
	return "windows"
}

// ticketPrinters: as impressoras de perto que servem ao computador, para o pedido sobre impressora.
func (a *api) ticketPrinters(ctx context.Context, machineID string) (string, error) {
	l, err := a.printersFor(ctx, machineID)
	goos := a.printerOS(ctx, machineID)
	var names []string
	for _, p := range l {
		if p.Near != protocol.PrinterFar && protocol.PrinterFits(goos, p.Path) && len(names) < printersInTicket {
			names = append(names, p.Name+" ("+p.Path+")")
		}
	}
	return strings.Join(names, ", "), err
}

// buildingNames: os prédios do patrimônio, pelo nome como a tela mostra e como está gravado. O prédio sem
// computador ainda também vale.
func (a *api) buildingNames(ctx context.Context) ([]optView, map[string]string, error) {
	list, err := a.store.Buildings(ctx)
	if err != nil {
		return nil, nil, err
	}
	byName := map[string]string{}
	var opts []optView
	for _, b := range list {
		byName[strings.ToLower(b.Name)], byName[strings.ToLower(texto.PlaceName(b.Name))] = b.Name, b.Name
		opts = append(opts, optView{Value: b.Name, Label: texto.PlaceName(b.Name)})
	}
	slices.SortFunc(opts, func(x, y optView) int { return cmp.Compare(x.Label, y.Label) })
	return opts, byName, nil
}

// parsePrinters lê a lista colada: uma por linha, "nome;caminho;prédio;andar;observação" (ou com tab,
// como sai de uma planilha). Uma linha errada, e nada é gravado.
func parsePrinters(text string, buildings map[string]string) (list []store.Printer, problems []string) {
	seen := map[string]bool{}
	n := 0
	for _, line := range strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n") {
		n++
		if strings.TrimSpace(line) == "" {
			continue
		}
		sep := ";"
		if !strings.Contains(line, ";") {
			sep = "\t"
		}
		f := strings.Split(line, sep)
		for i := range f {
			f[i] = strings.Join(strings.Fields(f[i]), " ")
		}
		for len(f) < 5 {
			f = append(f, "")
		}
		p := store.Printer{Name: f[0], Path: protocol.PrinterPath(f[1]), Building: f[2], Floor: f[3], Note: f[4]}
		err := protocol.CheckPrinter(p.Name, p.Path, p.Building, p.Floor, p.Note)
		switch b, ok := buildings[strings.ToLower(p.Building)]; {
		case len(f) > 5:
			err = errors.New("colunas demais")
		case err != nil:
		case p.Building != "" && !ok:
			err = fmt.Errorf("o prédio “%s” não está no patrimônio", p.Building)
		case p.Building == "" && p.Floor != "":
			err = errors.New("o andar precisa do prédio")
		case seen[strings.ToLower(p.Path)]:
			err = errors.New("o caminho se repete na lista")
		default:
			p.Building = b
		}
		if err != nil {
			problems = append(problems, fmt.Sprintf("linha %d: %v", n, err))
			continue
		}
		seen[strings.ToLower(p.Path)] = true
		list = append(list, p)
	}
	if len(list) == 0 && len(problems) == 0 {
		problems = append(problems, "a lista está vazia")
	}
	if len(list) > maxPrinterLines {
		problems = append(problems, fmt.Sprintf("são %d impressoras: mande até %d por vez", len(list), maxPrinterLines))
	}
	return list, problems
}

type printerRow struct {
	store.Printer
	Place, For string
}

type printersView struct {
	pageBase
	Q         string
	List      []printerRow
	Total     int
	Buildings []optView
	Floors    []string
	Text      string // a lista que não foi aceita
	Problems  []string
}

func (a *api) printersData(r *http.Request) (printersView, map[string]string, error) {
	ctx := r.Context()
	v := printersView{pageBase: a.base(r, "Impressoras", "atendimento"), Q: texto.Clip(strings.TrimSpace(r.URL.Query().Get("q")), maxSearchLen)}
	list, err := a.store.Printers(ctx)
	if err != nil {
		return v, nil, err
	}
	v.Total = len(list)
	needle := strings.ToLower(v.Q)
	for _, p := range list {
		row := printerRow{Printer: p, Place: printerPlace(p), For: "Windows"}
		if protocol.PrinterFits("linux", p.Path) {
			row.For = "Linux"
		}
		if strings.Contains(strings.ToLower(strings.Join([]string{p.Name, p.Path, p.Building, row.Place, p.Note, row.For}, "\n")), needle) {
			v.List = append(v.List, row)
		}
	}
	opts, byName, err := a.buildingNames(ctx)
	if err != nil {
		return v, nil, err
	}
	v.Buildings = opts
	names, err := a.floorNames(ctx)
	for _, n := range names {
		if n != "" && !slices.Contains(v.Floors, n) {
			v.Floors = append(v.Floors, n)
		}
	}
	slices.Sort(v.Floors)
	return v, byName, err
}

// printersPage: GET /painel/atendimento/impressoras?q=.
func (a *api) printersPage(w http.ResponseWriter, r *http.Request) {
	v, _, err := a.printersData(r)
	if err != nil {
		a.internalError(w, r, "ler as impressoras", err)
		return
	}
	if n := r.URL.Query().Get("feito"); n != "" {
		v.Flash = "Feito. A Central mostra na próxima vez que a pessoa abrir."
	}
	a.render(w, r, http.StatusOK, "impressoras", v)
}

// printersAddAction: POST /painel/atendimento/impressoras/incluir: lista (uma por linha), ou nome, caminho,
// predio, andar e observacao de uma só.
func (a *api) printersAddAction(w http.ResponseWriter, r *http.Request, s panel.Session) {
	r.Body = http.MaxBytesReader(w, r.Body, 512<<10)
	if err := r.ParseForm(); err != nil {
		http.Error(w, "formulário inválido", http.StatusBadRequest)
		return
	}
	r = r.WithContext(context.WithValue(r.Context(), sessionKey{}, s))
	v, buildings, err := a.printersData(r)
	if err != nil {
		a.internalError(w, r, "ler as impressoras", err)
		return
	}
	text := r.PostFormValue("lista")
	if text == "" {
		var f []string
		for _, k := range []string{"nome", "caminho", "predio", "andar", "observacao"} {
			f = append(f, strings.NewReplacer(";", ",", "\n", " ", "\r", " ").Replace(r.PostFormValue(k)))
		}
		text = strings.Join(f, ";")
	}
	list, problems := parsePrinters(text, buildings)
	if len(problems) == 0 {
		for i := range list {
			list[i].UpdatedAt, list[i].UpdatedBy = a.now(), s.Username
		}
		err := a.store.SavePrinters(r.Context(), list)
		if errors.Is(err, store.ErrPrintersFull) {
			problems = append(problems, fmt.Sprintf("%v (o limite é %d)", err, protocol.MaxPrinters))
		} else if err != nil {
			a.internalError(w, r, "gravar as impressoras", err)
			return
		}
	}
	if len(problems) > 0 { // a lista volta na caixa: pode ser grande demais para um endereço
		if len(problems) > maxPrinterErrors {
			problems = append(problems[:maxPrinterErrors:maxPrinterErrors], fmt.Sprintf("e mais %d", len(problems)-maxPrinterErrors))
		}
		v.Text, v.Problems = text, problems
		a.render(w, r, http.StatusUnprocessableEntity, "impressoras", v)
		return
	}
	what := list[0].Name + " · " + list[0].Path
	if len(list) > 1 {
		what = fmt.Sprintf("%d impressoras", len(list))
	}
	a.audit(r, s, "impressora.cadastro", what, "gravada")
	http.Redirect(w, r, printersURL+"?feito=1", http.StatusSeeOther)
}

// printerDeleteAction: POST /painel/atendimento/impressoras/{id}/apagar.
func (a *api) printerDeleteAction(w http.ResponseWriter, r *http.Request, s panel.Session) {
	id, ok := helpID(r)
	if !ok {
		http.NotFound(w, r)
		return
	}
	list, err := a.store.Printers(r.Context())
	if err != nil {
		a.internalError(w, r, "ler as impressoras", err)
		return
	}
	if i := slices.IndexFunc(list, func(p store.Printer) bool { return p.ID == id }); i >= 0 {
		if _, err := a.store.DeletePrinter(r.Context(), id); err != nil {
			a.internalError(w, r, "apagar a impressora", err)
			return
		}
		a.audit(r, s, "impressora.cadastro", list[i].Name+" · "+list[i].Path, "apagada")
	}
	http.Redirect(w, r, printersURL+"?"+url.Values{"feito": {"1"}}.Encode(), http.StatusSeeOther)
}

var _ = template.Must(pages.New("impressoras").Parse(`{{template "topo" .}}
<h1>Impressoras</h1>
<p class="muted">Na Central, a pessoa vê primeiro as do andar e do prédio dela e adiciona com um clique, sem administrador. No Windows valem as filas do servidor de impressão; no Linux, as impressoras pelo endereço. {{if .Tickets}}<a href="/painel/atendimento">Pedidos de ajuda</a>{{else}}Também: <a href="/painel/avisos">Avisos</a> · <a href="/painel/atendimento/guias">Como fazer</a>{{end}}</p>
{{if .Problems}}<div class="aviso erro" role="alert"><b>Nada foi gravado.</b><ul>{{range .Problems}}<li>{{.}}</li>{{end}}</ul></div>{{end}}
{{if .Total}}<div class="card"><form class="busca" method="get" action="/painel/atendimento/impressoras"><input type="search" name="q" value="{{.Q}}" maxlength="100" placeholder="nome, fila, prédio, andar ou sistema" aria-label="buscar impressora"><button type="submit">Buscar</button></form>
{{if .List}}<div class="tabela"><table><thead><tr><th>Impressora</th><th>Onde</th><th>Fila ou endereço</th><th>Para</th>{{if .Admin}}<th></th>{{end}}</tr></thead><tbody>
{{range .List}}<tr><td><b>{{.Name}}</b>{{if .Note}}<br><small class="muted">{{.Note}}</small>{{end}}</td><td>{{or .Place "qualquer lugar"}}</td><td><code>{{.Path}}</code></td><td>{{.For}}</td>{{if $.Admin}}<td><form method="post" action="/painel/atendimento/impressoras/{{.ID}}/apagar"><button class="perigo" type="submit">Apagar</button></form></td>{{end}}</tr>{{end}}</tbody></table></div>
{{else}}<p class="vazio"><strong>Nada com “{{.Q}}”</strong></p>{{end}}</div>
{{else}}<p class="vazio"><strong>Nenhuma impressora ainda</strong>A aba Impressoras aparece na Central quando houver a primeira.</p>{{end}}
{{if .Admin}}<div class="card" id="incluir"><div class="card-cab"><h2>Incluir uma</h2><span class="muted">a mesma fila ou endereço de novo troca os dados</span></div><form class="formulario" method="post" action="/painel/atendimento/impressoras/incluir">
<div class="campo"><label for="im-nome">Nome</label><input id="im-nome" name="nome" minlength="2" maxlength="80" required placeholder="Ex.: Colorida do corredor"></div>
<div class="campo"><label for="im-caminho">Fila ou endereço</label><input id="im-caminho" name="caminho" maxlength="340" required placeholder="\\impressao.exemplo.local\sede-2a-cor" aria-describedby="im-caminho-nota"><small class="muted" id="im-caminho-nota">Windows: a fila do servidor de impressão. Linux: o endereço da impressora, como <code>ipp://192.0.2.10</code>. A mesma impressora nos dois sistemas é uma linha para cada.</small></div>
<div class="campo"><label for="im-predio">Prédio</label><select id="im-predio" name="predio"><option value="">qualquer lugar</option>{{range .Buildings}}<option value="{{.Value}}">{{.Label}}</option>{{end}}</select></div>
<div class="campo"><label for="im-andar">Andar</label><input id="im-andar" name="andar" maxlength="200" list="im-andares" placeholder="como em Configuração › Prédios e salas"><datalist id="im-andares">{{range .Floors}}<option value="{{.}}">{{end}}</datalist></div>
<div class="campo"><label for="im-obs">Como achar</label><input id="im-obs" name="observacao" maxlength="120" placeholder="Ex.: ao lado da copa"></div>
<p class="acoes"><button type="submit">Gravar</button></p></form></div>
<div class="card"><div class="card-cab"><h2>Incluir várias</h2></div><form class="formulario" method="post" action="/painel/atendimento/impressoras/incluir">
<div class="campo"><label for="im-lista">Uma por linha: nome; fila ou endereço; prédio; andar; como achar</label><textarea id="im-lista" name="lista" rows="8" required placeholder="Colorida do corredor; \\impressao.exemplo.local\sede-2a-cor; Edifício Sede; 2º andar; ao lado da copa&#10;Colorida do corredor; ipp://192.0.2.10; Edifício Sede; 2º andar; ao lado da copa">{{.Text}}</textarea><small class="muted">Dá para colar de uma planilha. O prédio, o andar e o "como achar" podem ficar vazios. Uma linha errada, e nada é gravado.</small></div>
<p class="acoes"><button type="submit">Gravar a lista</button></p></form></div>{{end}}
{{template "fim"}}`))
