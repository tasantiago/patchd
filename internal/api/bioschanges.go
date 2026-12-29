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

	"github.com/tasantiago/patchd/internal/bioschange"
	"github.com/tasantiago/patchd/internal/biosconfig"
	"github.com/tasantiago/patchd/internal/biosplain"
	"github.com/tasantiago/patchd/internal/jobs"
	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/siem"
	"github.com/tasantiago/patchd/internal/store"
	"github.com/tasantiago/patchd/internal/texto"
)

// O que mudou na BIOS, e se foi o patchd (docs/bios-mudancas.md). Cada inventário novo é comparado com o anterior do mesmo computador.

const (
	biosChangesURL  = "/painel/bios/mudancas"
	biosChangesDays = 90
	biosChangesMax  = 200 // linhas da página
	// biosAskedFor: por quanto tempo um pedido do patchd ainda explica uma mudança. Ela só aparece depois do reinício, e o computador pode passar semanas desligado.
	biosAskedFor  = 60 * 24 * time.Hour
	biosAskedJobs = 100
)

// noteBIOSChanges guarda o que mudou de um inventário para o outro. Um defeito aqui não derruba o inventário: fica no log.
func (a *api) noteBIOSChanges(ctx context.Context, id string, old protocol.InventoryReport, now protocol.InventoryReport) {
	changes := bioschange.Diff(old.Hardware, now.Hardware)
	if len(changes) == 0 {
		return
	}
	asked, err := a.biosAsked(ctx, id)
	if err != nil {
		a.logger.Error("BIOS: não deu para saber quem pediu a mudança", "machine_id", id, "error", err)
	}
	bioschange.Attribute(changes, asked)
	if err := a.store.AddBIOSChanges(ctx, id, a.now(), changes); err != nil {
		a.logger.Error("BIOS: mudança não guardada", "machine_id", id, "error", err)
		return
	}
	var open []string
	for _, c := range changes {
		if c.Weaker && c.Cause != bioschange.ByPatchd {
			open = append(open, c.Text())
		}
	}
	if len(open) > 0 {
		a.logger.Warn("BIOS: proteção tirada por fora do patchd", "machine_id", id, "mudancas", open)
		a.security(ctx, store.SecurityEvent{Action: siem.BIOSOpened, MachineID: id, Target: now.OS.Hostname, Detail: texto.Clip(strings.Join(open, "; "), 500)})
	}
}

// biosAsked: o que os jobs do patchd pediram à BIOS deste computador, do mais novo ao mais velho.
func (a *api) biosAsked(ctx context.Context, id string) (out []bioschange.Asked, err error) {
	list, err := a.store.Jobs(ctx, id, biosAskedJobs)
	if err != nil {
		return nil, err
	}
	since := a.now().Add(-biosAskedFor)
	for _, j := range list {
		if j.CreatedAt.Before(since) || j.DeliveredAt == nil || (j.Type != jobs.TypeBIOSSettings && j.Type != jobs.TypeBIOSPassword) {
			continue
		}
		x := bioschange.Asked{Job: j.ID, Password: j.Type == jobs.TypeBIOSPassword}
		if !x.Password {
			full, _, err := a.store.JobForMachine(ctx, id, j.ID)
			if err != nil {
				return nil, err
			}
			p, err := jobPayloadBIOSSettings(full.Payload)
			if err != nil {
				continue
			}
			x.Changes = p.Changes
		}
		out = append(out, x)
	}
	return out, nil
}

// biosChangeGroup: o que um inventário mostrou de uma vez, com a mesma origem.
type biosChangeGroup struct {
	MachineID, Host string
	At              time.Time
	When            string
	Cause, Label    string
	Job             int64
	Weaker          bool
	Lines           []string
	More            int
	raw             []store.BIOSChange
	// Na aba do computador: o que ainda está como a mudança deixou, e o patchd consegue pôr de volta.
	Undo     []biosUndo
	UndoRisk bool
}

// biosUndo: uma configuração a voltar ao valor de antes.
type biosUndo struct{ Name, Value, Text string }

