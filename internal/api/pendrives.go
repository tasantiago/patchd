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

	"github.com/tasantiago/patchd/internal/panel"
	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/store"
	"github.com/tasantiago/patchd/internal/texto"
)

// Pen drives (docs/pen-drives.md): "em que outros computadores este pen drive esteve?". O agente anota o
// modelo e o número de série dos discos USB, só com o parâmetro ligado; nunca os arquivos.

// PenDrivesKey: anotar os pen drives ("1") ou não ("0").
const PenDrivesKey = "PATCHD_PEN_DRIVES"

const (
	penDriveDays = 90
	maxPenDrives = 5000
	penDrivePage = 100
)

func (a *api) penDrivesOn() bool { return a.params != nil && a.params.Value(PenDrivesKey) == "1" }

// takeUSB tira os discos USB do estado: eles têm a tabela deles.
func (a *api) takeUSB(st *protocol.MachineState) []protocol.USBDevice {
	if st == nil {
		return nil
	}
	l := st.USB
	st.USB = nil
	if !a.penDrivesOn() { // desligado há pouco: o agente ainda não sabe, e nada é guardado
		return nil
	}
	return protocol.ClipUSBDevices(l, a.now())
}

// noteUSB guarda. É um extra do check-in: a falha vai para o log, e o agente repete por 24 horas.
func (a *api) noteUSB(r *http.Request, id string, l []protocol.USBDevice) {
	if len(l) == 0 {
		return
	}
	if err := a.store.SaveUSBDevices(r.Context(), id, l); err != nil {
		a.logger.Error("pen drives: guardar", "machine_id", id, "error", err, "request_id", RequestID(r.Context()))
	}
}

type penDriveRow struct {
	ID, Machine, Place, Name, Serial, Size, First, Last string
	Elsewhere                                           int // em quantos outros computadores esteve
	Href                                                string
}

type penDrivesView struct {
	pageBase
	On     bool
	Q      string
	Many   bool // só os que estiveram em mais de um computador
	Rows   []penDriveRow
	Found  int
	More   bool
	Days   int
	All    string
	OnlyMo string
	NMany  int
}

// sameUSB: o mesmo aparelho. Sem número de série não dá para saber, e cada um conta sozinho.
func sameUSB(d store.USBDevice) string {
	if d.Serial == "" {
		return ""
	}
	return strings.ToLower(d.Serial + "\x00" + d.Name)
}

func penDrivesHref(q string, many bool) string {
	v := url.Values{}
	if q != "" {
		v.Set("q", q)
	}
	if many {
		v.Set("ver", "varios")
	}
	if len(v) == 0 {
		return "/painel/seguranca/pen-drives"
	}
	return "/painel/seguranca/pen-drives?" + v.Encode()
}

// penDriveMachines: em quais computadores cada aparelho esteve.
func penDriveMachines(all []store.USBDevice) map[string]map[string]bool {
	out := map[string]map[string]bool{}
	for _, d := range all {
		if k := sameUSB(d); k != "" {
			if out[k] == nil {
				out[k] = map[string]bool{}
			}
			out[k][d.MachineID] = true
		}
	}
	return out
}

func (a *api) penDriveRow(d store.USBDevice, where map[string]map[string]bool, eq map[string]equip) penDriveRow {
	e := eq[d.MachineID]
	r := penDriveRow{ID: d.MachineID, Machine: cmp.Or(e.Name, short(d.MachineID)), Place: e.localText(), Name: d.Name, Serial: d.Serial, First: a.stamp(d.FirstAt), Last: a.stamp(d.LastAt)}
	if d.Bytes > 0 {
		r.Size = fmt.Sprintf("%d GB", (d.Bytes+5e8)/1e9)
	}
	if k := sameUSB(d); k != "" {
		r.Elsewhere = len(where[k])
		if where[k][d.MachineID] {
			r.Elsewhere--
		}
		r.Href = penDrivesHref(d.Serial, false)
	}
	return r
}

func (a *api) penDriveList(ctx context.Context) ([]store.USBDevice, error) {
	return a.store.USBDevices(ctx, store.USBFilter{Since: a.now().AddDate(0, 0, -penDriveDays), Limit: maxPenDrives})
}

// penDrivesPage: GET /painel/seguranca/pen-drives?q=&ver=varios.
func (a *api) penDrivesPage(w http.ResponseWriter, r *http.Request, s panel.Session) {
	ctx := r.Context()
	v := penDrivesView{pageBase: a.baseFor(ctx, s, "Pen drives", "pen-drives"), On: a.penDrivesOn(), Days: penDriveDays,
		Q: strings.TrimSpace(texto.Clip(r.URL.Query().Get("q"), maxSearchLen)), Many: r.URL.Query().Get("ver") == "varios"}
	all, err := a.penDriveList(ctx)
	if err != nil {
		a.internalError(w, r, "ler os pen drives", err)
		return
	}
	eq, err := a.equipByID(ctx)
	if err != nil {
		a.internalError(w, r, "ler os computadores", err)
		return
	}
	where, needle := penDriveMachines(all), strings.ToLower(v.Q)
	for _, m := range where {
		if len(m) > 1 {
			v.NMany++
		}
	}
	if v.Many { // o mesmo aparelho junto, na ordem em que passou pelos computadores
		all = slices.DeleteFunc(all, func(d store.USBDevice) bool { return len(where[sameUSB(d)]) < 2 })
		slices.SortStableFunc(all, func(x, y store.USBDevice) int {
			return cmp.Or(cmp.Compare(sameUSB(x), sameUSB(y)), x.FirstAt.Compare(y.FirstAt))
		})
	}
	for _, d := range all {
		row := a.penDriveRow(d, where, eq)
		if needle != "" && !strings.Contains(strings.ToLower(strings.Join([]string{d.Name, d.Serial, row.Machine, row.Place}, "\n")), needle) {
			continue
		}
		if v.Found++; len(v.Rows) < penDrivePage {
			v.Rows = append(v.Rows, row)
		}
	}
	v.More, v.All, v.OnlyMo = v.Found > len(v.Rows), penDrivesHref(v.Q, false), penDrivesHref(v.Q, true)
	a.render(w, r, http.StatusOK, "pen-drives", v)
}

