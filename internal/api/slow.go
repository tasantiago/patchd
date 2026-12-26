package api

import (
	"cmp"
	"html/template"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/tasantiago/patchd/internal/diagnose"
	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/store"
)

// Lentidão e quedas (docs/lentidao.md): a demora para ligar e os programas que fecham sozinhos, do parque
// inteiro. O agente lê a cada 6 horas o que o próprio sistema já anota.

const (
	slowFresh = 14 * 24 * time.Hour // a leitura mais velha que isso não diz nada de hoje
	maxSlow   = 50                  // linhas em cada lista
	maxCauses = 12
)

func takeExperience(st *protocol.MachineState) *protocol.Experience {
	if st == nil {
		return nil
	}
	e := st.Experience
	st.Experience = nil
	return e
}

// noteExperience guarda a leitura. É um extra do check-in: a falha vai para o log.
func (a *api) noteExperience(r *http.Request, id string, e *protocol.Experience) {
	if e == nil || e.CollectedAt.IsZero() {
		return
	}
	if err := a.store.SaveExperience(r.Context(), store.MachineExperience{MachineID: id, Data: e.Clip(), SeenAt: a.now()}); err != nil {
		a.logger.Error("lentidão e quedas: guardar", "machine_id", id, "error", err, "request_id", RequestID(r.Context()))
	}
}

// whoUses: quem estava conectado no último contato.
func whoUses(e equip) (out []string) {
	for _, u := range e.Users {
		if n := cmp.Or(u.DisplayName, u.Account); !slices.Contains(out, n) {
			out = append(out, n)
		}
	}
	return out
}

func timesText(n int) string {
	if n == 1 {
		return "1 vez"
	}
	return strconv.Itoa(n) + " vezes"
}

type slowRow struct {
	ID, Name, User, Local string
	Time, Why, Class      string
	order                 int
}

type slowProgram struct {
	diagnose.Program
	Href, When string
}

type slowView struct {
	pageBase
	Effects             []effectRow // o que começou depois de uma atualização (aftereffect.go)
	Measured            int         // computadores com a partida medida
	Reported            int         // com leitura
	Typical             string
	NSlow, NVery        int
	Causes              []diagnose.Cause
	Slow, Falls         []slowRow
	Programs            []slowProgram
	NPrograms, NFalls   int
	Program             *slowProgram // escolhido
	With                []slowRow    // os computadores dele
	SlowFrom            string
	MoreSlow, MoreFalls int
}

