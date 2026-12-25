package api

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"fmt"
	"html/template"
	"io"
	"net/http"
	"net/netip"
	"net/url"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/tasantiago/patchd/internal/coverage"
	"github.com/tasantiago/patchd/internal/devclass"
	"github.com/tasantiago/patchd/internal/export"
	"github.com/tasantiago/patchd/internal/integrations/visionone"
	"github.com/tasantiago/patchd/internal/panel"
	"github.com/tasantiago/patchd/internal/store"
	"github.com/tasantiago/patchd/internal/texto"
)

// Inventário › Sem o agente (docs/cobertura.md): quem não tem o agente e quem o tem parado, pelo que a Trend, os vizinhos, a Descoberta e os registros
// recusados já viram, e por uma lista do AD, do ITSM ou do patrimônio.

const (
	coveragePath = "/painel/inventario/sem-agente"
	coverageBody = coverage.MaxBytes + 1<<20
	coverageRows = 300 // as linhas de cada quadro; o CSV leva todas
	// listLooksWrong: com menos que isso da lista no patchd, em cem, ela deve ter vindo com a coluna errada.
	listLooksWrong = 5
)

// As situações, no filtro e no CSV.
const (
	covStalled = "parados"
	covMissing = "faltam"
	covQuiet   = "silencio"
	covUnused  = "fora-de-uso"
	covExtra   = "fora-da-lista"
)

// sightings: os computadores que as outras fontes viram.
func (a *api) sightings(ctx context.Context) ([]coverage.Sighting, error) {
	var out []coverage.Sighting
	var eps []visionone.EndpointRow
	var err error
	if db, ok := a.store.(interface {
		VisionOneEndpoints(ctx context.Context) ([]visionone.EndpointRow, error)
	}); ok { // só o PostgreSQL os guarda
		if eps, err = db.VisionOneEndpoints(ctx); err != nil {
			return nil, fmt.Errorf("endpoints da Trend: %w", err)
		}
	}
	for _, e := range eps {
		at := latestOf(e.EPPLastConnected, e.EDRLastConnected)
		if at.IsZero() {
			continue
		}
		out = append(out, coverage.Sighting{Source: coverage.SourceTrend, Name: e.Name, IP: visionone.IdentifyingIP(e.IPs), MachineID: e.MachineID, Weak: e.Via == visionone.ViaIP,
			System: e.OSName, At: at})
	}
	labels, err := a.store.DeviceLabels(ctx)
	if err != nil {
		return nil, fmt.Errorf("etiquetas da rede: %w", err)
	}
	reports, err := a.store.NeighborReports(ctx)
	if err != nil {
		return nil, fmt.Errorf("vizinhos: %w", err)
	}
	var names map[string]string
	if len(reports) > 0 {
		if names, err = a.machineNames(ctx); err != nil {
			return nil, err
		}
	}
	for id, list := range reports {
		for _, n := range list {
			if n.Check() != nil {
				continue
			}
			dev := classify(neighborInput(n), n.IP, labels)
			s := coverage.Sighting{Source: coverage.SourceNeighbor, Name: n.Name, IP: n.IP, MAC: n.MAC, By: cmp.Or(names[id], short(id)), At: n.SeenAt, Other: !isComputer(dev.Kind)}
			if n.Detail != nil {
				s.Name = cmp.Or(s.Name, n.Detail.NetBIOS)
			}
			if !s.Other {
				s.System = dev.KindLabel
			}
			out = append(out, s)
		}
	}
	hosts, err := a.store.DiscoveryHosts(ctx)
	if err != nil {
		return nil, fmt.Errorf("varredura da rede: %w", err)
	}
	for _, h := range hosts {
		dev := classify(devclass.Input{Name: h.Hostname, Ports: parsePorts(h.Ports)}, h.IP, labels)
		s := coverage.Sighting{Source: coverage.SourceScan, Name: h.Hostname, IP: h.IP, At: h.LastSeenAt, Other: !isComputer(dev.Kind)}
		if !s.Other {
			s.System = dev.KindLabel
		}
		out = append(out, s)
	}
	refused, err := a.store.RefusedEnrollments(ctx)
	if err != nil {
		return nil, fmt.Errorf("registros recusados: %w", err)
	}
	for _, r := range refused {
		out = append(out, coverage.Sighting{Source: coverage.SourceEnroll, Name: r.Hostname, IP: r.Address, System: refusedSystem(r.OSFamily), By: refusedWhy(r.Reason), At: r.LastAt})
	}
	return out, nil
}

