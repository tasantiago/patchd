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
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/tasantiago/patchd/internal/adminpw"
	"github.com/tasantiago/patchd/internal/panel"
	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/store"
)

// Assumir a conta de suporte que já existe nos Macs (docs/admin-local.md). O macOS só troca a senha de uma conta que abre o disco com
// a de hoje. A TI a digita uma vez; ela fica fechada na guarda, vai fechada para cada Mac, e serve só para a primeira troca.

// supportBatch: quantos computadores num clique.
const supportBatch = 200

// supportNew: o Mac registrado há menos tempo do que isto vem desmarcado. Quem copia o token de um instalador registra um Mac que não
// existe, e a senha de hoje, que vale em todos, iria para ele.
const supportNew = 7 * 24 * time.Hour

// macSupportRow é um Mac sem a senha na guarda.
type macSupportRow struct {
	ID, Name, Model, Serial, User, Local, Since string
	Registered                                  time.Time
	New                                         bool
}

// macSupportView é o quadro da página Macs.
type macSupportView struct {
	Show           bool
	Account        string
	Problem        string // por que o servidor não troca
	Kept, Missing  int    // Macs com a senha na guarda; sem ela, e que dá para assumir
	Old            int    // Macs em que o agente ainda não assume com a senha de hoje
	Set            bool
	SetAt, SetBy   string
	OtherKey       bool // guardada com uma chave de guarda que o servidor não tem
	Min, Max, Size int
	Rows           []macSupportRow // os que faltam, o mais novo primeiro
	News, More     int
	NewDays        int
}

// supportFleet: dos computadores do sistema, quem já tem a senha na guarda e quem ainda não. old: os Macs em que o agente ainda não
// assume a conta com a senha de hoje, ou os Linux com a senha na guarda em que o agente ainda não confere se alguém mexe na conta.
func (a *api) supportFleet(ctx context.Context, s supportSystem, account string) (kept int, missing, old []string, err error) {
	ids, err := a.store.MachinesWithCapability(ctx, s.capability)
	if err != nil {
		return 0, nil, nil, err
	}
	able := ids
	if s.capability == protocol.CapabilityLocalAdminMac {
		if able, err = a.store.MachinesWithCapability(ctx, protocol.CapabilityMacTakeOver); err != nil {
			return 0, nil, nil, err
		}
	}
	latest, err := a.store.LocalAdminLatest(ctx)
	if err != nil {
		return 0, nil, nil, err
	}
	var late []string
	if s.capability == protocol.CapabilityLocalAdminLinux {
		if late, err = a.store.SupportUnwatched(ctx, account); err != nil {
			return 0, nil, nil, err
		}
	}
	have, changing := map[string]bool{}, map[string]bool{}
	for _, l := range latest {
		changing[l.MachineID] = changing[l.MachineID] || l.State == store.BIOSPending
		if l.Account == account && (l.State == store.BIOSActive || l.State == store.BIOSPending) {
			have[l.MachineID] = true
		}
	}
	for _, id := range ids {
		switch {
		case have[id]:
			kept++
			if slices.Contains(late, id) && !changing[id] {
				old = append(old, id)
			}
		case slices.Contains(able, id):
			missing = append(missing, id)
		default:
			old = append(old, id)
		}
	}
	return kept, missing, old, nil
}

func (a *api) macSupportViewOf(ctx context.Context, admin bool, fleet []macRow) (v macSupportView, err error) {
	v = macSupportView{Show: admin, Account: a.localAdminMac(), Problem: a.localAdminReady(), Min: minRevealReason, Max: maxRevealReason, Size: adminpw.MaxOld, NewDays: int(supportNew / (24 * time.Hour))}
	if !admin || v.Account == "" {
		return v, nil
	}
	kept, missing, old, err := a.supportFleet(ctx, macSupport, v.Account)
	if err != nil {
		return v, err
	}
	v.Kept, v.Missing, v.Old = kept, len(missing), len(old)
	if err := a.macSupportRows(ctx, &v, missing, fleet); err != nil {
		return v, err
	}
	p, ok, err := a.store.MacSupportPassword(ctx, v.Account)
	if v.Set = ok; ok {
		v.SetAt, v.SetBy, v.OtherKey = a.stamp(p.SetAt), p.SetBy, a.escrow == nil || p.EscrowKeyID != a.escrow.id
	}
	return v, err
}

