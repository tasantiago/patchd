package api

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"html/template"
	"math/big"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/tasantiago/patchd/internal/jobs"
	"github.com/tasantiago/patchd/internal/machinebox"
	"github.com/tasantiago/patchd/internal/panel"
	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/store"
)

// Acesso remoto pelo RustDesk (docs/acesso-remoto.md). O servidor do RustDesk (hbbs e hbbr)
// roda à parte (deploy/rustdesk.sh); aqui ficam o endereço e a chave pública dele, que o
// check-in leva aos agentes, e o botão da página da máquina que abre o RustDesk do técnico.

// Parâmetros (Configuração › Parâmetros › Acesso remoto). Os dois preenchidos ligam o recurso.
const (
	RustDeskServerKey = "PATCHD_RUSTDESK_SERVER"
	RustDeskKeyKey    = "PATCHD_RUSTDESK_KEY"
	// RustDeskRelayKey: o mesmo servidor pelo relé na nuvem, para as máquinas fora da rede.
	RustDeskRelayKey = "PATCHD_RUSTDESK_RELAY"
)

// remoteAccess: a configuração que vai no check-in (nil: o RustDesk não está configurado).
func (a *api) remoteAccess() *protocol.RemoteAccess {
	if a.params == nil {
		return nil
	}
	r := protocol.RemoteAccess{Server: a.params.Value(RustDeskServerKey), Key: a.params.Value(RustDeskKeyKey)}
	if r.Check() != nil {
		return nil
	}
	if relay := a.params.Value(RustDeskRelayKey); protocol.ValidRustDeskServer(relay) == nil {
		r.Relay = relay
	}
	return &r
}

// remoteView: o cartão Acesso remoto do Resumo da máquina.
type remoteView struct {
	MachineID  string
	Admin      bool
	State      string // pronto, sem-agente, aguardando, nao-instalado, erro
	ID, Server string
	IDText     string // o ID em grupos de três, como o RustDesk mostra
	ViaRelay   bool   // a máquina está fora da rede, pelo relé
	Error      string
	Checked    string
	// Link: o endereço que abre o RustDesk do técnico já nesta máquina, por este servidor e com
	// esta chave. Só depois do Acessar remotamente (que fica na auditoria).
	Link template.URL
	// A senha temporária (seção 6 do docs/acesso-remoto.md), para o admin.
	UnattendedWhy        string // por que não dá para gerar ("" com tudo pronto)
	OpenUntil            string // a janela aberta agora
	OpenJob              int64  // pedido de acesso_remoto em aberto
	Durations            []int  // minutos
	MinReason, MaxReason int
}

// unattendedDurations: as janelas que o admin escolhe (minutos).
var unattendedDurations = []int{15, 30, 60, 120, 240}

// unattendedJobTTL: o pedido precisa chegar logo (a janela já está correndo).
const unattendedJobTTL = 10 * time.Minute

// unattendedPerHour: quantas senhas temporárias um admin gera por hora. Uma sessão roubada não
// sai abrindo o parque inteiro; o trabalho normal (uma máquina por chamado) não chega perto.
const unattendedPerHour = 5

// remoteReady: o RustDesk da máquina está no servidor esperado (o de dentro, ou o do relé
// quando ela está fora da rede), configurado e com ID.
func remoteReady(st *protocol.RemoteAccessState, cfg protocol.RemoteAccess) bool {
	if st == nil || !st.Configured || !protocol.ValidRustDeskID(st.ID) {
		return false
	}
	want := cfg.Server
	if st.ViaRelay {
		want = cfg.Relay
	}
	return want != "" && st.Server == want
}

// remoteState: o estado do RustDesk que a máquina mandou (nil: nenhum) e a caixa dela.
func (a *api) remoteState(ctx context.Context, id string) (*protocol.RemoteAccessState, []byte, error) {
	h, found, err := a.store.HostState(ctx, id)
	if err != nil || !found || h.State == nil {
		return nil, nil, err
	}
	pub, _ := machinebox.ParsePublic(h.State.BoxKey)
	return h.State.RemoteAccess, pub, nil
}