// slowPage: GET /painel/lentidao?programa=NOME.
func (a *api) slowPage(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	list, err := a.store.Experiences(ctx, a.now().Add(-slowFresh))
	if err != nil {
		a.internalError(w, r, "ler a lentidão do parque", err)
		return
	}
	where, err := a.equipByID(ctx)
	if err != nil {
		a.internalError(w, r, "ler os computadores", err)
		return
	}
	v := slowView{pageBase: a.base(r, "Lentidão e quedas", "lentidao"), Reported: len(list), SlowFrom: diagnose.BootTime(diagnose.BootSlow)}
	row := func(id string) slowRow {
		e := where[id]
		return slowRow{ID: id, Name: cmp.Or(e.Name, short(id)), User: strings.Join(whoUses(e), ", "), Local: e.localText()}
	}
	if v.Effects, err = a.effects(ctx, row); err != nil {
		a.internalError(w, r, "ler o que começou depois de uma atualização", err)
		return
	}
	readings := make([]diagnose.Reading, 0, len(list))
	var times []int
	for _, m := range list {
		readings = append(readings, diagnose.Reading{ID: m.MachineID, Experience: m.Data})
		if b := m.Data.Boot; b != nil && b.Typical > 0 {
			times = append(times, b.Typical)
			if b.Typical >= diagnose.BootSlow {
				x := row(m.MachineID)
				x.order, x.Time, x.Class = b.Typical, diagnose.BootTime(b.Typical), "nivel-atencao"
				if v.NSlow++; b.Typical >= diagnose.BootVerySlow {
					v.NVery++
					x.Class = "nivel-erro"
				}
				var why []string
				for _, c := range b.Slow[:min(len(b.Slow), 2)] {
					why = append(why, diagnose.BootCause(c)+" ("+diagnose.BootTime(c.Seconds)+")")
				}
				x.Why = strings.Join(why, ", ")
				v.Slow = append(v.Slow, x)
			}
		}
		if texts, weight := diagnose.Falls(m.Data); len(texts) > 0 {
			x := row(m.MachineID)
			x.order, x.Why = weight, strings.Join(texts, "; ")
			v.Falls = append(v.Falls, x)
		}
	}
	if v.Measured = len(times); v.Measured > 0 {
		slices.Sort(times)
		v.Typical = diagnose.BootTime(times[(len(times)-1)/2])
	}
	worst := func(l []slowRow) ([]slowRow, int) {
		slices.SortStableFunc(l, func(a, b slowRow) int { return cmp.Or(cmp.Compare(b.order, a.order), cmp.Compare(a.Name, b.Name)) })
		n := min(len(l), maxSlow)
		return l[:n], len(l) - n
	}
	v.NFalls = len(v.Falls)
	v.Slow, v.MoreSlow = worst(v.Slow)
	v.Falls, v.MoreFalls = worst(v.Falls)
	v.Causes = diagnose.Causes(readings)
	v.Causes = v.Causes[:min(len(v.Causes), maxCauses)]
	programs := diagnose.Programs(readings)
	v.NPrograms = len(programs)
	chosen := r.URL.Query().Get("programa")
	for i, p := range programs {
		x := slowProgram{Program: p, Href: "/painel/lentidao?" + url.Values{"programa": {p.Name}}.Encode() + "#computadores", When: ago(a.now().Sub(p.Last))}
		if chosen != "" && strings.EqualFold(p.Name, chosen) {
			v.Program = &x
			for _, id := range p.Computers {
				y := row(id)
				for _, rd := range readings {
					if rd.ID != id {
						continue
					}
					for _, c := range rd.Crashes {
						if strings.EqualFold(c.Name, p.Name) {
							y.order += c.Count
							y.Why = strings.Trim(y.Why+", "+c.Version, ", ")
						}
					}
				}
				y.Time = timesText(y.order)
				v.With = append(v.With, y)
			}
			v.With, _ = worst(v.With)
		}
		if i < maxSlow {
			v.Programs = append(v.Programs, x)
		}
	}
	a.render(w, r, http.StatusOK, "lentidao", v)
}