// machinePenDrives: os deste computador, para a aba Segurança.
func (a *api) machinePenDrives(ctx context.Context, id string) ([]penDriveRow, error) {
	mine, err := a.store.USBDevices(ctx, store.USBFilter{MachineID: id, Since: a.now().AddDate(0, 0, -penDriveDays), Limit: 30})
	if err != nil || len(mine) == 0 {
		return nil, err
	}
	all, err := a.penDriveList(ctx)
	if err != nil {
		return nil, err
	}
	where := penDriveMachines(all)
	var out []penDriveRow
	for _, d := range mine {
		out = append(out, a.penDriveRow(d, where, nil))
	}
	return out, nil
}

func init() {
	template.Must(pages.New("pen-drives-aba").Parse(`{{define "pen-drives-aba"}}{{if .}}<div class="card" id="pen-drives"><div class="card-cab"><h2>Pen drives e discos USB</h2><a href="/painel/seguranca/pen-drives">todos os computadores</a></div>
<div class="tabela"><table><thead><tr><th>Aparelho</th><th>Número de série</th><th>Primeira vez</th><th>Última vez</th></tr></thead><tbody>
{{range .}}<tr><td>{{.Name}}{{if .Size}} <small class="muted">{{.Size}}</small>{{end}}</td><td>{{if .Serial}}<code>{{.Serial}}</code>{{if .Elsewhere}}<br><small><a href="{{.Href}}">esteve em mais {{.Elsewhere}}</a></small>{{end}}{{else}}<span class="muted">não tem</span>{{end}}</td><td class="nowrap">{{.First}}</td><td class="nowrap">{{.Last}}</td></tr>{{end}}</tbody></table></div></div>{{end}}{{end}}`))
	template.Must(pages.New("pen-drives").Parse(`{{template "topo" .}}
<h1>Pen drives</h1>
<p class="muted">Os pen drives e discos USB ligados nos últimos {{.Days}} dias: o modelo, o número de série e quando. Nunca os arquivos. Serve para saber por onde passou o que levou um vírus.</p>
{{if not .On}}<p class="aviso atencao">A anotação está <b>desligada</b>{{if .Rows}}: abaixo, o que já havia sido visto{{end}}.{{if .Admin}} Ligue em <a href="/painel/configuracao?aba=parametros">Configuração › Parâmetros › Segurança dos dispositivos</a>, depois de avisar quem usa os computadores.{{end}}</p>{{end}}
<nav class="abas" aria-label="quais"><a href="{{.All}}"{{if not .Many}} class="ativa" aria-current="page"{{end}}>Todos</a><a href="{{.OnlyMo}}"{{if .Many}} class="ativa" aria-current="page"{{end}}>Em mais de um computador <span class="cont">{{.NMany}}</span></a></nav>
<div class="card"><form class="busca" method="get" action="/painel/seguranca/pen-drives">{{if .Many}}<input type="hidden" name="ver" value="varios">{{end}}<input type="search" name="q" value="{{.Q}}" maxlength="100" placeholder="número de série, modelo, computador, local" aria-label="buscar pen drive"><button type="submit">Buscar</button></form>
{{if .Rows}}<div class="tabela"><table><thead><tr><th>Aparelho</th><th>Número de série</th><th>Computador</th><th>Primeira vez</th><th>Última vez</th></tr></thead><tbody>
{{range .Rows}}<tr><td>{{.Name}}{{if .Size}} <small class="muted">{{.Size}}</small>{{end}}</td><td>{{if .Serial}}<code>{{.Serial}}</code>{{if and .Elsewhere (not $.Many)}}<br><small><a href="{{.Href}}">esteve em mais {{.Elsewhere}}</a></small>{{end}}{{else}}<span class="muted">não tem</span>{{end}}</td><td><a href="/painel/maquinas/{{.ID}}?aba=seguranca#pen-drives">{{.Machine}}</a>{{if .Place}}<br><small class="muted">{{.Place}}</small>{{end}}</td><td class="nowrap">{{.First}}</td><td class="nowrap">{{.Last}}</td></tr>{{end}}</tbody></table></div>
{{if .More}}<p class="muted">Os primeiros {{len .Rows}} de {{.Found}}. Busque para achar o resto.</p>{{end}}
{{else}}<p class="vazio"><strong>Nenhum pen drive aqui</strong>{{if .Q}}Nada com “{{.Q}}”.{{else if .Many}}Nenhum esteve em mais de um computador.{{else if .On}}Os agentes desta versão em diante informam no check-in, de hora em hora.{{else}}Nada foi anotado.{{end}}</p>{{end}}</div>
{{template "fim" .}}`))
}