// remoteAccessView monta o cartão (nil: o RustDesk não está configurado no servidor, ou a
// máquina não é Windows e o agente não o informa).
func (a *api) remoteAccessView(r *http.Request, id, osName string, admin bool) (*remoteView, error) {
	cfg := a.remoteAccess()
	if cfg == nil {
		return nil, nil
	}
	ctx := r.Context()
	v := &remoteView{MachineID: id, Admin: admin, Durations: unattendedDurations, MinReason: minReasonLength, MaxReason: maxReasonLength}
	st, box, err := a.remoteState(ctx, id)
	if err != nil {
		return nil, err
	}
	caps, err := a.store.MachineCapabilities(ctx, id)
	if err != nil {
		return nil, err
	}
	if st == nil {
		switch {
		case slices.Contains(caps, protocol.CapabilityRemoteAccess):
			v.State = "aguardando"
		case strings.HasPrefix(osName, "Windows"):
			v.State = "sem-agente"
		default:
			return nil, nil // só o agente do Windows configura o RustDesk
		}
		return v, nil
	}
	v.Checked = a.stamp(st.CheckedAt)
	v.ID, v.Server, v.Error, v.IDText, v.ViaRelay = st.ID, st.Server, st.Error, rustDeskIDText(st.ID), st.ViaRelay
	switch {
	case !st.Installed && st.Error == "":
		v.State = "nao-instalado"
	case remoteReady(st, *cfg):
		v.State = "pronto"
		if admin && r.URL.Query().Get("acesso") == "1" {
			v.Link = rustDeskLink(st.ID, *cfg)
		}
	case st.Error == "":
		v.State, v.Error = "erro", "o RustDesk ainda está com outro servidor; o agente corrige na próxima conferência"
	default:
		v.State = "erro"
	}
	if !admin {
		return v, nil
	}
	if st.UnattendedUntil != nil && st.UnattendedUntil.After(a.now()) {
		v.OpenUntil = a.stamp(*st.UnattendedUntil)
	}
	if v.OpenJob, err = a.openJob(ctx, id, jobs.TypeRemoteAccess); err != nil {
		return nil, err
	}
	v.UnattendedWhy = a.unattendedBlocker(st, *cfg, caps, box)
	return v, nil
}

// unattendedBlocker: por que a senha temporária não pode ser gerada ("" se pode).
func (a *api) unattendedBlocker(st *protocol.RemoteAccessState, cfg protocol.RemoteAccess, caps []string, box []byte) string {
	switch {
	case a.jobKey == nil:
		return remoteUnattendedProblem("sem-chave")
	case !slices.Contains(caps, protocol.CapabilityRemoteAccessUnattended):
		return remoteUnattendedProblem("agente")
	case box == nil:
		return remoteUnattendedProblem("caixa")
	case !remoteReady(st, cfg):
		return remoteUnattendedProblem("pronto")
	}
	return ""
}

// remoteUnattendedProblem: a mensagem de cada motivo (os códigos vão na URL do redirecionamento).
func remoteUnattendedProblem(code string) string {
	switch code {
	case "motivo":
		return fmt.Sprintf("escreva o motivo (de %d a %d caracteres)", minReasonLength, maxReasonLength)
	case "duracao":
		return "escolha por quanto tempo a senha vale"
	case "confirmacao":
		return "marque que você entende que, com a senha, a conexão entra sem o aceite de quem estiver na máquina"
	case "sem-chave":
		return "o servidor está sem a chave de jobs (PATCHD_JOB_SIGNING_KEY_FILE)"
	case "agente":
		return "o agente desta máquina ainda não aplica a senha temporária: atualize o agente"
	case "caixa":
		return "a máquina não informou a caixa de cifragem (a senha vai fechada para ela)"
	case "pronto":
		return "o RustDesk desta máquina não está pronto (veja o cartão)"
	case "indisponivel":
		return "a máquina não recebe pedidos agora (aposentada?)"
	case "limite":
		return fmt.Sprintf("você já gerou %d senhas temporárias na última hora (o limite por admin); espere, ou peça a outro admin", unattendedPerHour)
	}
	return "pedido inválido"
}

