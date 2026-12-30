package api

import (
	"encoding/json"
	"fmt"
	"html/template"
	"net/http"
	"net/url"
	"slices"
	"strings"

	"github.com/tasantiago/patchd/internal/jobs"
	"github.com/tasantiago/patchd/internal/panel"
	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/store"
	"github.com/tasantiago/patchd/internal/thirdparty"
)

// A lista de programas do Linux (docs/linux.md, "Instalar um programa"): a que vem pronta e os que a TI inclui daqui. É dela que quem
// atende, a Central, o robô e a campanha escolhem.

const linuxProgramsPath = "/painel/linux/programas"

type linuxProgram struct {
	ID, Name, Sources, Note string
	Category                string
	Installs                int    // em quantos computadores ele está
	Offered                 string // no autoatendimento: para quem
	Own                     bool   // incluído pelo painel
	Updated                 string
}

type linuxProgramsView struct {
	pageBase
	Rows     []linuxProgram
	Machines int // computadores com Linux no parque
	CanEdit  bool
	CanCampaign,
	NoRules bool
	Flash    string
	FlashBad bool
	Form     linuxProgramForm
}

// linuxProgramForm: o que o administrador escreveu, para voltar à tela se algo faltar.
type linuxProgramForm struct {
	Name, Apt, Dnf, Zypper, Snap, Flatpak string
	Classic                               bool
}

// packages lê os nomes: um por espaço ou vírgula; as alternativas de um pacote, com barra.
func (f linuxProgramForm) packages() jobs.LinuxPackages {
	list := func(s string) []string { return strings.Fields(strings.ReplaceAll(s, ",", " ")) }
	return jobs.LinuxPackages{Apt: list(f.Apt), Dnf: list(f.Dnf), Zypper: list(f.Zypper), Snap: strings.TrimSpace(f.Snap), Flatpak: strings.TrimSpace(f.Flatpak), Classic: f.Classic}
}

func (a *api) linuxProgramsOf(r *http.Request, s panel.Session) (linuxProgramsView, error) {
	ctx := r.Context()
	v := linuxProgramsView{pageBase: a.baseFor(ctx, s, "Programas do Linux", "linux"), NoRules: a.tpManifest == nil}
	v.CanEdit = v.Admin && a.custom != nil && !v.NoRules
	v.CanCampaign = v.Admin && a.jobKey != nil && !v.NoRules
	if v.NoRules {
		return v, nil
	}
	programs, _, _, err := a.fleetPrograms(ctx)
	if err != nil {
		return v, err
	}
	offers, err := a.store.SelfServiceOffers(ctx)
	if err != nil {
		return v, err
	}
	updated := map[string]string{}
	if a.custom != nil {
		list, _, err := a.customList(ctx)
		if err != nil {
			return v, err
		}
		for _, c := range list {
			updated[c.ID] = a.stamp(c.UpdatedAt) + " · " + c.UpdatedBy
		}
	}
	machines, err := a.store.Machines(ctx)
	if err != nil {
		return v, err
	}
	for _, m := range machines {
		if linuxOSName(m.OSName) {
			v.Machines++
		}
	}
	for _, rule := range a.linuxApps() {
		p := linuxProgram{ID: rule.ID, Name: rule.Name, Sources: installSources(*rule.Install.Linux), Note: rule.Note, Category: protocol.StoreCategoryLabel(thirdparty.DefaultStoreCategory(rule.ID)), Updated: updated[rule.Key()]}
		p.Own = p.Updated != ""
		p.Installs = linuxInstalls(rule, programs)
		if i := slices.IndexFunc(offers, func(o store.SelfServiceOffer) bool { return o.AppID == rule.ID && o.CanInstall }); i >= 0 {
			if p.Offered = "todos"; len(offers[i].Groups) > 0 {
				p.Offered = strings.Join(offers[i].Groups, ", ")
			}
			if offers[i].NeedsApproval {
				p.Offered += ", com aprovação"
			}
		}
		v.Rows = append(v.Rows, p)
	}
	return v, nil
}

// linuxOSName: o nome do sistema é o de uma distribuição do Linux.
func linuxOSName(name string) bool {
	return name != "" && !macOSName(name) && !strings.Contains(strings.ToLower(name), "windows")
}

// linuxInstalls: em quantos computadores o programa está, por qualquer das formas.
func linuxInstalls(rule thirdparty.App, programs []fleetProgram) int {
	l, n := *rule.Install.Linux, 0
	var native []string
	for _, list := range [][]string{l.Apt, l.Dnf, l.Zypper} {
		if len(list) > 0 {
			native = append(native, jobs.Alternatives(list[0])...)
		}
	}
	for _, p := range programs {
		if p.OS != "linux" {
			continue
		}
		switch p.Store {
		case "":
			if slices.ContainsFunc(p.Names, func(x string) bool { return slices.Contains(native, x) }) {
				n += p.Installs
			}
		case "Snap":
			if l.Snap != "" && slices.Contains(p.Names, l.Snap) {
				n += p.Installs
			}
		case "Flatpak":
			if l.Flatpak != "" && slices.Contains(p.IDs, l.Flatpak) {
				n += p.Installs
			}
		}
	}
	return n
}

