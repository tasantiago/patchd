package api

import (
	"fmt"
	"html/template"
	"net/http"
	"net/url"
	"slices"
	"strings"

	"github.com/tasantiago/patchd/internal/panel"
	"github.com/tasantiago/patchd/internal/protocol"
)

// Acesso remoto pelo RustDesk (docs/acesso-remoto.md). O servidor do RustDesk (hbbs e hbbr)
// roda à parte (deploy/rustdesk.sh); aqui ficam o endereço e a chave pública dele, que o
// check-in leva aos agentes, e o botão da página da máquina que abre o RustDesk do técnico.

// Parâmetros (Configuração › Parâmetros › Acesso remoto). Os dois preenchidos ligam o recurso.
const (
	RustDeskServerKey = "PATCHD_RUSTDESK_SERVER"
	RustDeskKeyKey    = "PATCHD_RUSTDESK_KEY"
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
	return &r
}

// remoteView: o cartão Acesso remoto do Resumo da máquina.
type remoteView struct {
	MachineID  string
	Admin      bool
	State      string // pronto, sem-agente, aguardando, nao-instalado, erro
	ID, Server string
	IDText     string // o ID em grupos de três, como o RustDesk mostra
	Error      string
	Checked    string
	// Link: o endereço que abre o RustDesk do técnico já nesta máquina, por este servidor e com
	// esta chave. Só depois do Acessar remotamente (que fica na auditoria).
	Link template.URL
}

// remoteAccessView monta o cartão (nil: o RustDesk não está configurado no servidor, ou a
// máquina não é Windows e o agente não o informa).
func (a *api) remoteAccessView(r *http.Request, id, osName string, admin bool) (*remoteView, error) {
	cfg := a.remoteAccess()
	if cfg == nil {
		return nil, nil
	}
	v := &remoteView{MachineID: id, Admin: admin}
	h, found, err := a.store.HostState(r.Context(), id)
	if err != nil {
		return nil, err
	}
	var st *protocol.RemoteAccessState
	if found && h.State != nil {
		st = h.State.RemoteAccess
	}
	if st == nil {
		caps, err := a.store.MachineCapabilities(r.Context(), id)
		if err != nil {
			return nil, err
		}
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
	v.ID, v.Server, v.Error, v.IDText = st.ID, st.Server, st.Error, rustDeskIDText(st.ID)
	switch {
	case !st.Installed && st.Error == "":
		v.State = "nao-instalado"
	case st.Configured && st.ID != "" && st.Server == cfg.Server:
		v.State = "pronto"
		if admin && r.URL.Query().Get("acesso") == "1" {
			v.Link = rustDeskLink(st.ID, *cfg)
		}
	case st.Error == "" && st.Server != cfg.Server:
		v.State, v.Error = "erro", "o RustDesk ainda está com outro servidor; o agente corrige na próxima conferência"
	default:
		v.State = "erro"
	}
	return v, nil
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
	h, found, err := a.store.HostState(r.Context(), id)
	if err != nil {
		a.internalError(w, r, "ler o estado da máquina", err)
		return
	}
	var st *protocol.RemoteAccessState
	if found && h.State != nil {
		st = h.State.RemoteAccess
	}
	if st == nil || !st.Configured || !protocol.ValidRustDeskID(st.ID) || st.Server != cfg.Server {
		http.Redirect(w, r, back+"?erro=acesso-indisponivel#acesso-remoto", http.StatusSeeOther)
		return
	}
	a.audit(r, s, "maquina.acesso_remoto", id, fmt.Sprintf("RustDesk ID %s, servidor %s (a pessoa na máquina aceita na tela)", st.ID, cfg.Server))
	http.Redirect(w, r, back+"?acesso=1#acesso-remoto", http.StatusSeeOther)
}

var _ = template.Must(pages.New("acesso-remoto").Parse(`{{with .}}<div class="card" id="acesso-remoto"><div class="card-cab"><h2>Acesso remoto</h2><span class="muted">RustDesk{{if .Checked}} · conferido {{.Checked}}{{end}}</span></div>
{{if eq .State "pronto"}}<dl class="dados"><dt>ID do RustDesk</dt><dd><code>{{.IDText}}</code></dd><dt>Servidor</dt><dd>{{.Server}}</dd><dt>Aprovação</dt><dd>na tela: quem está na máquina aceita cada conexão</dd></dl>
{{if .Link}}<p class="aviso ok" role="status">Acesso registrado na auditoria. <a class="btn primario" href="{{.Link}}">Abrir no RustDesk</a></p>
<p class="muted">O RustDesk do seu computador abre já nesta máquina, por este servidor (precisa estar instalado; o navegador pede para abrir o aplicativo). Quem está na máquina vê o pedido e aceita, ou não: sem ninguém na frente, não há acesso.</p>
{{else if .Admin}}<form class="acao" method="post" action="/painel/maquinas/{{.MachineID}}/acesso-remoto"><button type="submit">Acessar remotamente</button>
<span class="muted">Fica na auditoria; depois, o botão Abrir no RustDesk. A pessoa na máquina aceita a conexão na tela.</span></form>{{end}}
{{else if eq .State "nao-instalado"}}<p class="vazio">O RustDesk não está instalado nesta máquina. Instale pela Central de software, por campanha ou pela padronização (o programa RustDesk); o agente aponta o RustDesk para este servidor na conferência seguinte.</p>
{{else if eq .State "aguardando"}}<p class="vazio">Aguardando o agente conferir o RustDesk desta máquina (no próximo check-in).</p>
{{else if eq .State "sem-agente"}}<p class="vazio">O agente desta máquina ainda não configura o RustDesk: atualize o agente.</p>
{{else}}<p class="aviso atencao">O RustDesk desta máquina não está pronto: {{.Error}}.</p>{{if .IDText}}<p class="muted">ID do RustDesk: <code>{{.IDText}}</code></p>{{end}}{{end}}
</div>{{end}}`))