// rustDeskLink: rustdesk://connection/new/ID@servidor?key=CHAVE. O RustDesk do técnico conecta
// por este servidor e confere esta chave, sem configuração própria (o "ID@servidor" do
// RustDesk). ID, servidor e chave já passaram pelas validações do protocolo; a chave vai
// escapada (tem + e /).
func rustDeskLink(id string, cfg protocol.RemoteAccess) template.URL {
	if !protocol.ValidRustDeskID(id) || cfg.Check() != nil {
		return ""
	}
	// #nosec G203 -- montado aqui só com valores validados (ID, host[:porta]) e a chave escapada
	return template.URL("rustdesk://connection/new/" + id + "@" + cfg.Server + "?key=" + url.QueryEscape(cfg.Key))
}

// rustDeskIDText: o ID como o RustDesk mostra (os números em grupos de três).
func rustDeskIDText(id string) string {
	for _, c := range id {
		if c < '0' || c > '9' {
			return id
		}
	}
	var b strings.Builder
	for i, c := range id {
		if i > 0 && (len(id)-i)%3 == 0 {
			b.WriteByte(' ')
		}
		b.WriteRune(c)
	}
	return b.String()
}

// remoteAccessAction: "Acessar remotamente". Registra na auditoria e volta à máquina com o link
// que abre o RustDesk do técnico. O formulário não redireciona direto para o rustdesk:// (o
// form-action da CSP do painel não deixa), e o link só aparece depois do registro. A conexão
// ainda depende de quem está na máquina aceitar na tela.
func (a *api) remoteAccessAction(w http.ResponseWriter, r *http.Request, s panel.Session) {
	id := r.PathValue("id")
	if !machineIDPattern.MatchString(id) {
		http.NotFound(w, r)
		return
	}
	back := machinePath(id)
	cfg := a.remoteAccess()
	if cfg == nil {
		http.Redirect(w, r, back+"?erro=acesso-desligado", http.StatusSeeOther)
		return
	}
	st, _, err := a.remoteState(r.Context(), id)
	if err != nil {
		a.internalError(w, r, "ler o estado da máquina", err)
		return
	}
	if !remoteReady(st, *cfg) {
		http.Redirect(w, r, back+"?erro=acesso-indisponivel#acesso-remoto", http.StatusSeeOther)
		return
	}
	how := "a pessoa na máquina aceita na tela"
	if st.UnattendedUntil != nil && st.UnattendedUntil.After(a.now()) {
		how = "com a senha temporária, sem aceite na tela"
	}
	a.audit(r, s, "maquina.acesso_remoto", id, fmt.Sprintf("RustDesk ID %s, servidor %s (%s)", st.ID, cfg.Server, how))
	http.Redirect(w, r, back+"?acesso=1#acesso-remoto", http.StatusSeeOther)
}

// unattendedAlphabet: sem os caracteres que se confundem ao ditar ou copiar (0/O, 1/l/I).
const unattendedAlphabet = "ABCDEFGHJKLMNPQRSTUVWXYZabcdefghijkmnpqrstuvwxyz23456789"

// newUnattendedPassword: 12 caracteres aleatórios (cerca de 70 bits).
func newUnattendedPassword() (string, error) {
	b := make([]byte, 12)
	size := big.NewInt(int64(len(unattendedAlphabet)))
	for i := range b {
		n, err := rand.Int(rand.Reader, size)
		if err != nil {
			return "", err
		}
		b[i] = unattendedAlphabet[n.Int64()]
	}
	return string(b), nil
}

// unattendedPage: a senha temporária, mostrada uma vez (o servidor não a guarda).
type unattendedPage struct {
	pageBase
	MachineID, Name, IDText string
	Password, Until         string
	Minutes                 int
	Job                     int64
	Link                    template.URL
	ViaRelay                bool
}

