package api

import (
	"bytes"
	"cmp"
	"context"
	"html/template"
	"net/http"
	"net/url"
	"slices"

	"github.com/tasantiago/patchd/internal/biosver"
	"github.com/tasantiago/patchd/internal/export"
	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/secureboot"
	"github.com/tasantiago/patchd/internal/texto"
)

// Os certificados do Secure Boot (docs/bios-certificados.md): quem ainda confia só nos de 2011, que venceram em 2026. Só leitura: quem os troca é o Windows Update, ou a
// política da casa.

const biosCertsURL = "/painel/bios/certificados"

const (
	certFailed  = "erro"
	certOld     = "antigos"
	certMoving  = "andamento"
	certNew     = "novos"
	certOff     = "desligado"
	certUnknown = "nao-sei"
)

var certStates = []biosVerState{
	{certFailed, "A troca falhou", "a troca falhou", "o Windows tentou, e a placa recusou", "nivel-erro"},
	{certOld, "Só os de 2011", "só os de 2011", "venceram em 2026", "nivel-atencao"},
	{certMoving, "A caminho", "a caminho", "falta terminar, em geral reiniciar", "nivel-atencao"},
	{certNew, "Com os de 2023", "com os de 2023", "nada a fazer", "nivel-ok"},
	{certOff, "Secure Boot desligado", "Secure Boot desligado", "os certificados não contam", ""},
	{certUnknown, "Não se sabe", "não se sabe", "agente ou Windows antigo", ""},
}

func certStateOf(key string) biosVerState {
	i := slices.IndexFunc(certStates, func(s biosVerState) bool { return s.Key == key })
	if i < 0 {
		return biosVerState{}
	}
	return certStates[i]
}

// certJudge: a situação de um computador.
func certJudge(mode string, on *bool, certs, failure string) string {
	switch {
	case mode == protocol.FirmwareLegacy || on != nil && !*on:
		return certOff
	case certs == secureboot.New:
		return certNew
	case failure != "":
		return certFailed
	case certs == secureboot.Moving:
		return certMoving
	case certs == secureboot.Old:
		return certOld
	}
	return certUnknown
}

type certModel struct {
	Key, Name string
	N         int
	State     map[string]int
	Href      string
}

func (m certModel) Failed() int { return m.State[certFailed] }
func (m certModel) Old() int    { return m.State[certOld] }
func (m certModel) Moving() int { return m.State[certMoving] }
func (m certModel) New() int    { return m.State[certNew] }

type certRow struct {
	ID, Name, Tombo, ModelKey, Model, Building, Room, BIOS, State, Label, Class, Error, Seen string
}

type certView struct {
	pageBase
	KPIs     []renewalKPI
	Models   []*certModel
	One      *certModel
	SeeLabel string
	Rows     []certRow
	More     int
	Total    int
	CSV      string
}

// biosCerts monta tudo: os modelos e a situação de cada computador. Mac e máquina virtual ficam de fora, como nas versões.
func (a *api) biosCerts(ctx context.Context) (map[string]*certModel, []certRow, error) {
	hw, err := a.store.FleetHardware(ctx)
	if err != nil {
		return nil, nil, err
	}
	fleet, _, err := a.fleetLocations(ctx)
	if err != nil {
		return nil, nil, err
	}
	models, rows := map[string]*certModel{}, []certRow{}
	for _, e := range fleet {
		h, ok := hw[e.ID]
		key, name, named := biosver.Model(h.Manufacturer, h.Model)
		if !ok || biosSkip(h) {
			continue
		}
		if !named {
			key, name = "sem-modelo", "Modelo não informado"
		}
		m := models[key]
		if m == nil {
			m = &certModel{Key: key, Name: name, State: map[string]int{}, Href: biosCertsURL + "?" + url.Values{"modelo": {key}}.Encode()}
			models[key] = m
		}
		look := certStateOf(certJudge(h.FirmwareMode, h.SecureBoot, h.Certs, h.CertsError))
		m.N++
		m.State[look.Key]++
		rows = append(rows, certRow{ID: e.ID, Name: cmp.Or(e.Name, short(e.ID)), Tombo: e.Asset.Tombo, ModelKey: key, Model: name, Building: placeOrNone(cmp.Or(e.Loc.Building, visitNoPlace)),
			Room: texto.PlaceName(e.Loc.Room), BIOS: biosver.New(h.BIOSVersion, h.BIOSDate).Text, State: look.Key, Label: look.One, Class: look.Class, Error: h.CertsError, Seen: a.stamp(e.LastSeen)})
	}
	rank := func(s string) int {
		return slices.IndexFunc(certStates, func(x biosVerState) bool { return x.Key == s })
	}
	slices.SortStableFunc(rows, func(x, y certRow) int {
		return cmp.Or(cmp.Compare(rank(x.State), rank(y.State)), compareText(x.Model, y.Model), compareText(x.Name, y.Name))
	})
	return models, rows, nil
}

