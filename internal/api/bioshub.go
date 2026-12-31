package api

import (
	"cmp"
	"context"
	"html/template"
	"net/http"
	"slices"
	"strings"

	"github.com/tasantiago/patchd/internal/biosstd"
	"github.com/tasantiago/patchd/internal/store"
)

// Controle da BIOS (docs/bios.md): a entrada de tudo o que o patchd faz na BIOS. Um computador, pela busca; vários, pelos quatro assuntos; e as consultas.

const (
	biosHubURL   = "/painel/bios"
	maxHubSearch = 10
)

type biosHubLine struct {
	Label, Class, Href string
	N                  int
}

type biosHubCard struct {
	ID, Title, Text string
	Lines           []biosHubLine
	Href, Action    string // o que fazer; vazio para quem só lê
}

type biosHubFound struct{ ID, Name, Tombo, Serial, Model string }

type biosHubView struct {
	pageBase
	Q     string
	Found []biosHubFound
	More  int
	Cards []biosHubCard
	// Exempt: fora do controle da BIOS, as máquinas virtuais e as que um administrador pôs.
	Exempt int
}

func (a *api) biosExempt(ctx context.Context, fleet []locatedEquip) (n int, err error) {
	open, err := a.store.Exceptions(ctx, store.ExceptionFilter{Kind: store.ExceptionBIOS, Open: true, Limit: 5000})
	out := map[string]bool{}
	for _, x := range open {
		out[x.MachineID] = true
	}
	for _, e := range fleet {
		if out[e.ID] || virtualMachine(e.Manufacturer, e.Model) {
			n++
		}
	}
	return n, err
}

// biosHubPage: GET /painel/bios (q: o computador procurado).
func (a *api) biosHubPage(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	v := biosHubView{pageBase: a.base(r, "Controle da BIOS", "bios"), Q: strings.TrimSpace(r.URL.Query().Get("q"))}
	fleet, _, err := a.fleetLocations(ctx)
	if a.canceled(r, err) {
		return
	}
	if err != nil {
		a.internalError(w, r, "ler o parque", err)
		return
	}
	if q := strings.ToLower(v.Q); q != "" {
		var exact []biosHubFound
		for _, e := range fleet {
			name, tombo, serial := strings.ToLower(e.Name), strings.ToLower(e.Asset.Tombo), strings.ToLower(e.Serial)
			f := biosHubFound{e.ID, cmp.Or(e.Name, short(e.ID)), e.Asset.Tombo, e.Serial, strings.TrimSpace(e.Manufacturer + " " + e.Model)}
			if name == q || tombo == q || serial == q {
				exact = append(exact, f)
			}
			if strings.Contains(name, q) || strings.Contains(tombo, q) || strings.Contains(serial, q) {
				v.Found = append(v.Found, f)
			}
		}
		if len(exact) > 0 { // o nome, o tombo ou a série por inteiro; dois registros do mesmo computador: a pessoa escolhe
			v.Found = exact
		}
		if len(v.Found) == 1 {
			http.Redirect(w, r, machinePath(v.Found[0].ID)+"?aba=bios", http.StatusSeeOther)
			return
		}
		slices.SortFunc(v.Found, func(x, y biosHubFound) int { return cmp.Or(compareText(x.Name, y.Name), cmp.Compare(x.ID, y.ID)) })
		if len(v.Found) > maxHubSearch {
			v.More, v.Found = len(v.Found)-maxHubSearch, v.Found[:maxHubSearch]
		}
	}
	plans, err := a.biosStdPlans(ctx)
	if err != nil {
		a.internalError(w, r, "ler o padrão da BIOS", err)
		return
	}
	boot, err := a.bootFleet(ctx)
	if err != nil {
		a.internalError(w, r, "ler por onde o parque inicia", err)
		return
	}
	admin := func(href string) string {
		if v.Admin {
			return href
		}
		return ""
	}
	exempt, err := a.biosExempt(ctx, fleet)
	if err != nil {
		a.internalError(w, r, "contar as exceções da BIOS", err)
		return
	}
	v.Exempt = exempt
	pw, read, fix := map[string]int{}, 0, map[string]int{}
	for _, p := range plans {
		pw[p.lote.lot()]++
		if p.settings.Read {
			read++
		}
		for _, g := range biosstd.Goals {
			if b, _ := p.bucket(g); b == stdFix {
				fix[g]++
			}
		}
	}
	at := map[string]int{}
	for _, p := range boot {
		at[p.State]++
	}
	warn := func(n int, class string) string {
		if n == 0 {
			return ""
		}
		return class
	}
	std := biosHubCard{ID: "padrao", Title: "Padrão da casa", Text: "O que todo HP, Dell e Lenovo deve ter, cada um com o nome que a marca usa. A página mostra quem falta e corrige em lote."}
	for _, g := range biosstd.Goals {
		std.Lines = append(std.Lines, biosHubLine{Label: biosstd.GoalLabel[g] + ": a corrigir", N: fix[g], Class: warn(fix[g], "nivel-atencao"), Href: admin(padraoBase + "?ver=" + g + "." + stdFix)})
	}
	open := pw[loteDefine]
	unknown := pw[loteMarker] + pw[loteDefault] + pw[lotePerson]
	v.Cards = []biosHubCard{
		{ID: "parametros", Title: "Parâmetros", Text: "Ligar pela rede, voltar depois de faltar luz, inicialização rápida, câmera e outros. Escolha um e mude por prédio ou por modelo.",
			Lines: []biosHubLine{{Label: "Computadores com a BIOS lida", N: read}}, Href: admin(biosParamURL), Action: "Mudar um parâmetro em vários"},
		{ID: "senha", Title: "Senha", Text: "Uma senha diferente em cada computador, sorteada e guardada cifrada. Quem precisa vê a de um, com motivo e registro.",
			Lines: []biosHubLine{{Label: "Com a senha guardada", N: pw[loteGuard], Class: warn(pw[loteGuard], "nivel-ok"), Href: admin(loteBase + "?ver=" + loteGuard)}, {Label: "Guardada, mas já vista por alguém: trocar", N: pw[loteSeen], Class: warn(pw[loteSeen], "nivel-atencao"), Href: admin(loteBase + "?ver=" + loteSeen)}, {Label: "Tinha senha, e hoje está sem", N: pw[loteLost], Class: warn(pw[loteLost], "nivel-erro"), Href: admin(loteBase + "?ver=" + loteLost)}, {Label: "Sem senha", N: open, Class: warn(open, "nivel-atencao"), Href: admin(loteBase + "?ver=" + loteDefine)},
				{Label: "Com uma senha que o patchd não conhece", N: unknown, Class: warn(unknown, "nivel-atencao"), Href: admin(loteBase)}, {Label: "Incerta: conferir no computador", N: pw[loteUncertain], Class: warn(pw[loteUncertain], "nivel-erro"), Href: admin(loteBase + "?ver=" + loteUncertain)}},
			Href: admin(loteBase), Action: "Definir ou trocar em vários"},
		{ID: "inicializacao", Title: "Inicialização (boot)", Text: "Por onde o computador inicia: disco, pen drive ou rede. Vale para qualquer marca, e não usa a senha da BIOS.",
			Lines: []biosHubLine{{Label: "Disco primeiro", N: at[bootDisk], Class: warn(at[bootDisk], "nivel-ok"), Href: bootFleetURL + "?ver=" + bootDisk},
				{Label: "Tentam algo antes do disco", N: at[bootOut], Class: warn(at[bootOut], "nivel-atencao"), Href: bootFleetURL + "?ver=" + bootOut}, {Label: "Não se sabe", N: at[bootUnknown], Href: bootFleetURL + "?ver=" + bootUnknown}},
			Href: bootFleetURL, Action: "Ver e corrigir"},
	}
	std.Href, std.Action = admin(padraoBase), "Ver e aplicar o padrão"
	v.Cards = append(v.Cards, std)
	a.render(w, r, http.StatusOK, "bios-controle", v)
}