func isComputer(k devclass.Kind) bool {
	return k == devclass.Windows || k == devclass.Linux || k == devclass.Mac || k == devclass.Computer
}

func latestOf(list ...*time.Time) (at time.Time) {
	for _, t := range list {
		if t != nil && t.After(at) {
			at = *t
		}
	}
	return at.UTC()
}

// coverageMachines: os computadores que têm o agente, com o que serve para reconhecê-los.
func coverageMachines(rows []store.InventoryRow) []coverage.Machine {
	out := make([]coverage.Machine, 0, len(rows))
	for _, r := range rows {
		m := coverage.Machine{ID: r.ID, Name: r.Hostname, Serial: r.Serial, System: r.OSName, IP: r.CheckinAddr, LastSeen: r.LastSeenAt}
		if r.CheckinAddr != "" {
			m.IPs = append(m.IPs, r.CheckinAddr)
		}
		if r.State != nil {
			for _, n := range r.State.Interfaces {
				if n.MAC != "" && !n.LocalMAC {
					m.MACs = append(m.MACs, n.MAC)
				}
				for _, s := range append(slices.Clone(n.IPv4), n.IPv6...) {
					if p, err := netip.ParsePrefix(s); err == nil {
						m.IPs = append(m.IPs, visionone.IdentifyingIP([]string{p.Addr().String()}))
					}
				}
			}
		}
		out = append(out, m)
	}
	return out
}

// coverageNow confere o parque de agora.
func (a *api) coverageNow(ctx context.Context) (r coverage.Report, l store.CoverageList, listed bool, err error) {
	rows, err := a.inventoryList(ctx)
	if err != nil {
		return r, l, false, err
	}
	seen, err := a.sightings(ctx)
	if err != nil {
		return r, l, false, err
	}
	if l, listed, err = a.store.CoverageList(ctx); err != nil {
		return r, l, false, fmt.Errorf("lista de conferência: %w", err)
	}
	return coverage.Build(coverage.Input{Now: a.now(), Machines: coverageMachines(rows), Sightings: seen, Items: l.Items}), l, listed, nil
}

// signText: quem viu o computador, e quando.
func signText(s coverage.Sighting, now time.Time) string {
	when := ago(now.Sub(s.At))
	switch s.Source {
	case coverage.SourceTrend:
		return "a Trend falou com ele " + when
	case coverage.SourceNeighbor:
		return s.By + " o viu na rede " + when
	case coverage.SourceScan:
		return "a Descoberta o achou na rede " + when
	case coverage.SourceEnroll:
		return "tentou se registrar " + when + " (" + s.By + ")"
	}
	return when
}

// stalledAdvice: o que fazer com o computador ligado que tem o agente parado.
func stalledAdvice(signs []coverage.Sighting) string {
	if slices.ContainsFunc(signs, func(s coverage.Sighting) bool { return s.Source == coverage.SourceEnroll }) {
		return "Ele perdeu a identidade e tenta se registrar de novo: renove o token em Configuração › Agente."
	}
	if slices.ContainsFunc(signs, coverage.Sighting.OnNetwork) {
		return "Está na rede: abra o instalador por cima, que repõe o serviço e mantém o computador."
	}
	return "Se está na rede, abra o instalador por cima. Fora dela, o agente só fala pelo relé."
}

type coverageRow struct {
	Name, Href, System, IP, Seen, Advice, Link, LinkText, Used string
	Signs                                                      []string
}

type coverageKPI struct {
	Label, Value, Sub, Href, Class string
	Active                         bool
}

type coverageView struct {
	pageBase
	Q, See                                 string
	KPIs                                   []coverageKPI
	Stalled, Missing, Quiet, Unused, Extra []coverageRow
	NStalled, NMissing, NQuiet, NUnused    int
	NExtra, Found                          int
	List                                   *coverageListView
	CSV                                    string
	NoSources                              bool // nenhuma fonte e nenhuma lista: não há com que conferir
	MaxMB                                  int
}