// linuxProgramsPage: GET /painel/linux/programas.
func (a *api) linuxProgramsPage(w http.ResponseWriter, r *http.Request, s panel.Session) {
	v, err := a.linuxProgramsOf(r, s)
	if a.canceled(r, err) {
		return
	}
	if err != nil {
		a.internalError(w, r, "ler os programas do Linux", err)
		return
	}
	v.Flash, v.FlashBad = linuxProgramsFlash(r.URL.Query())
	a.render(w, r, http.StatusOK, "linux-programas", v)
}

func linuxProgramsFlash(q url.Values) (string, bool) {
	switch {
	case q.Has("incluido"):
		return "Programa incluído. Já dá para instalar pela página de um computador, por campanha, e oferecer no autoatendimento.", false
	case q.Has("tirado"):
		return "Programa tirado da lista. Nada muda nos computadores que o têm.", false
	case q.Get("erro") == "em-uso":
		return "O programa está no autoatendimento ou na Padronização: tire-o de lá antes.", true
	case q.Has("erro"):
		return "Esse programa não está entre os incluídos pelo painel.", true
	}
	return "", false
}

// linuxIncludeAction: POST /painel/linux/programas/incluir.
func (a *api) linuxIncludeAction(w http.ResponseWriter, r *http.Request, s panel.Session) {
	r.Body = http.MaxBytesReader(w, r.Body, maxLoginBody)
	if err := r.ParseForm(); err != nil {
		http.Error(w, "formulário inválido", http.StatusBadRequest)
		return
	}
	f := linuxProgramForm{Name: strings.TrimSpace(r.PostFormValue("nome")), Apt: r.PostFormValue("apt"), Dnf: r.PostFormValue("dnf"), Zypper: r.PostFormValue("zypper"),
		Snap: r.PostFormValue("snap"), Flatpak: r.PostFormValue("flatpak"), Classic: r.PostFormValue("classico") == "1"}
	refuse := func(why string) {
		v, err := a.linuxProgramsOf(r, s)
		if err != nil {
			a.internalError(w, r, "ler os programas do Linux", err)
			return
		}
		v.Form, v.Flash, v.FlashBad = f, "Nada foi incluído: "+why+".", true
		a.render(w, r, http.StatusUnprocessableEntity, "linux-programas", v)
	}
	if a.custom == nil || a.tpManifest == nil {
		refuse("este servidor não guarda programas incluídos (precisa do PostgreSQL)")
		return
	}
	rule, err := thirdparty.BuildLinux(f.Name, f.packages())
	if err != nil {
		refuse(err.Error())
		return
	}
	if a.tpManifest.Get().Has(rule.Key()) {
		refuse("já há um programa na lista com esse nome")
		return
	}
	raw, err := json.Marshal(rule)
	if err == nil {
		err = a.store.SaveCustomApp(r.Context(), store.CustomApp{ID: rule.Key(), Rule: raw, UpdatedBy: s.Username})
	}
	if err == nil {
		err = a.reloadRules(r.Context())
	}
	if err != nil {
		a.internalError(w, r, "incluir o programa do Linux", err)
		return
	}
	a.audit(r, s, "terceiros.incluir", rule.ID, fmt.Sprintf("%s · no Linux · %s", rule.Name, installSources(*rule.Install.Linux)))
	http.Redirect(w, r, linuxProgramsPath+"?incluido="+url.QueryEscape(rule.ID), http.StatusSeeOther)
}

// linuxExcludeAction: POST /painel/linux/programas/tirar. Só sai o que foi incluído daqui e não está em uso.
func (a *api) linuxExcludeAction(w http.ResponseWriter, r *http.Request, s panel.Session) {
	id := r.PostFormValue("id")
	back := func(q string) { http.Redirect(w, r, linuxProgramsPath+"?"+q, http.StatusSeeOther) }
	if a.custom == nil || a.tpManifest == nil {
		back("erro=nao-incluido")
		return
	}
	m := a.tpManifest.Get()
	if !m.Has(id+"/windows") && !m.Has(id+"/macos") { // a oferta de um programa que também é dos outros sistemas continua valendo neles
		used, err := a.customInUse(r.Context(), id)
		if err != nil {
			a.internalError(w, r, "conferir o uso do programa", err)
			return
		}
		if used {
			back("erro=em-uso")
			return
		}
	}
	ok, err := a.store.DeleteCustomApp(r.Context(), id+"/linux")
	if err == nil && ok {
		err = a.reloadRules(r.Context())
	}
	if err != nil {
		a.internalError(w, r, "tirar o programa do Linux", err)
		return
	}
	if !ok {
		back("erro=nao-incluido")
		return
	}
	a.audit(r, s, "terceiros.excluir_programa", id, "programa do Linux incluído pelo painel")
	back("tirado=1")
}