// biosCertsPage: GET /painel/bios/certificados e .csv (modelo, ver).
func (a *api) biosCertsPage(w http.ResponseWriter, r *http.Request) {
	models, rows, err := a.biosCerts(r.Context())
	if a.canceled(r, err) {
		return
	}
	if err != nil {
		a.internalError(w, r, "ler os certificados do Secure Boot", err)
		return
	}
	q := r.URL.Query()
	model, see := q.Get("modelo"), q.Get("ver")
	if certStateOf(see).Key == "" {
		see = ""
	}
	v := certView{SeeLabel: certStateOf(see).Label}
	if model != "" {
		if v.One = models[model]; v.One == nil {
			http.NotFound(w, r)
			return
		}
	}
	state := map[string]int{}
	var picked []certRow
	for _, x := range rows {
		if model != "" && x.ModelKey != model {
			continue
		}
		v.Total++
		state[x.State]++
		if see == "" || x.State == see {
			picked = append(picked, x)
		}
	}
	if r.URL.Path == biosCertsURL+".csv" {
		data := make([][]string, 0, len(picked))
		for _, x := range picked {
			data = append(data, []string{x.ID, x.Name, x.Tombo, x.Building, x.Room, x.Model, x.BIOS, x.Label, x.Error, x.Seen})
		}
		header := []string{"id", "computador", "tombo", "predio", "sala", "modelo", "versao_da_bios", "certificados", "erro_do_windows", "visto_em"}
		a.sendCSV(w, r, "patchd-secure-boot-"+a.now().UTC().Format("20060102-1504")+".csv", len(data), func(b *bytes.Buffer) error { return export.Table(b, header, data) })
		return
	}
	v.pageBase = a.base(r, "Certificados do Secure Boot", "bios-versoes")
	href := func(path, see string) string {
		p := url.Values{}
		if model != "" {
			p.Set("modelo", model)
		}
		if see != "" {
			p.Set("ver", see)
		}
		if len(p) == 0 {
			return path
		}
		return path + "?" + p.Encode()
	}
	for _, s := range certStates {
		k := renewalKPI{Label: s.Label, Sub: s.Sub, Class: s.Class, N: state[s.Key], Href: href(biosCertsURL, s.Key), Active: s.Key == see}
		if k.Active { // clicar de novo volta
			k.Href = href(biosCertsURL, "")
		}
		v.KPIs = append(v.KPIs, k)
	}
	v.CSV = href(biosCertsURL+".csv", see)
	if model == "" && see == "" {
		for _, m := range models {
			v.Models = append(v.Models, m)
		}
		slices.SortFunc(v.Models, func(x, y *certModel) int {
			return cmp.Or(cmp.Compare(y.Failed(), x.Failed()), cmp.Compare(y.Old(), x.Old()), cmp.Compare(y.N, x.N), compareText(x.Name, y.Name))
		})
	} else {
		v.Rows, v.More = picked[:min(len(picked), maxBIOSVerRow)], max(0, len(picked)-maxBIOSVerRow)
	}
	a.render(w, r, http.StatusOK, "bios-certificados", v)
}

// certSummary: a linha do resumo, na aba BIOS.
func certSummary(fw *protocol.Firmware) biosSummaryRow {
	s := certStateOf(certJudge(fw.Mode, fw.SecureBoot, fw.SecureBootCerts, fw.SecureBootCertsError))
	r := biosSummaryRow{Item: "Certificados do Secure Boot", Help: "Os de 2011 venceram em 2026. Sem os de 2023, o computador liga, mas deixa de receber as correções da partida.", State: upperFirst(s.One)}
	switch s.Key {
	case certNew:
		r.Level = "ok"
	case certFailed:
		r.Level, r.Detail = "erro", "o Windows anotou o erro "+fw.SecureBootCertsError+": quase sempre pede uma BIOS mais nova"
	case certOld, certMoving:
		r.Level = "atencao"
	case certOff:
		r.State = "Não se aplica: o Secure Boot está desligado"
	}
	return r
}