// macSupportRows: quem são os que faltam, para a pessoa conferir antes de a senha de hoje ir para eles.
func (a *api) macSupportRows(ctx context.Context, v *macSupportView, missing []string, fleet []macRow) error {
	since, err := a.store.EnrolledAt(ctx, missing)
	if err != nil {
		return err
	}
	known := make(map[string]macRow, len(fleet))
	for _, m := range fleet {
		known[m.E.ID] = m
	}
	now := a.now()
	for _, id := range missing {
		row := macSupportRow{ID: id, Name: short(id), Registered: since[id], Since: a.stamp(since[id]), New: now.Sub(since[id]) < supportNew}
		if m, ok := known[id]; ok {
			l := a.macListRow(m)
			row.Name, row.Model, row.Serial, row.User, row.Local = l.Name, l.Model, m.E.Serial, l.User, l.Local
		}
		if row.New {
			v.News++
		}
		v.Rows = append(v.Rows, row)
	}
	slices.SortFunc(v.Rows, func(x, y macSupportRow) int {
		return cmp.Or(y.Registered.Compare(x.Registered), strings.Compare(x.Name, y.Name), strings.Compare(x.ID, y.ID))
	})
	v.More = max(len(v.Rows)-supportBatch, 0)
	v.Rows = v.Rows[:min(len(v.Rows), supportBatch)]
	return nil
}

// macSupportToday: a senha de hoje da conta, se a TI a guardou. "": não há, ou é de outra chave de guarda.
func (a *api) macSupportToday(ctx context.Context, account string) (string, error) {
	p, ok, err := a.store.MacSupportPassword(ctx, account)
	if err != nil || !ok || p.EscrowKeyID != a.escrow.id {
		return "", err
	}
	pw, err := adminpw.OpenShared(a.escrow.priv, account, p.Escrow)
	if err != nil {
		a.logger.Error("conta de suporte dos Macs: o envelope da senha de hoje não abre", "conta", account, "error", err)
		return "", nil
	}
	return pw, nil
}

// macSupportAction: POST /painel/macs/conta-de-suporte/{acao}: guardar, apagar, assumir.
func (a *api) macSupportAction(w http.ResponseWriter, r *http.Request, s panel.Session) {
	action, account := r.PathValue("acao"), a.localAdminMac()
	if !slices.Contains([]string{"guardar", "apagar", "assumir"}, action) {
		http.NotFound(w, r)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 32<<10) // assumir leva os IDs marcados
	back := func(v url.Values) {
		http.Redirect(w, r, macsPath+"?"+v.Encode()+"#conta-de-suporte", http.StatusSeeOther)
	}
	stop := func(why string) { back(url.Values{"suporte-erro": {why}}) }
	if why := a.localAdminReady(); why != "" || account == "" {
		stop(cmp.Or(why, noMacSupport))
		return
	}
	if action == "assumir" {
		if err := r.ParseForm(); err != nil {
			stop("o pedido não pôde ser lido")
			return
		}
		chosen := r.PostForm["mac"]
		if len(chosen) == 0 {
			stop("marque os Macs que você reconhece")
			return
		}
		made, problems, err := a.takeOver(r, s, macSupport, account, "Mac(s)", chosen)
		if err != nil {
			a.internalError(w, r, "assumir a conta de suporte dos Macs", err)
			return
		}
		back(url.Values{"assumidos": {strconv.Itoa(made)}, "recusados": {strconv.Itoa(problems)}})
		return
	}
	reason := strings.Join(strings.Fields(r.PostFormValue("motivo")), " ")
	if n := utf8.RuneCountInString(reason); n < minRevealReason || n > maxRevealReason || weakReason(reason, 1) {
		stop(fmt.Sprintf("informe o motivo, de %d a %d caracteres", minRevealReason, maxRevealReason))
		return
	}
	if action == "apagar" {
		ok, err := a.store.DeleteMacSupportPassword(r.Context(), account)
		if err != nil {
			a.internalError(w, r, "apagar a senha de hoje dos Macs", err)
			return
		}
		if ok {
			a.audit(r, s, "admin_local.senha_de_hoje.apagar", account, "motivo: "+reason)
		}
		back(url.Values{"senha-de-hoje": {"apagada"}})
		return
	}
	pw := r.PostFormValue("senha")
	if err := adminpw.CheckOld(pw); err != nil {
		stop(err.Error())
		return
	}
	if pw != r.PostFormValue("confirmacao") {
		stop("as duas senhas digitadas são diferentes")
		return
	}
	env, err := adminpw.SealShared(a.escrow.pub, account, pw)
	if err != nil {
		a.internalError(w, r, "fechar a senha de hoje dos Macs", err)
		return
	}
	if err := a.store.SetMacSupportPassword(r.Context(), store.MacSupportPassword{Account: account, Escrow: env, EscrowKeyID: a.escrow.id, SetAt: a.now(), SetBy: s.Username}); err != nil {
		a.internalError(w, r, "guardar a senha de hoje dos Macs", err)
		return
	}
	a.logger.Warn("conta de suporte dos Macs: senha de hoje guardada", "conta", account, "username", s.Username, "request_id", RequestID(r.Context()))
	a.audit(r, s, "admin_local.senha_de_hoje", account, "motivo: "+reason)
	back(url.Values{"senha-de-hoje": {"guardada"}})
}

