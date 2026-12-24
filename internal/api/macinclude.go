package api

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"html/template"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/tasantiago/patchd/internal/installomator"
	"github.com/tasantiago/patchd/internal/panel"
	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/store"
	"github.com/tasantiago/patchd/internal/thirdparty"
	"github.com/tasantiago/patchd/internal/tpinstall"
)

// Incluir um programa de Mac pelo painel (docs/macos.md): o Installomator sabe instalar mais de mil, e o patchd traz só os que foram
// conferidos num Mac. Os outros, a TI inclui daqui, sem editar arquivo no servidor. Só entra o que algum Mac já tem: é pela versão que
// ele mostra que se sabe se dá para comparar com a do Homebrew. A regra vai para a mesma tabela dos programas do Windows (customapps.go),
// com o sistema no nome ("figma/macos"), e vale na hora.

const macIncludePath = macProgramsPath + "/incluir"

// macCaskTimeout: a procura no Homebrew, até quatro nomes prováveis.
const macCaskTimeout = 20 * time.Second

// MacCaskFinder lê um programa do Homebrew (thirdparty.Client.Cask).
type MacCaskFinder func(ctx context.Context, token string) (thirdparty.Cask, error)

// WithMacCask liga a inclusão de programas de Mac pelo painel (com WithCustomApps e WithInstallomator).
func WithMacCask(find MacCaskFinder) Option {
	return func(a *api) { a.macInclude.cask = find }
}

// macCaveats: o que a TI precisa saber antes de incluir, por rótulo do Installomator.
var macCaveats = map[string]string{
	"libreoffice": "O português do LibreOffice é um pacote à parte, que mora dentro do programa e sai a cada atualização: quem o usa abriria o LibreOffice em inglês, até alguém instalar o pacote de novo.",
}

type macIncluder struct {
	cask   MacCaskFinder
	mu     sync.Mutex
	of     string              // o SHA-256 do script de onde saíram os rótulos
	labels map[string][]string // por nome do aplicativo (installomator.AppKey)
}

// macLabels: os rótulos do Installomator do cache do servidor, lidos uma vez por versão do script. O problema é para a tela.
func (a *api) macLabels() (map[string][]string, string) {
	if _, why := a.macScript(); why != "" {
		return nil, why
	}
	c := &a.macInclude
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.of != a.installomator.SHA256 {
		l, err := installomator.ReadLabels(a.packagesDir(), *a.installomator)
		if err != nil {
			return nil, err.Error()
		}
		c.of, c.labels = a.installomator.SHA256, installomator.ByApp(l)
	}
	return c.labels, ""
}

// macCandidate é um programa que algum Mac tem na pasta Aplicativos e que o patchd ainda não acompanha.
type macCandidate struct {
	Name     string // o do arquivo: o que o macOS mostra pode mudar com o idioma
	Macs     int
	Versions []string // da mais nova para a mais velha
	Labels   []string // no Installomator; vazio: ele não conhece
}

func (c macCandidate) Href() string {
	return macIncludePath + "?" + url.Values{"programa": {c.Name}}.Encode()
}

// macCandidates lista os programas dos Macs sem regra, os que estão em mais Macs primeiro.
func (a *api) macCandidates(ctx context.Context, labels map[string][]string) ([]macCandidate, error) {
	rows, err := a.store.MacPrograms(ctx)
	if err != nil {
		return nil, err
	}
	rules := a.tpManifest.For("macos")
	by := map[string]*macCandidate{}
	for _, r := range rows {
		sw := protocol.Software{Name: r.Name, Publisher: r.Publisher, Version: r.Version, Source: "/Applications/" + r.File + ".app"}
		if slices.ContainsFunc(rules, func(x thirdparty.App) bool { return x.MatchesSoftware(sw) }) {
			continue
		}
		c := by[r.File]
		if c == nil {
			c = &macCandidate{Name: r.File, Labels: labels[installomator.AppKey(r.File)]}
			by[r.File] = c
		}
		c.Macs += r.Machines
		if r.Version != "" && !slices.Contains(c.Versions, r.Version) {
			c.Versions = append(c.Versions, r.Version)
		}
	}
	out := make([]macCandidate, 0, len(by))
	for _, c := range by {
		slices.SortFunc(c.Versions, func(x, y string) int { return compareTPVersion(y, x) })
		out = append(out, *c)
	}
	slices.SortFunc(out, func(x, y macCandidate) int {
		return cmp.Or(cmp.Compare(y.Macs, x.Macs), cmp.Compare(strings.ToLower(x.Name), strings.ToLower(y.Name)), cmp.Compare(x.Name, y.Name))
	})
	return out, nil
}