// undoBIOSChanges diz o que dá para desfazer em cada grupo: só a última mudança de cada configuração, se o inventário ainda mostra o valor que ela deixou e a BIOS
// aceita o de antes. A senha e a versão não voltam por aqui. O pedido é o mesmo do formulário dos parâmetros, com as mesmas conferências.
func undoBIOSChanges(groups []biosChangeGroup, settings []protocol.BIOSSetting) {
	now := make(map[string]protocol.BIOSSetting, len(settings))
	for _, s := range settings {
		now[s.Name] = s
	}
	seen := map[string]bool{}
	for i := range groups {
		g := &groups[i]
		for _, c := range g.raw {
			s, ok := now[c.Name]
			if seen[c.Name] || !ok {
				continue
			}
			seen[c.Name] = true
			if s.Value != c.To || c.From == c.To || len(g.Undo) == biosconfig.MaxChanges || biosconfig.CheckChange(s, biosconfig.Change{Name: c.Name, Value: c.From}) != nil {
				continue
			}
			rule, _ := biosconfig.Lookup(c.Name)
			g.UndoRisk = g.UndoRisk || rule.Risk
			g.Undo = append(g.Undo, biosUndo{c.Name, c.From, fmt.Sprintf("%s: %s → %s", biosplain.Title(c.Name), biosplain.Value(c.Name, c.To), biosplain.Value(c.Name, c.From))})
		}
	}
}

const biosChangeLines = 8

var biosCauseLabel = map[string]string{bioschange.ByPatchd: "pelo patchd", bioschange.ByVersion: "junto com a BIOS nova", bioschange.Outside: "por fora do patchd"}

// groupBIOSChanges junta as mudanças, que vêm da mais nova para a mais velha. As que abriram uma porta vão na frente.
func (a *api) groupBIOSChanges(list []store.BIOSChange) (out []biosChangeGroup) {
	at := map[string]int{}
	list = slices.Clone(list)
	slices.SortStableFunc(list, func(x, y store.BIOSChange) int {
		return cmp.Or(y.At.Compare(x.At), cmp.Compare(x.MachineID, y.MachineID), cmp.Compare(btoi(y.Weaker), btoi(x.Weaker)), cmp.Compare(x.ID, y.ID))
	})
	for _, c := range list {
		key := fmt.Sprint(c.MachineID, c.At.UnixNano(), c.Cause, c.Job)
		i, ok := at[key]
		if !ok {
			i = len(out)
			at[key] = i
			out = append(out, biosChangeGroup{MachineID: c.MachineID, At: c.At, When: a.stamp(c.At), Cause: c.Cause, Label: biosCauseLabel[c.Cause], Job: c.Job})
		}
		g := &out[i]
		g.Weaker = g.Weaker || c.Weaker
		g.raw = append(g.raw, c)
		if len(g.Lines) == biosChangeLines {
			g.More++
			continue
		}
		g.Lines = append(g.Lines, c.Text())
	}
	return out
}

// timelineBIOS: as mudanças na linha do tempo.
func (a *api) timelineBIOS(ctx context.Context, id string, since time.Time) ([]timelineItem, error) {
	list, err := a.store.BIOSChanges(ctx, store.BIOSChangeFilter{MachineID: id, Since: since, Limit: 500})
	if err != nil {
		return nil, err
	}
	var out []timelineItem
	for _, g := range a.groupBIOSChanges(list) {
		it := timelineItem{At: g.At, Kind: "bios", Title: "A BIOS mudou, " + g.Label, Text: strings.Join(g.Lines, "; "), Href: machinePath(id) + "?aba=bios"}
		if g.More > 0 {
			it.Text += fmt.Sprintf("; e mais %d", g.More)
		}
		switch {
		case g.Weaker && g.Cause != bioschange.ByPatchd:
			it.Level = "erro"
		case g.Cause == bioschange.Outside:
			it.Level = "atencao"
		}
		out = append(out, it)
	}
	return out, nil
}

type biosChangesView struct {
	pageBase
	Days, More int
	See        string
	Tabs       []programTab
	Rows       []biosChangeGroup
}