// remoteUnattendedAction: "Gerar senha temporária". A senha vai fechada para a caixa da
// máquina num job assinado (acesso_remoto); o admin a vê só nesta resposta, que não fica em
// cache. A auditoria leva o motivo e o prazo, nunca a senha.
func (a *api) remoteUnattendedAction(w http.ResponseWriter, r *http.Request, s panel.Session) {
	id := r.PathValue("id")
	if !machineIDPattern.MatchString(id) {
		http.NotFound(w, r)
		return
	}
	back := machinePath(id)
	fail := func(code string) {
		http.Redirect(w, r, back+"?erro=acesso-senha&motivo="+url.QueryEscape(code)+"#acesso-remoto", http.StatusSeeOther)
	}
	r.Body = http.MaxBytesReader(w, r.Body, 16<<10)
	if err := r.ParseForm(); err != nil {
		http.Error(w, "formulário inválido", http.StatusBadRequest)
		return
	}
	reason := strings.TrimSpace(r.PostFormValue("motivo"))
	minutes, _ := strconv.Atoi(r.PostFormValue("minutos"))
	cfg := a.remoteAccess()
	switch {
	case cfg == nil:
		http.Redirect(w, r, back+"?erro=acesso-desligado", http.StatusSeeOther)
		return
	case len([]rune(reason)) < minReasonLength || len([]rune(reason)) > maxReasonLength || strings.ContainsFunc(reason, func(c rune) bool { return c < 0x20 }):
		fail("motivo")
		return
	case !slices.Contains(unattendedDurations, minutes):
		fail("duracao")
		return
	case r.PostFormValue("confirmo") != "1":
		fail("confirmacao")
		return
	}
	ctx := r.Context()
	recent, err := a.store.AuditEvents(ctx, store.AuditFilter{Username: s.Username, Action: "maquina.acesso_remoto_senha",
		Since: a.now().Add(-time.Hour), Limit: unattendedPerHour})
	if err != nil {
		a.internalError(w, r, "conferir o limite de senhas temporárias", err)
		return
	}
	if len(recent) >= unattendedPerHour {
		a.logger.Warn("senha temporária do RustDesk: limite por hora atingido", "usuario", s.Username, "maquina", id)
		fail("limite")
		return
	}
	st, box, err := a.remoteState(ctx, id)
	if err != nil {
		a.internalError(w, r, "ler o estado da máquina", err)
		return
	}
	caps, err := a.store.MachineCapabilities(ctx, id)
	if err != nil {
		a.internalError(w, r, "ler as capacidades da máquina", err)
		return
	}
	if why := a.unattendedBlocker(st, *cfg, caps, box); why != "" {
		switch {
		case a.jobKey == nil:
			fail("sem-chave")
		case !slices.Contains(caps, protocol.CapabilityRemoteAccessUnattended):
			fail("agente")
		case box == nil:
			fail("caixa")
		default:
			fail("pronto")
		}
		return
	}
	if open, err := a.openJob(ctx, id, jobs.TypeRemoteAccess); err != nil {
		a.internalError(w, r, "conferir pedidos em aberto", err)
		return
	} else if open > 0 {
		http.Redirect(w, r, back+"?erro=acesso-aberto&job="+strconv.FormatInt(open, 10)+"#acesso-remoto", http.StatusSeeOther)
		return
	}
	pw, err := newUnattendedPassword()
	if err != nil {
		a.internalError(w, r, "gerar a senha", err)
		return
	}
	sealed, err := machinebox.Seal(box, machinebox.PurposeRemoteAccess, []byte(pw))
	if err != nil {
		a.internalError(w, r, "fechar a senha para a máquina", err)
		return
	}
	until := a.now().Add(time.Duration(minutes) * time.Minute).UTC().Truncate(time.Second)
	raw, err := json.Marshal(jobs.RemoteAccessParams{Action: jobs.RemoteAccessGrant, Until: until, BoxKey: machinebox.KeyID(box),
		Sealed: base64.StdEncoding.EncodeToString(sealed)})
	if err != nil {
		a.internalError(w, r, "montar o pedido", err)
		return
	}
	rec, err := jobs.Issue(ctx, a.store, a.jobKey, jobs.Request{MachineID: id, Type: jobs.TypeRemoteAccess, TTL: unattendedJobTTL,
		By: s.Username, Params: raw}, a.now())
	switch {
	case errors.Is(err, jobs.ErrMachineUnavailable):
		fail("indisponivel")
		return
	case err != nil:
		a.internalError(w, r, "criar o pedido de acesso", err)
		return
	}
	a.audit(r, s, "maquina.acesso_remoto_senha", id, fmt.Sprintf("senha temporária do RustDesk (ID %s) por %d min, até %s, job %d; motivo: %s",
		st.ID, minutes, until.Format(time.RFC3339), rec.ID, reason))
	name := id
	if names, err := a.machineNames(ctx); err == nil && names[id] != "" {
		name = names[id]
	}
	v := unattendedPage{pageBase: a.base(r, "Senha temporária do RustDesk", "inventario"), MachineID: id, Name: name, IDText: rustDeskIDText(st.ID),
		Password: pw, Until: a.stamp(until), Minutes: minutes, Job: rec.ID, Link: rustDeskLink(st.ID, *cfg), ViaRelay: st.ViaRelay}
	w.Header().Set("Cache-Control", "no-store")
	a.render(w, r, http.StatusOK, "acesso-remoto-senha", v)
}