type coverageListView struct {
	At, By, Source, Columns                    string
	Total, With, Without, Unused, Extra, Offed int
	Wrong                                      bool
}

// coveragePage: GET /painel/inventario/sem-agente, para todos os perfis.
func (a *api) coveragePage(w http.ResponseWriter, r *http.Request) {
	a.renderCoverage(w, r, http.StatusOK, "")
}

func (a *api) renderCoverage(w http.ResponseWriter, r *http.Request, status int, problem string) {
	ctx, now := r.Context(), a.now()
	rep, list, listed, err := a.coverageNow(ctx)
	if err != nil {
		a.internalError(w, r, "conferir o parque", err)
		return
	}
	q := r.URL.Query()
	v := coverageView{pageBase: a.base(r, "Sem o agente", "inventario"), Q: texto.Clip(strings.TrimSpace(q.Get("q")), maxSearchLen), MaxMB: coverage.MaxBytes >> 20}
	v.Error = problem
	if s := q.Get("ver"); slices.Contains([]string{covStalled, covMissing, covQuiet, covUnused, covExtra}, s) {
		v.See = s
	}
	switch q.Get("lista") {
	case "nova":
		v.Flash = "Lista conferida. Ela fica guardada: a página se refaz sozinha conforme os computadores entram."
	case "apagada":
		v.Flash = "Lista apagada."
	}
	rows := a.coverageRowsOf(rep, now, v.Admin)
	unused := 0
	for _, m := range rep.Missing {
		if m.Unused {
			unused++
		}
	}
	v.NStalled, v.NMissing, v.NQuiet, v.NUnused, v.NExtra = len(rep.Stalled), rep.Absent(), len(rep.Quiet), unused, len(rep.Extra)
	href := func(see string) string { return coveragePath + "?" + url.Values{"ver": {see}}.Encode() + "#" + see }
	pc := "—"
	if p := rep.Percent(); p >= 0 {
		pc = fmt.Sprintf("%d%%", p)
	}
	v.KPIs = []coverageKPI{
		{Label: "Cobertura", Value: pc, Sub: "dos computadores que se sabe em uso têm o agente funcionando", Href: coveragePath, Active: v.See == ""},
		{Label: "Com o agente funcionando", Value: fmt.Sprint(rep.Talking), Sub: "falaram nos últimos 7 dias", Href: "/painel/inventario", Class: "v-verde"},
		{Label: "Ligados, com o agente parado", Value: fmt.Sprint(v.NStalled), Sub: "outra fonte os viu, e o agente não fala", Href: href(covStalled), Class: "v-laranja", Active: v.See == covStalled},
		{Label: "Sem o agente", Value: fmt.Sprint(v.NMissing), Sub: "vistos no último mês, ou na lista", Href: href(covMissing), Class: "v-vermelho", Active: v.See == covMissing},
		{Label: "Em silêncio", Value: fmt.Sprint(v.NQuiet), Sub: "há mais de 7 dias, e ninguém os viu ligados", Href: href(covQuiet), Class: "v-cinza", Active: v.See == covQuiet},
	}
	for _, x := range []struct {
		see string
		dst *[]coverageRow
	}{{covStalled, &v.Stalled}, {covMissing, &v.Missing}, {covQuiet, &v.Quiet}, {covUnused, &v.Unused}, {covExtra, &v.Extra}} {
		if v.See != "" && v.See != x.see || v.See == "" && x.see != covStalled && x.see != covMissing { // sem filtro, só o que pede alguém
			continue
		}
		found := filterCoverage(rows[x.see], v.Q)
		v.Found += len(found)
		*x.dst = found[:min(len(found), coverageRows)]
	}
	v.CSV = "/painel/inventario/sem-agente.csv?" + url.Values{"q": {v.Q}, "ver": {v.See}}.Encode()
	v.NoSources = !listed && len(rep.Missing) == 0 && len(rep.Stalled) == 0
	if listed {
		l := &coverageListView{At: a.stamp(list.At), By: list.By, Source: list.Source, Columns: list.Columns, Total: len(list.Items), With: rep.Listed, Unused: unused, Extra: len(rep.Extra), Offed: list.Disabled}
		for _, m := range rep.Missing {
			if m.Item != nil && !m.Unused {
				l.Without++
			}
		}
		l.Wrong = l.Total >= 10 && l.With*100 < l.Total*listLooksWrong
		v.List = l
	}
	a.render(w, r, status, "sem-agente", v)
}