func init() {
	template.Must(pages.New("bios-certificados").Parse(`{{template "topo" .}}
<p>{{if .One}}<a href="/painel/bios/certificados">← Todos os modelos</a>{{else}}<a href="/painel/bios/versoes">← Versões da BIOS</a>{{end}}</p>
<h1>Certificados do Secure Boot{{with .One}}: {{.Name}}{{end}}</h1>
<p class="muted">Os certificados da Microsoft de 2011, que dizem à placa em quem confiar na partida, venceram em 2026. Quem só tem esses <b>continua ligando</b>, mas deixa de receber as correções da partida.</p>
{{if not .Total}}<p class="vazio"><strong>Nada para mostrar ainda</strong>A lista aparece quando os inventários chegarem. Máquinas virtuais e Macs ficam de fora.</p>{{else}}
<ul class="kpis">{{range .KPIs}}<li><a class="kpi{{if .Active}} ativo{{end}}" href="{{.Href}}"><span class="kpi-rot">{{.Label}}</span><span class="kpi-val {{if .N}}{{.Class}}{{else}}v-zero{{end}}">{{.N}}</span><span class="kpi-sub">{{.Sub}}</span></a></li>{{end}}</ul>
{{if .Models}}<div class="card"><div class="card-cab"><h2>Por modelo</h2><a href="{{.CSV}}">Baixar planilha</a></div>
<div class="tabela"><table><thead><tr><th>Modelo</th><th class="num">Computadores</th><th class="num">Com os de 2023</th><th>A resolver</th></tr></thead><tbody>
{{range .Models}}<tr><td><a href="{{.Href}}"><b>{{.Name}}</b></a></td><td class="num">{{.N}}</td><td class="num">{{.New}}</td><td>{{if .Failed}}<span class="nivel-erro">{{.Failed}} com a troca recusada</span>{{end}}{{if .Old}}{{if .Failed}}<br>{{end}}<span class="nivel-atencao">{{.Old}} só com os de 2011</span>{{end}}{{if .Moving}}{{if or .Failed .Old}}<br>{{end}}{{.Moving}} a caminho{{end}}{{if not (or .Failed .Old .Moving)}}<span class="muted">—</span>{{end}}</td></tr>{{end}}</tbody></table></div></div>
{{else}}<div class="card"><div class="card-cab"><h2>{{or .SeeLabel "Os computadores"}}</h2><a href="{{.CSV}}">Baixar planilha</a></div>
{{if .Rows}}<div class="tabela"><table><thead><tr><th>Computador</th><th>BIOS</th><th>Certificados</th></tr></thead><tbody>
{{range .Rows}}<tr><td><a href="/painel/maquinas/{{.ID}}?aba=bios">{{.Name}}</a>{{if .Tombo}}<br><small class="muted">tombo {{.Tombo}}</small>{{end}}{{if not $.One}}<br><small class="muted">{{.Model}}</small>{{end}}<br><small class="muted">{{.Building}}{{with .Room}}, {{.}}{{end}}</small></td>
<td>{{or .BIOS "não informada"}}</td><td><span{{with .Class}} class="{{.}}"{{end}}>{{.Label}}</span>{{with .Error}}<br><small class="muted">erro {{.}}</small>{{end}}</td></tr>{{end}}</tbody></table></div>{{if .More}}<p class="muted">E mais {{.More}}: baixe a planilha para ver todos.</p>{{end}}
{{else}}<p class="vazio">Nenhum computador nesta situação.</p>{{end}}</div>{{end}}
<div class="card" id="o-que-fazer"><h2>O que fazer</h2><ol class="pv-passos">
<li><b>Mantenha o Windows atualizado.</b> É ele que troca os certificados, aos poucos, com um ou dois reinícios.</li>
<li><b>A troca falhou, ou não anda num modelo?</b> Quase sempre falta a BIOS mais nova do fabricante. Veja o modelo em <a href="/painel/bios/versoes">Versões da BIOS</a>.</li>
<li><b>Para não esperar</b>, a Microsoft tem uma política de grupo, <i>Enable Secure Boot certificate deployment</i>. Comece por um computador de cada modelo, com a chave do BitLocker à mão. O patchd não a liga por vocês.</li>
<li><b>O pen drive de instalação também conta.</b> Onde o certificado de 2011 já foi proibido, um pen drive antigo não inicia: refaça-o com a mídia atual da Microsoft.</li></ol></div>
{{end}}
{{template "fim" .}}`))
}