// biosChangesPage: GET /painel/bios/mudancas (ver=fora, o de fábrica; ver=menos; ver=todas).
func (a *api) biosChangesPage(w http.ResponseWriter, r *http.Request) {
	f := store.BIOSChangeFilter{Since: a.now().AddDate(0, 0, -biosChangesDays), Limit: 5000}
	v := biosChangesView{pageBase: a.base(r, "Mudanças na BIOS", "bios"), Days: biosChangesDays, See: r.URL.Query().Get("ver")}
	switch v.See {
	case "todas":
	case "menos":
		f.Weaker = true
	default:
		v.See, f.Cause = "fora", bioschange.Outside
	}
	list, err := a.store.BIOSChanges(r.Context(), f)
	if err != nil {
		a.internalError(w, r, "ler as mudanças da BIOS", err)
		return
	}
	for _, t := range [][2]string{{"fora", "Por fora do patchd"}, {"menos", "Ficou menos protegido"}, {"todas", "Todas"}} {
		v.Tabs = append(v.Tabs, programTab{Label: t[1], Href: biosChangesURL + "?" + url.Values{"ver": {t[0]}}.Encode(), Active: v.See == t[0]})
	}
	v.Rows = a.groupBIOSChanges(list)
	if n := len(v.Rows) - biosChangesMax; n > 0 {
		v.Rows, v.More = v.Rows[:biosChangesMax], n
	}
	ms, err := a.store.Machines(r.Context())
	if err != nil {
		a.internalError(w, r, "ler as máquinas", err)
		return
	}
	names := make(map[string]string, len(ms))
	for _, m := range ms {
		names[m.ID] = m.Hostname
	}
	for i := range v.Rows {
		v.Rows[i].Host = cmp.Or(names[v.Rows[i].MachineID], short(v.Rows[i].MachineID))
	}
	a.render(w, r, http.StatusOK, "bios-mudancas", v)
}

const biosChangeCells = `<td>{{range $i, $l := .Lines}}{{if $i}}<br>{{end}}{{$l}}{{end}}{{if .More}}<br><span class="muted">e mais {{.More}}</span>{{end}}</td>
<td><span class="{{if eq .Cause "patchd"}}muted{{else if .Weaker}}nivel-erro{{else if eq .Cause "por_fora"}}nivel-atencao{{else}}muted{{end}}">{{.Label}}{{if .Job}}, tarefa {{.Job}}{{end}}</span></td>`

func init() {
	template.Must(pages.New("bios-mudancas").Parse(`{{template "topo" .}}
<p><a href="/painel/bios">← Controle da BIOS</a></p>
<h1>Mudanças na BIOS</h1>
<p class="muted">O que mudou nos últimos {{.Days}} dias, de um inventário para o seguinte. <b>Por fora</b> é o que nenhum pedido do patchd explica: alguém mexeu na tela da BIOS, ou outro programa gravou.</p>
<nav class="abas" aria-label="filtro">{{range .Tabs}}<a href="{{.Href}}"{{if .Active}} class="ativa" aria-current="page"{{end}}>{{.Label}}</a>{{end}}</nav>
{{if .Rows}}<div class="card"><div class="tabela"><table><thead><tr><th>Computador</th><th>O que mudou</th><th>De onde veio</th></tr></thead><tbody>
{{range .Rows}}<tr><td><a href="/painel/maquinas/{{.MachineID}}?aba=bios">{{.Host}}</a><br><small class="muted">{{.When}}</small></td>` + biosChangeCells + `</tr>{{end}}</tbody></table></div></div>
{{if .More}}<p class="muted">E mais {{.More}}, mais antigas.</p>{{end}}
{{else}}<p class="vazio"><strong>Nada mudou</strong>{{if eq .See "fora"}}Nenhuma BIOS mudou por fora do patchd neste período.{{else if eq .See "menos"}}Nenhum computador ficou menos protegido neste período.{{else}}Nenhuma mudança na BIOS neste período.{{end}}</p>{{end}}
{{template "fim" .}}`))
}