func init() {
	template.Must(pages.New("linux-programas").Parse(`{{template "topo" .}}
<p><a href="/painel/linux">← Linux</a></p>
<h1>{{.Title}}</h1>
<p class="muted">Os programas que quem atende instala num Linux com um clique, na aba Software do computador. Eles vêm dos repositórios que cada computador já tem, e se atualizam com o sistema: não há versão a aprovar.</p>
{{if .Flash}}<p class="aviso {{if .FlashBad}}erro{{else}}ok{{end}}" role="status">{{.Flash}}</p>{{end}}
{{if .NoRules}}<p class="aviso atencao">O servidor está sem as regras de programas de terceiros, de onde vem esta lista.</p>{{else}}
<div class="card" id="lista"><div class="card-cab"><h2>Lista <span class="muted">({{len .Rows}})</span></h2>{{if .Admin}}<span class="grupo-btn"><a class="btn" href="/painel/configuracao?aba=autoatendimento">Oferecer na Central</a></span>{{end}}</div>
<div class="tabela"><table><thead><tr><th>Programa</th><th>De onde vem</th><th>Instalado em</th><th>Na Central</th>{{if .CanCampaign}}<th></th>{{end}}</tr></thead><tbody>
{{range .Rows}}<tr id="{{.ID}}"><td><strong>{{.Name}}</strong><div class="muted nota">{{.Category}}{{if .Own}} · incluído {{.Updated}}{{end}}</div>{{with .Note}}<div class="muted nota">{{.}}</div>{{end}}
{{if and .Own $.CanEdit}}<details class="excluir"><summary>Tirar da lista</summary><form method="post" action="/painel/linux/programas/tirar"><input type="hidden" name="id" value="{{.ID}}"><button class="perigo" type="submit">Tirar {{.Name}}</button> <span class="muted">nos computadores, nada muda</span></form></details>{{end}}</td>
<td class="muted">{{.Sources}}</td><td class="num">{{if .Installs}}{{.Installs}}{{else}}—{{end}}</td><td>{{if .Offered}}{{.Offered}}{{else}}<span class="muted">não</span>{{end}}</td>
{{if $.CanCampaign}}<td class="nowrap"><a class="btn" href="/painel/campanhas?tipo=instalar&amp;programa={{.ID}}#nova" aria-label="instalar {{.Name}} em vários computadores">Em vários</a></td>{{end}}</tr>{{end}}</tbody></table></div></div>
{{if .CanEdit}}<div class="card" id="incluir"><div class="card-cab"><h2>Incluir outro programa</h2></div>
<p class="muted">Diga com que nome ele se instala em cada família de Linux que você tem. Preencha pelo menos uma: o computador usa a primeira que tiver, nesta ordem.</p>
<form class="formulario" method="post" action="/painel/linux/programas/incluir">
<div class="campo"><label for="li-nome">Nome no painel e na Central</label><input id="li-nome" name="nome" required maxlength="80" value="{{.Form.Name}}" placeholder="Leitor de código de barras"></div>
<div class="campo"><label for="li-apt">Ubuntu, Debian, Mint (apt)</label><input id="li-apt" name="apt" maxlength="400" autocapitalize="off" spellcheck="false" value="{{.Form.Apt}}" placeholder="zbar-tools"><small class="muted">vários pacotes, separados por espaço; o que muda de nome entre versões, com barra: <code>firefox|firefox-esr</code></small></div>
<div class="campo"><label for="li-dnf">Fedora, RHEL, Rocky, Alma (dnf)</label><input id="li-dnf" name="dnf" maxlength="400" autocapitalize="off" spellcheck="false" value="{{.Form.Dnf}}" placeholder="zbar"></div>
<div class="campo"><label for="li-zypper">openSUSE, SUSE (zypper)</label><input id="li-zypper" name="zypper" maxlength="400" autocapitalize="off" spellcheck="false" value="{{.Form.Zypper}}"><small class="muted">vazio: os mesmos nomes do dnf</small></div>
<div class="campo"><label for="li-snap">Snap</label><input id="li-snap" name="snap" maxlength="60" autocapitalize="off" spellcheck="false" value="{{.Form.Snap}}"><label class="check"><input type="checkbox" name="classico" value="1"{{if .Form.Classic}} checked{{end}}> só roda sem o isolamento (a loja diz <code>--classic</code>)</label></div>
<div class="campo"><label for="li-flatpak">Flatpak</label><input id="li-flatpak" name="flatpak" maxlength="255" autocapitalize="off" spellcheck="false" value="{{.Form.Flatpak}}" placeholder="org.exemplo.Programa"></div>
<div class="acoes"><button type="submit">Incluir</button></div></form></div>{{end}}{{end}}
{{template "fim" .}}`))
}