// remoteEndAction: "Encerrar agora": o agente troca a senha e volta ao aceite na tela.
func (a *api) remoteEndAction(w http.ResponseWriter, r *http.Request, s panel.Session) {
	id := r.PathValue("id")
	if !machineIDPattern.MatchString(id) {
		http.NotFound(w, r)
		return
	}
	back := machinePath(id)
	if a.remoteAccess() == nil {
		http.Redirect(w, r, back+"?erro=acesso-desligado", http.StatusSeeOther)
		return
	}
	if a.jobKey == nil {
		http.Redirect(w, r, back+"?erro=sem-chave", http.StatusSeeOther)
		return
	}
	raw, _ := json.Marshal(jobs.RemoteAccessParams{Action: jobs.RemoteAccessEnd})
	rec, err := jobs.Issue(r.Context(), a.store, a.jobKey, jobs.Request{MachineID: id, Type: jobs.TypeRemoteAccess, TTL: unattendedJobTTL,
		By: s.Username, Params: raw}, a.now())
	switch {
	case errors.Is(err, jobs.ErrMachineUnavailable):
		http.Redirect(w, r, back+"?erro=acesso-senha&motivo=indisponivel#acesso-remoto", http.StatusSeeOther)
		return
	case err != nil:
		a.internalError(w, r, "criar o pedido para encerrar", err)
		return
	}
	a.audit(r, s, "maquina.acesso_remoto_encerrar", id, fmt.Sprintf("encerrar o acesso sem aprovação, job %d", rec.ID))
	http.Redirect(w, r, back+"?acesso=encerrar&job="+strconv.FormatInt(rec.ID, 10)+"#acesso-remoto", http.StatusSeeOther)
}