// takeOver pede a troca aos computadores do sistema que ainda não têm a senha na guarda: os escolhidos, ou todos (nil). problems: os
// que recusaram.
func (a *api) takeOver(r *http.Request, s panel.Session, system supportSystem, account, what string, chosen []string) (made, problems int, err error) {
	ctx, cancel := context.WithTimeout(r.Context(), complianceTimeout)
	defer cancel()
	_, missing, late, err := a.supportFleet(ctx, system, account)
	if err != nil {
		return 0, 0, err
	}
	if system.capability == protocol.CapabilityLocalAdminLinux { // a troca é o que começa a conferência
		missing = append(missing, late...)
	}
	if chosen != nil {
		missing = slices.DeleteFunc(missing, func(id string) bool { return !slices.Contains(chosen, id) })
	}
	var errs []error
	for _, id := range missing[:min(len(missing), supportBatch)] {
		_, refusal, err := a.rotateLocalAdmin(ctx, id, s.Username, "", chosen != nil)
		switch {
		case err != nil:
			errs = append(errs, fmt.Errorf("%s: %w", short(id), err))
			problems++
		case refusal != "":
			problems++
		default:
			made++
		}
	}
	if made > 0 {
		a.audit(r, s, "admin_local.assumir_lote", account, fmt.Sprintf("%d %s", made, what))
	}
	if made == 0 && len(errs) > 0 {
		return 0, problems, errors.Join(errs...)
	}
	return made, problems, nil
}

// macSupportFlash: o resultado, na página Macs.
func macSupportFlash(v url.Values) (text string, bad bool) {
	if e := v.Get("suporte-erro"); e != "" {
		return "Nada foi feito: " + shortError(e, 250) + ".", true
	}
	switch v.Get("senha-de-hoje") {
	case "guardada":
		return "Senha de hoje guardada, cifrada. Ela só serve para assumir a conta em cada Mac.", false
	case "apagada":
		return "Senha de hoje apagada da guarda.", false
	}
	if !v.Has("assumidos") {
		return "", false
	}
	num := func(k string) int { n, _ := strconv.Atoi(v.Get(k)); return min(max(n, 0), supportBatch) }
	made, refused := num("assumidos"), num("recusados")
	text = "Troca pedida em " + counted(made, "Mac. Ele a faz no próximo contato.", "Macs. Cada um a faz no próximo contato.")
	if made == 0 {
		text = "Nenhuma troca pedida."
	}
	if refused > 0 {
		text += " " + counted(refused, "ficou de fora: veja a aba Segurança dele.", "ficaram de fora: veja a aba Segurança deles.")
	}
	return text, made == 0
}