// macPick é o programa escolhido, conferido com o Homebrew.
type macPick struct {
	macCandidate
	Title, Label, Token string // o formulário: o nome no painel, o rótulo e o nome no Homebrew
	Found               bool   // há um programa com esse nome no Homebrew
	Same                bool   // e ele põe no Mac um aplicativo com este nome
	Published, Ref      string // a versão do Homebrew, e a parte dela que se compara
	Parts               int
	Trouble             string // por que ainda não dá para incluir
}

// Caveat: o que se sabe deste programa e pode fazer a TI desistir.
func (p macPick) Caveat() string { return macCaveats[p.Label] }

// Shown: as versões vistas, sem encher a tela.
func (p macPick) Shown() string {
	const most = 6
	s := strings.Join(p.Versions[:min(len(p.Versions), most)], ", ")
	if n := len(p.Versions) - most; n > 0 {
		s += fmt.Sprintf(" e mais %d", n)
	}
	return s
}

// pickMac confere o programa. Sem token, procura no Homebrew pelos nomes prováveis e fica com o que instala este aplicativo.
func (a *api) pickMac(ctx context.Context, c macCandidate, title, label, token string) macPick {
	p := macPick{macCandidate: c, Title: title, Label: label, Token: token}
	if p.Label == "" && len(c.Labels) > 0 {
		p.Label = c.Labels[0]
	}
	switch {
	case !slices.Contains(c.Labels, p.Label):
		p.Trouble = "O Installomator não tem esse rótulo para o programa: escolha um da lista."
		return p
	case a.macInclude.cask == nil:
		p.Trouble = "Este servidor não consulta o Homebrew, de onde vem a versão mais nova do programa."
		return p
	}
	ctx, cancel := context.WithTimeout(ctx, macCaskTimeout)
	defer cancel()
	tokens := []string{token}
	if token == "" {
		tokens = thirdparty.CaskTokens(c.Name, p.Label)
	}
	var found thirdparty.Cask
	for _, t := range tokens {
		got, err := a.macInclude.cask(ctx, t)
		switch {
		case errors.Is(err, thirdparty.ErrNoCask):
			continue
		case err != nil:
			a.logger.Warn("programa de Mac: o Homebrew não respondeu", "programa", c.Name, "nome", t, "error", err)
			p.Trouble = "O Homebrew não respondeu agora. Tente de novo em alguns minutos; se continuar, o servidor não alcança formulae.brew.sh."
			return p
		}
		// Sem o aplicativo na ficha, o programa vem num pacote: serve, se nenhum outro nome der certeza.
		if same := got.Installs(c.Name); same || !p.Found && (token != "" || len(got.Apps) == 0) {
			found, p.Found, p.Same, p.Token = got, true, same, got.Token
		}
		if p.Same {
			break
		}
	}
	if !p.Found {
		p.Trouble = "Não achei este programa no Homebrew. Procure por ele em formulae.brew.sh e escreva abaixo o fim do endereço: em formulae.brew.sh/cask/visual-studio-code, é visual-studio-code."
		return p
	}
	p.Published, _, _ = strings.Cut(found.Version, ",")
	p.Title = cmp.Or(p.Title, found.Name, c.Name)
	if found.Retired {
		p.Trouble = "O Homebrew parou de acompanhar este programa: a versão mais nova não apareceria aqui."
		return p
	}
	var err error
	if p.Parts, p.Ref, err = thirdparty.MacParts(c.Versions, found.Version); err != nil {
		p.Trouble = "Não dá para saber se este programa está em dia: " + err.Error() + "."
	}
	return p
}