var _ = template.Must(pages.New("acesso-remoto").Parse(`{{with .}}<div class="card" id="acesso-remoto"><div class="card-cab"><h2>Acesso remoto</h2><span class="muted">RustDesk{{if .Checked}} · conferido {{.Checked}}{{end}}</span></div>
{{if eq .State "pronto"}}<dl class="dados"><dt>ID do RustDesk</dt><dd><code>{{.IDText}}</code></dd><dt>Servidor</dt><dd>{{.Server}}{{if .ViaRelay}} <span class="muted">(fora da rede, pelo relé)</span>{{end}}</dd>
<dt>Aprovação</dt><dd>{{if .OpenUntil}}<strong>senha temporária valendo até {{.OpenUntil}}</strong>: a conexão com ela entra sem o aceite na tela{{else}}na tela: quem está na máquina aceita cada conexão{{end}}</dd></dl>
{{if .Link}}<p class="aviso ok" role="status">Acesso registrado na auditoria. <a class="btn primario" href="{{.Link}}">Abrir no RustDesk</a></p>
<p class="muted">O RustDesk do seu computador abre já nesta máquina, por este servidor (precisa estar instalado; o navegador pede para abrir o aplicativo). {{if .OpenUntil}}Com a senha temporária, digite-a quando o RustDesk pedir.{{else}}Quem está na máquina vê o pedido e aceita, ou não: sem ninguém na frente, não há acesso.{{end}}</p>
{{else if .Admin}}<form class="acao" method="post" action="/painel/maquinas/{{.MachineID}}/acesso-remoto"><button type="submit">Acessar remotamente</button>
<span class="muted">Fica na auditoria; depois, o botão Abrir no RustDesk.{{if not .OpenUntil}} A pessoa na máquina aceita a conexão na tela.{{end}}</span></form>{{end}}
{{if .Admin}}<h3>Máquina sem ninguém</h3>
{{if .OpenUntil}}<form class="acao" method="post" action="/painel/maquinas/{{.MachineID}}/acesso-remoto/encerrar"><button class="perigo" type="submit">Encerrar agora</button>
<span class="muted">O agente troca a senha por uma que ninguém conhece e volta ao aceite na tela (o fim do prazo faz o mesmo sozinho).</span></form>
{{else if .OpenJob}}<p class="muted">Pedido de acesso sem aprovação em andamento (job {{.OpenJob}}): o agente aplica no próximo contato.</p>
{{else if .UnattendedWhy}}<p class="muted">Senha temporária indisponível: {{.UnattendedWhy}}.</p>
{{else}}<details><summary>Gerar senha temporária (acesso sem o aceite na tela)</summary>
<form class="formulario" method="post" action="/painel/maquinas/{{.MachineID}}/acesso-remoto/senha">
<div class="campo"><label for="ra-motivo">Motivo</label><input id="ra-motivo" name="motivo" required minlength="{{.MinReason}}" maxlength="{{.MaxReason}}" placeholder="ex.: chamado 1234, ajuste no servidor de arquivos fora do expediente"></div>
<div class="campo"><label for="ra-min">Vale por</label><select id="ra-min" name="minutos">{{range .Durations}}<option value="{{.}}"{{if eq . 30}} selected{{end}}>{{.}} minutos</option>{{end}}</select></div>
<label class="opcao"><input type="checkbox" name="confirmo" value="1" required><span>Entendo que, com a senha, a conexão entra <strong>sem o aceite</strong> de quem estiver na máquina</span></label>
<div class="acoes"><button class="perigo" type="submit">Gerar senha temporária</button> <span class="muted">a senha aparece uma vez, na próxima página; o patchd não a guarda. Motivo e prazo ficam na auditoria.</span></div></form></details>{{end}}{{end}}
{{else if eq .State "nao-instalado"}}<p class="vazio">O RustDesk não está instalado nesta máquina. Instale pela Central de software, por campanha ou pela padronização (o programa RustDesk); o agente aponta o RustDesk para este servidor na conferência seguinte.</p>
{{else if eq .State "aguardando"}}<p class="vazio">Aguardando o agente conferir o RustDesk desta máquina (no próximo check-in).</p>
{{else if eq .State "sem-agente"}}<p class="vazio">O agente desta máquina ainda não configura o RustDesk: atualize o agente.</p>
{{else}}<p class="aviso atencao">O RustDesk desta máquina não está pronto: {{.Error}}.</p>{{if .IDText}}<p class="muted">ID do RustDesk: <code>{{.IDText}}</code></p>{{end}}{{end}}
</div>{{end}}`))

var _ = template.Must(pages.New("acesso-remoto-senha").Parse(`{{template "topo" .}}
<p><a href="/painel/maquinas/{{.MachineID}}">← {{.Name}}</a></p>
<h1>Senha temporária do RustDesk</h1>
<div class="card"><p class="aviso atencao" role="alert">Anote agora: a senha aparece só nesta página. O patchd não a guarda e não mostra de novo.</p>
<dl class="dados"><dt>Máquina</dt><dd>{{.Name}}{{if .ViaRelay}} <span class="muted">(fora da rede, pelo relé)</span>{{end}}</dd><dt>ID do RustDesk</dt><dd><code>{{.IDText}}</code></dd>
<dt>Senha</dt><dd><code class="senha">{{.Password}}</code></dd><dt>Vale até</dt><dd>{{.Until}} ({{.Minutes}} minutos)</dd><dt>Pedido</dt><dd>job {{.Job}}</dd></dl>
<p>O agente aplica a senha no próximo contato com o servidor (em segundos, com o canal em tempo real); acompanhe na aba Tarefas da máquina. Depois, <a class="btn primario" href="{{.Link}}">Abrir no RustDesk</a> e digite a senha quando o RustDesk pedir.</p>
<p class="muted">No fim do prazo, o agente troca a senha por uma que ninguém conhece e volta ao aceite na tela, mesmo sem falar com o servidor. Para encerrar antes: Encerrar agora, no cartão Acesso remoto da máquina.</p></div>
{{template "fim"}}`))