// coverageRowsOf: as linhas de cada situação, como a tela as mostra.
func (a *api) coverageRowsOf(rep coverage.Report, now time.Time, admin bool) map[string][]coverageRow {
	out := map[string][]coverageRow{}
	texts := func(l []coverage.Sighting) (s []string) {
		for _, x := range l {
			s = append(s, signText(x, now))
		}
		return s
	}
	machine := func(m coverage.Machine) coverageRow {
		return coverageRow{Name: cmp.Or(m.Name, short(m.ID)), Href: machinePath(m.ID), System: dash(m.System), IP: dash(m.IP), Seen: ago(now.Sub(m.LastSeen))}
	}
	for _, s := range rep.Stalled {
		r := machine(s.Machine)
		r.Signs, r.Advice = texts(s.Signs), stalledAdvice(s.Signs)
		out[covStalled] = append(out[covStalled], r)
	}
	for _, m := range rep.Quiet {
		out[covQuiet] = append(out[covQuiet], machine(m))
	}
	for _, m := range rep.Extra {
		out[covExtra] = append(out[covExtra], machine(m))
	}
	for _, m := range rep.Missing {
		r := coverageRow{Name: cmp.Or(m.Name, "(sem nome)"), System: dash(m.System), IP: dash(m.IP), Signs: texts(m.Signs)}
		if m.Item != nil && m.Item.LastUsed != nil {
			r.Used = m.Item.LastUsed.Format("02/01/2006")
		}
		if m.Unused {
			out[covUnused] = append(out[covUnused], r)
			continue
		}
		if len(m.Signs) == 0 {
			r.Signs = []string{"só está na lista"}
			if r.Used != "" {
				r.Signs[0] += ", usado por último em " + r.Used
			}
		}
		switch {
		case !admin:
		case slices.ContainsFunc(m.Signs, func(s coverage.Sighting) bool { return s.Source == coverage.SourceEnroll }):
			r.Link, r.LinkText = agentTab+"#recusados", "Renovar o token"
		case m.IP != "" && slices.ContainsFunc(m.Signs, coverage.Sighting.OnNetwork):
			r.Link, r.LinkText = "/painel/descoberta?"+url.Values{"q": {m.IP}}.Encode()+"#resultados", "Instalar pela rede"
		}
		out[covMissing] = append(out[covMissing], r)
	}
	return out
}

func filterCoverage(rows []coverageRow, q string) []coverageRow {
	if q = strings.ToLower(q); q == "" {
		return rows
	}
	var out []coverageRow
	for _, r := range rows {
		if strings.Contains(strings.ToLower(strings.Join([]string{r.Name, r.System, r.IP, strings.Join(r.Signs, " ")}, "\x00")), q) {
			out = append(out, r)
		}
	}
	return out
}

// coverageCSV: GET /painel/inventario/sem-agente.csv, com o mesmo filtro. Sem ele, tudo.
func (a *api) coverageCSV(w http.ResponseWriter, r *http.Request) {
	rep, _, _, err := a.coverageNow(r.Context())
	if err != nil {
		a.internalError(w, r, "conferir o parque", err)
		return
	}
	now, q := a.now(), r.URL.Query()
	rows := a.coverageRowsOf(rep, now, false)
	see, search := q.Get("ver"), texto.Clip(strings.TrimSpace(q.Get("q")), maxSearchLen)
	labels := []struct{ see, label string }{{covStalled, "ligado, com o agente parado"}, {covMissing, "sem o agente"}, {covQuiet, "em silêncio"}, {covUnused, "sem o agente, parece fora de uso"}, {covExtra, "com o agente, fora da lista"}}
	var out [][]string
	for _, l := range labels {
		if see != "" && see != l.see {
			continue
		}
		for _, x := range filterCoverage(rows[l.see], search) {
			out = append(out, []string{x.Name, l.label, strings.Trim(x.System, "—"), strings.Trim(x.IP, "—"), strings.Join(x.Signs, "; "), x.Seen, x.Used})
		}
	}
	a.sendCSV(w, r, "patchd-sem-agente-"+now.UTC().Format("20060102-1504")+".csv", len(out), func(b *bytes.Buffer) error {
		return export.Table(b, []string{"computador", "situacao", "sistema", "ip", "quem_viu", "ultimo_contato_do_agente", "ultimo_uso_na_lista"}, out)
	})
}

