package api

import (
	"cmp"
	"context"
	"html/template"
	"net/http"
	"net/url"
	"strconv"

	"github.com/tasantiago/patchd/internal/panel"
)

// A conta de suporte dos computadores com Linux (docs/admin-local.md), no quadro da página Linux: quantos já têm a senha na guarda, e o
// botão que cuida dos que faltam. O Linux não pede a senha de hoje para trocar: é mais simples que o dos Macs (macsupport.go).

type linuxSupportView struct {
	Show          bool
	Account       string
	Problem       string // por que o servidor não troca
	Kept, Missing int
	Late          int // com a senha na guarda, e sem a conferência de que ninguém mexe na conta
	ToDo          int // os que o botão alcança
	Touched       []supportRow
	More          int
	Batch         int
}

func (a *api) linuxSupportViewOf(ctx context.Context, admin bool, name func(id string) string) (linuxSupportView, error) {
	v := linuxSupportView{Show: admin, Account: a.supportAccount(linuxSupport), Problem: a.localAdminReady(), Batch: supportBatch}
	if !admin || v.Account == "" {
		return v, nil
	}
	kept, missing, late, err := a.supportFleet(ctx, linuxSupport, v.Account)
	if err != nil {
		return v, err
	}
	v.Kept, v.Missing, v.Late, v.ToDo = kept, len(missing), len(late), len(missing)+len(late)
	v.Touched, v.More, err = a.supportRecent(ctx, name)
	return v, err
}

// linuxSupportAction: POST /painel/linux/conta-de-suporte.
func (a *api) linuxSupportAction(w http.ResponseWriter, r *http.Request, s panel.Session) {
	account := a.supportAccount(linuxSupport)
	back := func(v url.Values) {
		http.Redirect(w, r, linuxPath+"?"+v.Encode()+"#conta-de-suporte", http.StatusSeeOther)
	}
	if why := a.localAdminReady(); why != "" || account == "" {
		back(url.Values{"suporte-erro": {cmp.Or(why, noLinuxSupport)}})
		return
	}
	made, problems, err := a.takeOver(r, s, linuxSupport, account, "computador(es) com Linux", nil)
	if err != nil {
		a.internalError(w, r, "cuidar da conta de suporte dos computadores com Linux", err)
		return
	}
	back(url.Values{"assumidos": {strconv.Itoa(made)}, "recusados": {strconv.Itoa(problems)}})
}

// linuxSupportFlash: o resultado, na página Linux.
func linuxSupportFlash(v url.Values) (text string, bad bool) {
	if e := v.Get("suporte-erro"); e != "" {
		return "Nada foi feito: " + shortError(e, 250) + ".", true
	}
	if !v.Has("assumidos") {
		return "", false
	}
	num := func(k string) int { n, _ := strconv.Atoi(v.Get(k)); return min(max(n, 0), supportBatch) }
	made, refused := num("assumidos"), num("recusados")
	text = "Troca pedida em " + counted(made, "computador. Ele a faz no próximo contato.", "computadores. Cada um a faz no próximo contato.")
	if made == 0 {
		text = "Nenhuma troca pedida."
	}
	if refused > 0 {
		text += " " + counted(refused, "ficou de fora: veja a aba Segurança dele.", "ficaram de fora: veja a aba Segurança deles.")
	}
	return text, made == 0
}

func init() {
	template.Must(pages.New("conta-de-suporte-linux").Parse(`{{define "conta-de-suporte-linux"}}{{if .Show}}<div class="card" id="conta-de-suporte"><div class="card-cab"><h2>Conta de suporte</h2><span class="muted">{{if .Account}}{{.Account}} · com a senha na guarda: {{.Kept}} · sem ela: {{.Missing}}{{end}}</span></div>
{{if not .Account}}<p class="muted">A mesma senha de administrador em todos os computadores com Linux? Escolha a conta em <a href="/painel/configuracao?aba=parametros">Parâmetros</a> › Conta de suporte dos computadores com Linux, e cada um ganha a própria senha, guardada cifrada e revelada com motivo.</p>
{{else if .Problem}}<p class="muted">Ainda não dá para trocar por aqui: {{.Problem}}.</p>
{{else}}{{if .Touched}}<p><b>Mexeram na conta por fora do patchd</b>, nos últimos 30 dias:</p>
<div class="tabela"><table><thead><tr><th>Computador</th><th>O que mudou</th><th>Quando</th><th>Situação</th></tr></thead><tbody>{{range .Touched}}<tr><td><a href="/painel/maquinas/{{.ID}}?aba=seguranca#admin-local"><b>{{.Name}}</b></a></td><td class="col-texto">{{.What}}</td><td class="nowrap">{{.When}}</td><td class="col-texto"><span class="nivel-pill {{.Class}}">{{.State}}</span></td></tr>{{end}}</tbody></table></div>{{if .More}}<p class="muted">E mais {{.More}}.</p>{{end}}{{end}}
{{if .ToDo}}{{if .Missing}}<p>Onde a conta <b>{{.Account}}</b> já existe, a senha de hoje deixa de valer.{{if ne .Account "root"}} Onde não existe, ela é criada, administradora.{{end}}</p>{{end}}{{if .Late}}<p>{{if eq .Late 1}}Um computador já tem{{else}}{{.Late}} computadores já têm{{end}} a senha na guarda, mas o patchd ainda não confere se alguém mexe na conta. A troca da senha começa essa conferência.</p>{{end}}
<form class="acao" method="post" action="/painel/linux/conta-de-suporte"><button class="perigo" type="submit">Cuidar da conta {{if gt .ToDo .Batch}}em {{.Batch}} dos {{.ToDo}} que faltam{{else if eq .ToDo 1}}no que falta{{else}}nos {{.ToDo}} que faltam{{end}}</button> <span class="muted">Cada um ganha uma senha só dele.</span></form>
{{else if .Kept}}<p class="muted">Todos os computadores com o agente atual têm a própria senha, guardada. Ela aparece, com motivo, na aba Segurança de cada um.</p>
{{else}}<p class="muted">Nenhum computador com o agente atual ainda.</p>{{end}}{{end}}</div>{{end}}{{end}}`))
}