// macIncluded é um programa de Mac incluído pelo painel.
type macIncluded struct{ ID, Name, App, Label, Token, Href, Updated string }

type macIncludeView struct {
	pageBase
	Problem  string // por que este servidor não inclui programas de Mac
	Rows     []macCandidate
	Unknown  []string // os que o Installomator não conhece
	Included []macIncluded
	Pick     *macPick
	Approve  bool
	Goes     string // quando vai sozinho o que for aprovado aqui; "": só quando alguém pede
	Flash    string
	FlashBad bool
}

// macIncludeOf monta a página: os programas que faltam e os já incluídos.
func (a *api) macIncludeOf(ctx context.Context, s panel.Session) (macIncludeView, []macCandidate, error) {
	v := macIncludeView{pageBase: a.baseFor(ctx, s, "Incluir programa de Mac", "macs"), Goes: a.macDelivery()}
	if a.custom == nil || a.tpManifest == nil {
		v.Problem = "este servidor não tem os programas de terceiros ligados (precisa do PostgreSQL)"
		return v, nil, nil
	}
	labels, problem := a.macLabels()
	if v.Problem = problem; problem != "" {
		return v, nil, nil
	}
	list, err := a.macCandidates(ctx, labels)
	if err != nil {
		return v, nil, err
	}
	for _, c := range list {
		if len(c.Labels) > 0 {
			v.Rows = append(v.Rows, c)
		} else {
			v.Unknown = append(v.Unknown, c.Name)
		}
	}
	slices.SortFunc(v.Unknown, func(x, y string) int {
		return cmp.Or(cmp.Compare(strings.ToLower(x), strings.ToLower(y)), cmp.Compare(x, y))
	})
	apps, rules, err := a.customList(ctx)
	if err != nil {
		return v, nil, err
	}
	for _, c := range apps {
		if r := rules[c.ID]; r.ForMac() && r.Source != nil {
			v.Included = append(v.Included, macIncluded{ID: r.ID, Name: r.Name, App: unquote(strings.TrimSuffix(strings.TrimPrefix(r.Match, "^"), "$")),
				Label: r.Install.Installomator, Token: r.Source.ID, Href: macProgramsPath + "#" + r.ID, Updated: c.UpdatedBy + " · " + a.stamp(c.UpdatedAt)})
		}
	}
	return v, list, nil
}

// macIncludePage: GET /painel/macs/programas/incluir. Com ?programa=, o formulário dele.
func (a *api) macIncludePage(w http.ResponseWriter, r *http.Request, s panel.Session) {
	v, list, err := a.macIncludeOf(r.Context(), s)
	if err != nil {
		a.internalError(w, r, "ler os programas dos Macs", err)
		return
	}
	q := r.URL.Query()
	v.Flash, v.FlashBad = macIncludeFlash(q)
	if name := q.Get("programa"); name != "" && v.Problem == "" {
		i := slices.IndexFunc(list, func(c macCandidate) bool { return c.Name == name })
		if i < 0 {
			v.Flash, v.FlashBad = "Nenhum Mac tem esse programa sem acompanhamento: ele já entrou, ou saiu dos Macs.", true
		} else {
			p := a.pickMac(r.Context(), list[i], strings.TrimSpace(q.Get("nome")), q.Get("rotulo"), strings.TrimSpace(q.Get("cask")))
			v.Pick = &p
		}
	}
	a.render(w, r, http.StatusOK, "macs-programas-incluir", v)
}