// coverageListAction: POST /painel/inventario/sem-agente/lista (multipart: arquivo ou texto), só admin.
func (a *api) coverageListAction(w http.ResponseWriter, r *http.Request, s panel.Session) {
	fail := func(why string) {
		a.renderCoverage(w, r, http.StatusUnprocessableEntity, "A lista não foi lida: "+why+".")
	}
	r.Body = http.MaxBytesReader(w, r.Body, coverageBody)
	if err := r.ParseMultipartForm(1 << 20); err != nil {
		if errors.As(err, new(*http.MaxBytesError)) {
			fail(fmt.Sprintf("o arquivo passa de %d MB", coverage.MaxBytes>>20))
			return
		}
		fail("o formulário chegou pela metade")
		return
	}
	defer func() { _ = r.MultipartForm.RemoveAll() }()
	var in io.Reader = strings.NewReader(r.PostFormValue("texto"))
	source := ""
	if f, hdr, err := r.FormFile("arquivo"); err == nil {
		defer f.Close()
		in, source = f, texto.Clip(filepath.Base(strings.ReplaceAll(hdr.Filename, `\`, "/")), 200)
	}
	p, err := coverage.Parse(in, a.now())
	if err != nil {
		fail(err.Error())
		return
	}
	l := store.CoverageList{Items: p.Items, Source: source, Columns: strings.Join(p.Columns, ", "), Disabled: p.Disabled, By: s.Username, At: a.now().UTC()}
	if err := a.store.SaveCoverageList(r.Context(), l); err != nil {
		a.internalError(w, r, "guardar a lista", err)
		return
	}
	a.audit(r, s, "cobertura.lista", source, fmt.Sprintf("%d computador(es) · %d linha(s) sem computador · %d repetida(s) · %d conta(s) desabilitada(s)", len(p.Items), p.Skipped, p.Duplicates, p.Disabled))
	http.Redirect(w, r, coveragePath+"?lista=nova", http.StatusSeeOther)
}

// coverageClearAction: POST /painel/inventario/sem-agente/lista/apagar, só admin.
func (a *api) coverageClearAction(w http.ResponseWriter, r *http.Request, s panel.Session) {
	had, err := a.store.DeleteCoverageList(r.Context())
	if err != nil {
		a.internalError(w, r, "apagar a lista", err)
		return
	}
	if had {
		a.audit(r, s, "cobertura.lista_apagar", "", "")
	}
	http.Redirect(w, r, coveragePath+"?lista=apagada", http.StatusSeeOther)
}

var _ = template.Must(pages.New("sem-agente").Parse(`{{template "topo" .}}
<h1>Inventário <span class="muted">› Sem o agente</span></h1>
{{template "inventario-abas" "sem-agente"}}
<p class="muted">Quem não tem o agente, e quem o tem parado: pelo que a Trend, os vizinhos na rede, a Descoberta e os registros recusados já viram, e por uma lista sua.</p>
<ul class="kpis">{{range .KPIs}}<li><a class="kpi{{if .Active}} ativo{{end}}" href="{{.Href}}"><span class="kpi-rot">{{.Label}}</span><span class="kpi-val {{if eq .Value "0"}}v-zero{{else}}{{.Class}}{{end}}">{{.Value}}</span><span class="kpi-sub">{{.Sub}}</span></a></li>{{end}}</ul>
{{with .List}}<div class="card" id="lista"><div class="card-cab"><h2>A lista de conferência</h2><span class="muted">{{.At}}, por {{.By}}{{with .Source}} · <code>{{.}}</code>{{end}}</span></div>
<p><b>{{.Total}}</b> na lista: <b>{{.With}}</b> têm o agente, <a href="?ver=faltam#faltam"><b>{{.Without}}</b> não têm</a>{{if .Unused}} e <a href="?ver=fora-de-uso#fora-de-uso"><b>{{.Unused}}</b> parecem fora de uso</a>, sem ninguém entrar há mais de 90 dias{{end}}.{{if .Extra}} <a href="?ver=fora-da-lista#fora-da-lista"><b>{{.Extra}}</b> têm o agente e não estão nela</a>.{{end}}{{if .Offed}} <span class="muted">{{.Offed}} conta(s) desabilitada(s) ficaram de fora.</span>{{end}}{{with .Columns}} <span class="muted">Colunas usadas: {{.}}.</span>{{end}}</p>
{{if .Wrong}}<p class="aviso atencao">Quase nenhum computador da lista está no patchd. Confira se a coluna usada é mesmo a do computador.</p>{{end}}
{{if $.Admin}}<form class="inline" method="post" action="/painel/inventario/sem-agente/lista/apagar"><button class="sec" type="submit">Apagar a lista</button></form>{{end}}</div>{{end}}
{{if .Admin}}<details class="card recolhido"{{if or .Error .NoSources}} open{{end}}><summary>{{if .List}}Conferir com outra lista{{else}}Conferir com uma lista do AD, do ITSM ou do patrimônio{{end}}</summary>
<form method="post" action="/painel/inventario/sem-agente/lista" enctype="multipart/form-data">
<p><label for="lista-texto">Cole os nomes, um por linha, ou as células copiadas do Excel, com o cabeçalho:</label></p>
<textarea id="lista-texto" name="texto" rows="6" placeholder="EQ077001&#10;EQ077002"></textarea>
<p><label>ou envie o CSV: <input type="file" name="arquivo" accept=".csv,.txt,text/csv,text/plain"></label> <span class="muted">até {{.MaxMB}} MB</span></p>
<p><button type="submit">Conferir</button> <span class="muted">Servem as colunas Nome (ou Computador, Hostname, Name), Serial e Tombo; o último logon, se vier, separa o que parece fora de uso. O resto do arquivo não é guardado.</span></p></form>
<details><summary>Como tirar a lista do AD</summary><p class="muted">Num computador com as ferramentas do AD (RSAT), no PowerShell. Só lê:</p>
<pre class="comando">Get-ADComputer -Filter 'Enabled -eq $true' -Properties OperatingSystem, LastLogonDate | Select-Object Name, OperatingSystem, LastLogonDate | Export-Csv computadores.csv -NoTypeInformation -Encoding UTF8</pre></details></details>{{end}}
{{if .NoSources}}<p class="vazio"><strong>Nada a mostrar ainda.</strong> Ninguém viu um computador sem o agente. Para conferir de verdade, {{if .Admin}}cole acima a lista dos que existem{{else}}peça a quem administra que envie a lista dos que existem{{end}}, ou ligue os <a href="/painel/configuracao?aba=parametros">vizinhos na rede</a> e o Vision One.</p>{{end}}
<form class="busca" method="get" action="/painel/inventario/sem-agente">{{if .See}}<input type="hidden" name="ver" value="{{.See}}">{{end}}<input type="search" name="q" value="{{.Q}}" maxlength="100" placeholder="nome, sistema, IP ou quem viu" aria-label="buscar"><button type="submit">Buscar</button>{{if or .Q .See}} <a class="btn" href="/painel/inventario/sem-agente">Limpar</a>{{end}} <a class="btn" href="{{.CSV}}">CSV</a></form>
{{if or (eq .See "parados") (and (eq .See "") .Stalled)}}<div class="card" id="parados"><div class="card-cab"><h2>Ligados, com o agente parado</h2><span class="muted">{{.NStalled}}</span></div>
{{if .Stalled}}<div class="tabela"><table><thead><tr><th>Computador</th><th>O agente falou</th><th>Quem o viu ligado depois</th><th>O que fazer</th></tr></thead>
<tbody>{{range .Stalled}}<tr><td><a href="{{.Href}}"><b>{{.Name}}</b></a><br><small class="muted">{{.System}}</small></td><td class="nowrap">{{.Seen}}</td><td>{{range $i, $s := .Signs}}{{if $i}}<br>{{end}}{{$s}}{{end}}</td><td>{{.Advice}}</td></tr>{{end}}</tbody></table></div>
{{else}}<p class="muted">Nenhum{{if .Q}} com essa busca{{end}}.</p>{{end}}</div>{{end}}
{{if or (eq .See "faltam") (and (eq .See "") .Missing)}}<div class="card" id="faltam"><div class="card-cab"><h2>Sem o agente</h2><span class="muted">{{.NMissing}}{{if gt .NMissing (len .Missing)}}, os {{len .Missing}} primeiros; o CSV leva todos{{end}}</span></div>
{{if .Missing}}<p class="muted">Para instalar em muitos: a <a href="/painel/configuracao?aba=agente">GPO com o instalador</a> alcança os que ligarem na rede. Num só, dois cliques no arquivo.</p>
<div class="tabela"><table><thead><tr><th>Computador</th><th>Sistema</th><th>IP</th><th>Quem o viu</th><th></th></tr></thead>
<tbody>{{range .Missing}}<tr><td><b>{{.Name}}</b></td><td>{{.System}}</td><td><code>{{.IP}}</code></td><td>{{range $i, $s := .Signs}}{{if $i}}<br>{{end}}{{$s}}{{end}}</td><td class="nowrap">{{if .Link}}<a href="{{.Link}}">{{.LinkText}}</a>{{end}}</td></tr>{{end}}</tbody></table></div>
{{else}}<p class="muted">Nenhum{{if .Q}} com essa busca{{end}}.</p>{{end}}</div>{{end}}
{{if eq .See "silencio"}}<div class="card" id="silencio"><div class="card-cab"><h2>Em silêncio</h2><span class="muted">{{.NQuiet}}</span></div>
<p class="muted">Têm o agente, não falam há mais de 7 dias, e nenhuma outra fonte os viu ligados: desligados, guardados, fora da rede sem o relé, ou já fora de uso. Os que não voltam podem ser aposentados.</p>{{template "cobertura-maquinas" .Quiet}}</div>{{end}}
{{if eq .See "fora-de-uso"}}<div class="card" id="fora-de-uso"><div class="card-cab"><h2>Na lista, e parecem fora de uso</h2><span class="muted">{{.NUnused}}</span></div>
<p class="muted">Sem o agente, e a lista diz que ninguém entra neles há mais de 90 dias. Não contam na cobertura. No AD, são contas a limpar.</p>
{{if .Unused}}<div class="tabela"><table><thead><tr><th>Computador</th><th>Sistema</th><th>Último uso, pela lista</th></tr></thead><tbody>{{range .Unused}}<tr><td><b>{{.Name}}</b></td><td>{{.System}}</td><td>{{.Used}}</td></tr>{{end}}</tbody></table></div>{{else}}<p class="muted">Nenhum.</p>{{end}}</div>{{end}}
{{if eq .See "fora-da-lista"}}<div class="card" id="fora-da-lista"><div class="card-cab"><h2>Com o agente, e fora da lista</h2><span class="muted">{{.NExtra}}</span></div>
<p class="muted">Computador novo, fora do domínio, com outro nome, ou que não devia estar aqui.</p>{{template "cobertura-maquinas" .Extra}}</div>{{end}}
{{template "fim"}}`))

var _ = template.Must(pages.New("cobertura-maquinas").Parse(`{{if .}}<div class="tabela"><table><thead><tr><th>Computador</th><th>Sistema</th><th>IP</th><th>O agente falou</th></tr></thead><tbody>{{range .}}<tr><td><a href="{{.Href}}"><b>{{.Name}}</b></a></td><td>{{.System}}</td><td><code>{{.IP}}</code></td><td class="nowrap">{{.Seen}}</td></tr>{{end}}</tbody></table></div>{{else}}<p class="muted">Nenhum.</p>{{end}}`))
