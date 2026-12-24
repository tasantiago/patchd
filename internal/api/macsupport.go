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
}

// supportFleet: dos computadores do sistema, quem já tem a senha na guarda e quem ainda não. old: os Macs em que o agente ainda não
// assume a conta com a senha de hoje.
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
	have := map[string]bool{}
	for _, l := range latest {
		if l.Account == account && (l.State == store.BIOSActive || l.State == store.BIOSPending) {
			have[l.MachineID] = true
		}
	}
	for _, id := range ids {
		switch {
		case have[id]:
			kept++
		case slices.Contains(able, id):
			missing = append(missing, id)
		default:
			old = append(old, id)
		}
	}
	return kept, missing, old, nil
}

func (a *api) macSupportViewOf(ctx context.Context, admin bool) (v macSupportView, err error) {
	v = macSupportView{Show: admin, Account: a.localAdminMac(), Problem: a.localAdminReady(), Min: minRevealReason, Max: maxRevealReason, Size: adminpw.MaxOld}
	if !admin || v.Account == "" {
		return v, nil
	}
	kept, missing, old, err := a.supportFleet(ctx, macSupport, v.Account)
	if err != nil {
		return v, err
	}
	v.Kept, v.Missing, v.Old = kept, len(missing), len(old)
	p, ok, err := a.store.MacSupportPassword(ctx, v.Account)
	if v.Set = ok; ok {
		v.SetAt, v.SetBy, v.OtherKey = a.stamp(p.SetAt), p.SetBy, a.escrow == nil || p.EscrowKeyID != a.escrow.id
	}
	return v, err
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
	r.Body = http.MaxBytesReader(w, r.Body, 8192)
	back := func(v url.Values) {
		http.Redirect(w, r, macsPath+"?"+v.Encode()+"#conta-de-suporte", http.StatusSeeOther)
	}
	stop := func(why string) { back(url.Values{"suporte-erro": {why}}) }
	if why := a.localAdminReady(); why != "" || account == "" {
		stop(cmp.Or(why, noMacSupport))
		return
	}
	if action == "assumir" {
		made, problems, err := a.takeOver(r, s, macSupport, account, "Mac(s)")
		if err != nil {
			a.internalError(w, r, "assumir a conta de suporte dos Macs", err)
			return
		}
		back(url.Values{"assumidos": {strconv.Itoa(made)}, "recusados": {strconv.Itoa(problems)}})
		return
	}
	reason := strings.Join(strings.Fields(r.PostFormValue("motivo")), " ")
	if n := utf8.RuneCountInString(reason); n < minRevealReason || n > maxRevealReason {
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

// takeOver pede a troca a todo computador do sistema que ainda não tem a senha na guarda. problems: os que recusaram.
func (a *api) takeOver(r *http.Request, s panel.Session, system supportSystem, account, what string) (made, problems int, err error) {
	ctx, cancel := context.WithTimeout(r.Context(), complianceTimeout)
	defer cancel()
	_, missing, _, err := a.supportFleet(ctx, system, account)
	if err != nil {
		return 0, 0, err
	}
	var errs []error
	for _, id := range missing[:min(len(missing), supportBatch)] {
		_, refusal, err := a.rotateLocalAdmin(ctx, id, s.Username, "")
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
{{end}}<form class="acao" method="post" action="/painel/macs/conta-de-suporte/assumir"><button class="perigo" type="submit">Assumir a conta nos {{.Missing}} que faltam</button> <span class="muted">Cada um ganha uma senha só dele. A de hoje deixa de valer.</span></form>
{{else if .Set}}<p>Todos os Macs já têm a própria senha: a de hoje não serve para mais nada. Apague-a.</p>
{{else}}<p class="muted">Todos os Macs com o agente têm a própria senha, guardada e trocada.</p>{{end}}
{{if .Set}}<p class="muted">Senha de hoje guardada em {{.SetAt}} por {{.SetBy}}.{{if .OtherKey}} <b>Foi fechada com uma chave de guarda que o servidor não tem: guarde de novo.</b>{{end}}</p>
<form class="acao" method="post" action="/painel/macs/conta-de-suporte/apagar"><input name="motivo" required minlength="{{.Min}}" maxlength="{{.Max}}" placeholder="Motivo" aria-label="motivo para apagar a senha de hoje"><button class="perigo" type="submit">Apagar a senha de hoje</button></form>{{end}}{{end}}</div>{{end}}{{end}}`))
}