// macIncludeAction: POST /painel/macs/programas/incluir. Confere tudo de novo antes de gravar.
func (a *api) macIncludeAction(w http.ResponseWriter, r *http.Request, s panel.Session) {
	ctx := r.Context()
	v, list, err := a.macIncludeOf(ctx, s)
	if err != nil {
		a.internalError(w, r, "ler os programas dos Macs", err)
		return
	}
	name := r.PostFormValue("programa")
	i := slices.IndexFunc(list, func(c macCandidate) bool { return c.Name == name })
	if v.Problem != "" || i < 0 {
		http.Redirect(w, r, macIncludePath+"?erro=fora", http.StatusSeeOther)
		return
	}
	p := a.pickMac(ctx, list[i], strings.TrimSpace(r.PostFormValue("nome")), r.PostFormValue("rotulo"), strings.TrimSpace(r.PostFormValue("cask")))
	v.Pick, v.Approve = &p, r.PostFormValue("aprovar") == "1"
	refuse := func(why string) {
		p.Trouble = why
		a.render(w, r, http.StatusUnprocessableEntity, "macs-programas-incluir", v)
	}
	if p.Trouble != "" {
		refuse(p.Trouble)
		return
	}
	rule, err := thirdparty.BuildMac(thirdparty.MacInput{Name: p.Title, App: p.Name, Label: p.Label, Cask: p.Token, Parts: p.Parts})
	if err != nil {
		refuse("O programa não passou na conferência: " + err.Error() + ".")
		return
	}
	if a.tpManifest.Get().Has(rule.Key()) {
		refuse("Já há um programa de Mac com o identificador " + rule.ID + ": escolha outro nome.")
		return
	}
	raw, err := json.Marshal(rule)
	if err == nil {
		err = a.store.SaveCustomApp(ctx, store.CustomApp{ID: rule.Key(), Rule: raw, UpdatedBy: s.Username})
	}
	if err == nil {
		err = a.reloadRules(ctx)
	}
	if err == nil {
		err = a.store.SaveThirdPartyVersion(ctx, rule.ID, rule.OS, p.Ref, rule.Source.String())
	}
	if err != nil {
		a.internalError(w, r, "incluir o programa de Mac", err)
		return
	}
	a.audit(r, s, "terceiros.incluir", rule.ID, fmt.Sprintf("%s · nos Macs · Installomator %s · Homebrew %s", rule.Name, p.Label, p.Token))
	a.logger.Info("programa de Mac incluído pelo painel", "app", rule.ID, "rotulo", p.Label, "cask", p.Token, "username", s.Username, "request_id", RequestID(ctx))
	back := url.Values{"incluido": {rule.ID}}
	if v.Approve {
		deliver := a.deliverNow(nil)
		problem, err := a.approveMacProgram(ctx, rule.ID, p.Ref, s.Username, "", deliver)
		if err != nil {
			a.internalError(w, r, "aprovar o programa de Mac", err)
			return
		}
		if problem == "" {
			a.audit(r, s, "terceiros.aprovar", rule.ID, p.Ref+" · nos Macs"+deliverMark(deliver))
		}
		back.Set("aprovado", "1")
	}
	http.Redirect(w, r, macIncludePath+"?"+back.Encode(), http.StatusSeeOther)
}

// macExcludeAction: POST /painel/macs/programas/tirar. Só sai o que não está em uso, como nos do Windows.
func (a *api) macExcludeAction(w http.ResponseWriter, r *http.Request, s panel.Session) {
	id, back := r.PostFormValue("id"), url.Values{}
	if a.custom == nil || a.tpManifest == nil {
		http.Redirect(w, r, macIncludePath, http.StatusSeeOther)
		return
	}
	inUse, err := a.macInUse(r.Context(), id)
	if err != nil {
		a.internalError(w, r, "conferir o uso do programa", err)
		return
	}
	if inUse {
		back.Set("erro", "em-uso")
	} else {
		ok, err := a.store.DeleteCustomApp(r.Context(), id+"/macos")
		if err == nil && ok {
			err = a.reloadRules(r.Context())
		}
		if err != nil {
			a.internalError(w, r, "tirar o programa de Mac", err)
			return
		}
		if !ok {
			back.Set("erro", "nao-incluido")
		} else {
			back.Set("tirado", id)
			a.audit(r, s, "terceiros.excluir_programa", id, "programa de Mac incluído pelo painel")
		}
	}
	http.Redirect(w, r, macIncludePath+"?"+back.Encode(), http.StatusSeeOther)
}