func init() {
	template.Must(pages.New("bios-controle").Parse(`{{template "topo" .}}
<h1>Controle da BIOS</h1>
<form class="card lote" method="get" action="/painel/bios" role="search"><label for="bh-q"><b>Um computador</b></label><input id="bh-q" type="search" name="q" value="{{.Q}}" maxlength="120" placeholder="nome, tombo ou série" required> <button type="submit">Abrir a BIOS dele</button>
<span class="muted">Parâmetros, senha e por onde ele inicia, numa página só.</span></form>
{{if .Q}}<div class="card" id="achados"><div class="card-cab"><h2>Qual deles?</h2></div>{{if .Found}}<div class="tabela"><table><thead><tr><th>Computador</th><th>Modelo</th><th>Tombo</th><th>Série</th></tr></thead><tbody>
{{range .Found}}<tr><td><a href="/painel/maquinas/{{.ID}}?aba=bios"><b>{{.Name}}</b></a></td><td>{{or .Model "—"}}</td><td>{{or .Tombo "—"}}</td><td>{{or .Serial "—"}}</td></tr>{{end}}</tbody></table></div>{{if .More}}<p class="muted">E mais {{.More}}: escreva mais um pedaço do nome.</p>{{end}}{{else}}<p class="vazio">Nenhum computador com <b>{{.Q}}</b> no nome, no tombo ou na série.</p>{{end}}</div>{{end}}
<h2>Vários de uma vez</h2>
{{if .Exempt}}<p class="muted">Fora destas contas: {{if eq .Exempt 1}}um computador{{else}}{{.Exempt}} computadores{{end}}, entre <a href="/painel/servidores">máquinas virtuais</a> e {{if .Admin}}<a href="/painel/excecoes#bios">exceções</a>{{else}}exceções{{end}}. A BIOS delas não é com o patchd.</p>{{end}}
<div class="bios-hub">{{range .Cards}}<section class="card" id="{{.ID}}"><h3>{{.Title}}</h3><p class="muted">{{.Text}}</p>
<dl>{{range .Lines}}<div><dt>{{if and .Href .N}}<a href="{{.Href}}">{{.Label}}</a>{{else}}{{.Label}}{{end}}</dt><dd{{with .Class}} class="{{.}}"{{end}}>{{.N}}</dd></div>{{end}}</dl>
{{if .Href}}<p><a class="btn" href="{{.Href}}">{{.Action}}</a></p>{{end}}</section>{{end}}</div>
<h2 class="bios-h2">Consultar</h2>
<ul class="bios-consultas"><li><a href="/painel/bios/versoes"><b>Versões da BIOS</b></a> <span class="muted">quem está atrasado em relação aos iguais</span></li>
{{if .Admin}}<li><a href="/painel/bios/rotacao"><b>Rotação das senhas</b></a> <span class="muted">a troca automática, quem é o próximo e o que parou</span></li>
{{end}}<li><a href="/painel/bios/mudancas"><b>O que mudou</b></a> <span class="muted">quando, e se foi pelo patchd ou por fora</span></li>
<li><a href="/painel/bios/certificados"><b>Certificados do Secure Boot</b></a> <span class="muted">quem ainda só tem os de 2011</span></li>
{{if .Admin}}<li><a href="/painel/configuracao?aba=bios"><b>Senha padrão de cada fabricante</b></a> <span class="muted">a que os computadores têm antes da primeira troca</span></li>{{end}}</ul>
{{template "fim" .}}`))
}