func init() {
	template.Must(pages.New("conta-de-suporte").Parse(`{{define "conta-de-suporte"}}{{if .Show}}<div class="card" id="conta-de-suporte"><div class="card-cab"><h2>Conta de suporte dos Macs</h2><span class="muted">{{if .Account}}{{.Account}} · com a senha na guarda: {{.Kept}} · sem ela: {{.Missing}}{{if .Old}} · com o agente anterior: {{.Old}}{{end}}{{end}}</span></div>
{{if not .Account}}<p class="muted">Escolha a conta em <a href="/painel/configuracao?aba=parametros">Parâmetros</a> › Conta de suporte dos Macs. Com ela, o patchd liga o FileVault e atualiza o macOS sem depender da pessoa, e cada Mac tem a própria senha.</p>
{{else if .Problem}}<p class="muted">Ainda não dá para trocar por aqui: {{.Problem}}.</p>
{{else}}{{if .Missing}}<p>A conta <b>{{.Account}}</b> já existe nesses Macs e abre o disco deles? O macOS só troca a senha dela com a de hoje. Guarde-a aqui uma vez, e o patchd assume a conta em cada Mac, sem ninguém ir até eles. Onde a conta não existe, ela é criada.</p>
{{if or (not .Set) .OtherKey}}<form class="acao" method="post" action="/painel/macs/conta-de-suporte/guardar"><input type="password" name="senha" required maxlength="{{.Size}}" autocomplete="off" placeholder="Senha de hoje da conta {{.Account}}" aria-label="senha de hoje"><input type="password" name="confirmacao" required maxlength="{{.Size}}" autocomplete="off" placeholder="De novo" aria-label="senha de hoje, de novo"><input name="motivo" required minlength="{{.Min}}" maxlength="{{.Max}}" placeholder="Motivo (chamado, o que vai fazer)" aria-label="motivo para guardar a senha"><button class="sec" type="submit">Guardar a senha de hoje</button></form>
{{end}}<form method="post" action="/painel/macs/conta-de-suporte/assumir"><p><b>Deixe marcados só os Macs que você reconhece.</b> A senha de hoje vai, cifrada, para cada um deles, e quem controla o Mac consegue lê-la.{{if .News}} {{if eq .News 1}}O que se registrou{{else}}Os {{.News}} que se registraram{{end}} há menos de {{.NewDays}} dias {{if eq .News 1}}vem desmarcado: confira{{else}}vêm desmarcados: confira{{end}} o serial.{{end}}</p>
<div class="tabela"><table><thead><tr><th>Assumir</th><th>Mac</th><th>Serial</th><th>Pessoa</th><th>Registrado em</th></tr></thead><tbody>{{range .Rows}}<tr><td><input type="checkbox" name="mac" value="{{.ID}}"{{if not .New}} checked{{end}} aria-label="assumir a conta em {{.Name}}"></td><td><a href="/painel/maquinas/{{.ID}}?aba=seguranca#admin-local">{{.Name}}</a>{{if .Model}}<br><small class="muted">{{.Model}}</small>{{end}}</td><td>{{or .Serial "—"}}</td><td>{{or .User "—"}}{{if .Local}}<br><small class="muted">{{.Local}}</small>{{end}}</td><td class="nowrap">{{.Since}}{{if .New}}<br><span class="nivel-pill atencao">novo: confira</span>{{end}}</td></tr>{{end}}</tbody></table></div>
{{if .More}}<p class="muted">Mais {{.More}} aparecem depois destes.</p>{{end}}<p><button class="perigo" type="submit">Assumir a conta nos marcados</button> <span class="muted">Cada um ganha uma senha só dele. A de hoje deixa de valer.</span></p></form>
{{else if .Set}}<p>Todos os Macs já têm a própria senha: a de hoje não serve para mais nada. Apague-a.</p>
{{else}}<p class="muted">Todos os Macs com o agente têm a própria senha, guardada e trocada.</p>{{end}}
{{if .Set}}<p class="muted">Senha de hoje guardada em {{.SetAt}} por {{.SetBy}}.{{if .OtherKey}} <b>Foi fechada com uma chave de guarda que o servidor não tem: guarde de novo.</b>{{end}}</p>
<form class="acao" method="post" action="/painel/macs/conta-de-suporte/apagar"><input name="motivo" required minlength="{{.Min}}" maxlength="{{.Max}}" placeholder="Motivo" aria-label="motivo para apagar a senha de hoje"><button class="perigo" type="submit">Apagar a senha de hoje</button></form>{{end}}{{end}}</div>{{end}}{{end}}`))
}