// macInUse: há uma decisão registrada que depende da regra. A do Windows com o mesmo nome não conta: ela tem a regra dela.
func (a *api) macInUse(ctx context.Context, id string) (bool, error) {
	if !a.tpManifest.Get().Has(id + "/windows") {
		if used, err := a.customInUse(ctx, id); used || err != nil {
			return used, err
		}
	}
	approvals, err := a.store.ThirdPartyApprovals(ctx)
	return slices.ContainsFunc(approvals, func(x store.ThirdPartyApproval) bool { return x.AppID == tpinstall.MacApproval(id) }), err
}

func macIncludeFlash(q url.Values) (text string, bad bool) {
	switch {
	case q.Get("erro") == "em-uso":
		return "O programa está em uso: revogue a aprovação dele, e tire-o do autoatendimento e da Padronização, antes de tirá-lo daqui.", true
	case q.Get("erro") == "nao-incluido":
		return "Esse programa não está entre os incluídos pelo painel.", true
	case q.Has("erro"):
		return "Nada foi incluído: esse programa já entrou, ou saiu dos Macs.", true
	case q.Has("tirado"):
		return "Programa tirado. Nada muda nos Macs que o têm.", false
	case q.Get("aprovado") == "1":
		return "Programa incluído e aprovado. Em até um minuto ele aparece em Programas dos Macs, onde se pede a atualização.", false
	case q.Has("incluido"):
		return "Programa incluído. Em até um minuto ele aparece em Programas dos Macs, para você aprovar a versão.", false
	}
	return "", false
}