func init() {
	template.Must(pages.New("lentidao").Parse(`{{define "lentidao-pc"}}<td><a href="/painel/maquinas/{{.ID}}?aba=diagnostico">{{.Name}}</a>{{if .User}}<br><small class="muted">{{.User}}</small>{{end}}</td><td>{{.Local}}</td>{{end}}{{template "topo" .}}
<h1>Lentidão e quedas</h1>
{{if not .Reported}}<p class="vazio"><strong>Nenhum computador informou ainda</strong>A leitura chega nos agentes desta versão em diante, a cada 6 horas, e só depois de 10 minutos ligado.</p>
{{else}}<ul class="kpis"><li><span class="kpi"><span class="kpi-rot">Um computador liga em</span><span class="kpi-val">{{if .Measured}}{{.Typical}}{{else}}—{{end}}</span><span class="kpi-sub">o do meio, em {{.Measured}} medidos</span></span></li>
<li><span class="kpi"><span class="kpi-rot">Demoram mais de {{.SlowFrom}}</span><span class="kpi-val">{{.NSlow}}</span><span class="kpi-sub">{{.NVery}} com 5 min ou mais</span></span></li>
<li><span class="kpi"><span class="kpi-rot">Programas que caem</span><span class="kpi-val">{{.NPrograms}}</span><span class="kpi-sub">em 7 dias</span></span></li>
<li><span class="kpi"><span class="kpi-rot">Computadores que caem</span><span class="kpi-val">{{.NFalls}}</span><span class="kpi-sub">tela azul, desligar sozinho, disco</span></span></li></ul>
{{template "depois-de-atualizar" .Effects}}
{{with .Program}}<div class="card" id="computadores"><div class="card-cab"><h2>{{.Name}}</h2><a href="/painel/lentidao#programas">voltar à lista</a></div>
<p>{{if .Crashes}}Fechou sozinho {{.Crashes}}×{{end}}{{if and .Crashes .Hangs}} e {{end}}{{if .Hangs}}parou de responder {{.Hangs}}×{{end}}, em {{len .Computers}} computador(es). Última: {{.When}}.{{with .OnlyVersion}} <b>Só a versão {{.}} cai.</b>{{end}}{{with .Detail}} O mais comum: {{.}}.{{end}}</p>
<div class="tabela"><table><thead><tr><th>Computador</th><th>Lugar</th><th>Quantas</th><th>Versão</th></tr></thead><tbody>{{range $.With}}<tr>{{template "lentidao-pc" .}}<td>{{.Time}}</td><td>{{.Why}}</td></tr>{{end}}</tbody></table></div></div>{{end}}
<div class="card" id="programas"><div class="card-cab"><h2>Programas que fecham sozinhos ou param de responder</h2><span class="muted">7 dias</span></div>
{{if .Programs}}<div class="tabela"><table><thead><tr><th>Programa</th><th>Computadores</th><th>Quedas</th><th>Versões</th><th>Última</th></tr></thead><tbody>{{range .Programs}}<tr><td><a href="{{.Href}}">{{.Name}}</a>{{with .Detail}}<br><small class="muted">{{.}}</small>{{end}}</td><td>{{len .Computers}}</td><td>{{if .Crashes}}fechou {{.Crashes}}×{{end}}{{if and .Crashes .Hangs}}, {{end}}{{if .Hangs}}travou {{.Hangs}}×{{end}}</td><td>{{with .OnlyVersion}}<b>só a {{.}}</b>{{else}}{{range $i, $x := .Versions}}{{if lt $i 3}}{{if $i}}<br>{{end}}{{if $x.Version}}{{$x.Version}}{{else}}<span class="muted">não informada</span>{{end}} <small class="muted">em {{$x.Computers}}</small>{{end}}{{end}}{{end}}</td><td>{{.When}}</td></tr>{{end}}</tbody></table></div>{{else}}<p class="vazio">Nenhum programa caiu em 7 dias.</p>{{end}}</div>
<div class="card" id="causas"><div class="card-cab"><h2>O que mais atrasa a partida no parque</h2></div>
{{if .Causes}}<div class="tabela"><table><thead><tr><th>O que</th><th>Computadores</th><th>Atraso, em média</th></tr></thead><tbody>{{range .Causes}}<tr><td>{{.Text}}</td><td>{{.Computers}}</td><td>{{.Time}}</td></tr>{{end}}</tbody></table></div>{{else}}<p class="vazio">Nada apontado pelos sistemas.</p>{{end}}</div>
<div class="card" id="lentos"><div class="card-cab"><h2>Computadores que demoram para ligar</h2></div>
{{if .Slow}}<div class="tabela"><table><thead><tr><th>Computador</th><th>Lugar</th><th>Liga em</th><th>O que atrasa</th></tr></thead><tbody>{{range .Slow}}<tr>{{template "lentidao-pc" .}}<td class="{{.Class}}">{{.Time}}</td><td>{{.Why}}</td></tr>{{end}}</tbody></table></div>{{if .MoreSlow}}<p class="muted">E mais {{.MoreSlow}}.</p>{{end}}{{else}}<p class="vazio">Nenhum passa de {{.SlowFrom}}.</p>{{end}}</div>
<div class="card" id="quedas"><div class="card-cab"><h2>Computadores que caem</h2><span class="muted">7 dias</span></div>
{{if .Falls}}<div class="tabela"><table><thead><tr><th>Computador</th><th>Lugar</th><th>O que aconteceu</th></tr></thead><tbody>{{range .Falls}}<tr>{{template "lentidao-pc" .}}<td>{{.Why}}</td></tr>{{end}}</tbody></table></div>{{if .MoreFalls}}<p class="muted">E mais {{.MoreFalls}}.</p>{{end}}{{else}}<p class="vazio">Nenhum, em 7 dias.</p>{{end}}</div>{{end}}
{{template "fim" .}}`))
}