func init() {
	template.Must(pages.New("macs-programas-incluir").Parse(`{{template "topo" .}}
<p><a href="/painel/macs/programas">← Programas dos Macs</a></p>
<h1>{{.Title}}</h1>
<p class="muted">Programas que os seus Macs têm e o patchd ainda não acompanha. Incluído, o programa entra em Programas dos Macs com a versão mais nova do fabricante: dá para aprovar, pôr em campanha e oferecer na Central. Cada Mac baixa do próprio fabricante, e o Installomator confere a assinatura.</p>
{{if .Flash}}<p class="aviso {{if .FlashBad}}erro{{else}}ok{{end}}" role="status">{{.Flash}}</p>{{end}}
{{if .Problem}}<p class="aviso atencao">Ainda não dá para incluir: {{.Problem}}.</p>{{else}}
{{with .Pick}}<div class="card" id="escolhido"><div class="card-cab"><h2>{{.Name}}</h2></div>
<dl class="dados"><dt>Nos Macs</dt><dd>{{.Macs}} {{if eq .Macs 1}}Mac tem{{else}}Macs têm{{end}} o programa{{with .Shown}}, na versão {{.}}{{end}}</dd>
{{if .Found}}<dt>Versão mais nova</dt><dd>{{.Published}}{{if and .Parts (ne .Ref .Published)}} <span class="muted">· o Mac mostra só o começo dela: o patchd compara {{.Ref}}</span>{{end}}</dd>{{end}}
{{if and .Found (not .Same)}}<dt>Confira</dt><dd>O Homebrew não diz que <code>{{.Token}}</code> instala o aplicativo {{.Name}}. Se for outro programa, troque o nome abaixo.</dd>{{end}}</dl>
{{with .Caveat}}<p class="aviso atencao">{{.}}</p>{{end}}{{with .Trouble}}<p class="aviso atencao" role="alert">{{.}}</p>{{end}}
<form class="formulario" method="{{if .Trouble}}get{{else}}post{{end}}" action="/painel/macs/programas/incluir"><input type="hidden" name="programa" value="{{.Name}}">
<div class="campo"><label for="mi-nome">Nome no painel e na Central</label><input id="mi-nome" name="nome" value="{{.Title}}" maxlength="80"></div>
<div class="campo"><label for="mi-cask">Nome no Homebrew</label><input id="mi-cask" name="cask" value="{{.Token}}" maxlength="80" placeholder="visual-studio-code"><small class="muted">de onde vem a versão mais nova; é o fim do endereço em formulae.brew.sh/cask</small></div>
{{if gt (len .Labels) 1}}<div class="campo"><label for="mi-rotulo">Rótulo no Installomator</label><select id="mi-rotulo" name="rotulo">{{$l := .Label}}{{range .Labels}}<option value="{{.}}"{{if eq . $l}} selected{{end}}>{{.}}</option>{{end}}</select><small class="muted">há mais de uma edição do programa; o primeiro é o mais comum</small></div>{{else}}<input type="hidden" name="rotulo" value="{{.Label}}">{{end}}
{{if .Trouble}}<div class="acoes"><button type="submit">Conferir de novo</button> <a href="/painel/macs/programas/incluir">Escolher outro</a></div>
{{else}}<fieldset class="escolhas"><label class="opcao"><input type="checkbox" name="aprovar" value="1"{{if $.Approve}} checked{{end}}><span>Já aprovar a {{.Ref}} para os Macs <small class="muted">os que têm uma menor {{if $.Goes}}recebem a atualização sozinhos, {{$.Goes}}{{else}}passam a poder receber a atualização, quando você pedir ou numa campanha{{end}}</small></span></label></fieldset>
<div class="acoes"><button type="submit">Incluir programa</button> <button type="submit" class="sec" formmethod="get">Conferir de novo</button> <a href="/painel/macs/programas/incluir">Escolher outro</a></div>{{end}}</form></div>{{end}}
<div class="card" id="faltam"><div class="card-cab"><h2>Nos seus Macs, sem acompanhamento <span class="muted">({{len .Rows}})</span></h2></div>
{{if .Rows}}<div class="tabela"><table><thead><tr><th>Programa</th><th>Macs</th><th>Mais nova nos Macs</th><th></th></tr></thead><tbody>
{{range .Rows}}<tr><td>{{.Name}}</td><td class="num">{{.Macs}}</td><td>{{with .Versions}}{{index . 0}}{{else}}—{{end}}</td><td><a class="btn" href="{{.Href}}" aria-label="incluir {{.Name}}">Incluir</a></td></tr>{{end}}</tbody></table></div>
{{else}}<p class="vazio"><strong>Nada a incluir</strong>O patchd já acompanha todos os programas dos Macs que o Installomator sabe instalar.</p>{{end}}
{{with .Unknown}}<details><summary>{{len .}} {{if eq (len .) 1}}programa{{else}}programas{{end}} que o Installomator não conhece</summary><p class="muted">Quem os atualiza é a App Store ou o próprio programa: {{range $i, $n := .}}{{if $i}}, {{end}}{{$n}}{{end}}.</p></details>{{end}}</div>
{{if .Included}}<div class="card" id="incluidos"><div class="card-cab"><h2>Incluídos pelo painel <span class="muted">({{len .Included}})</span></h2></div>
<div class="tabela"><table><thead><tr><th>Programa</th><th>No Mac</th><th>Installomator</th><th>Homebrew</th><th>Incluído por</th><th></th></tr></thead><tbody>
{{range .Included}}<tr><td><a href="{{.Href}}">{{.Name}}</a></td><td>{{.App}}</td><td><code>{{.Label}}</code></td><td><code>{{.Token}}</code></td><td class="muted">{{.Updated}}</td>
<td><details class="excluir"><summary>Tirar</summary><form method="post" action="/painel/macs/programas/tirar"><input type="hidden" name="id" value="{{.ID}}"><button class="perigo" type="submit">Tirar {{.Name}}</button> <span class="muted">o patchd deixa de acompanhar; nos Macs, nada muda</span></form></details></td></tr>{{end}}</tbody></table></div></div>{{end}}
{{end}}
{{template "fim" .}}`))
}
