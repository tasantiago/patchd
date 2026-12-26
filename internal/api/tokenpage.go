package api

import (
	"fmt"
	"html/template"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"github.com/tasantiago/patchd/internal/identity"
	"github.com/tasantiago/patchd/internal/panel"
)

// A página de um token que já existe (docs/instalar-no-windows.md): os instaladores dele, para baixar de novo. O servidor só tem o hash do token,
// então cada download leva um segredo novo, ligado ao mesmo token (store.CopyEnrollmentToken). Abrir a página não cria nada.

// tokenRef: no lugar do token, os formulários desta página mandam o número dele.
const tokenRef = "id:"

type tokenPageView struct {
	pageBase
	ID                            int64
	Note, Created, Expires, State string
	Uses, MaxUses                 int
	LastUse                       string
	Valid                         bool
	Renew                         *renewForm // vencido ou esgotado: o que falta para voltar a baixar
	Version, Relay                string
	Windows                       winInstallerView
	Mac                           macInstallerView
	Linux                         linuxInstallerView
}

func (a *api) enrollmentTokenByID(r *http.Request, id int64) (t identity.EnrollmentToken, ok bool, err error) {
	list, err := a.store.EnrollmentTokens(r.Context())
	if err != nil {
		return t, false, err
	}
	i := slices.IndexFunc(list, func(x identity.EnrollmentToken) bool { return x.ID == id })
	if i < 0 {
		return t, false, nil
	}
	return list[i], true, nil
}

// tokenPage: GET /painel/configuracao/agente/token/{id}, só admin.
func (a *api) tokenPage(w http.ResponseWriter, r *http.Request, s panel.Session) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		http.NotFound(w, r)
		return
	}
	t, ok, err := a.enrollmentTokenByID(r, id)
	if err != nil {
		a.internalError(w, r, "ler o token", err)
		return
	}
	if !ok {
		http.NotFound(w, r)
		return
	}
	if t.Order != 0 {
		http.Redirect(w, r, provisionPath(t.Order), http.StatusSeeOther)
		return
	}
	now := a.now()
	v := tokenPageView{pageBase: a.baseFor(r.Context(), s, "Token de registro", "configuracao"), ID: t.ID, Note: t.Note, Created: a.stamp(t.CreatedAt), Expires: a.expiry(t.ExpiresAt),
		State: t.Status(now), Uses: t.Uses, MaxUses: t.MaxUses, Valid: t.Refuses(now) == nil, Relay: a.relayAddr()}
	if t.LastUseAt != nil {
		v.LastUse = ago(now.Sub(*t.LastUseAt))
	}
	if v.Valid {
		ref := tokenRef + strconv.FormatInt(id, 10)
		v.Version, _ = a.publishedVersion()
		v.Windows, v.Mac, v.Linux = a.winInstaller(ref), a.macInstaller(ref), a.linuxInstaller(ref)
	} else {
		v.Renew = renewal(t, 0)
	}
	a.render(w, r, http.StatusOK, "token", v)
}

// installerToken: o token que vai dentro do instalador. sent é o próprio token, da página que o criou, ou tokenRef com o número de um que já
// existe: neste caso, um segredo novo, que vale pelo mesmo token. from diz de onde ele veio, para a trilha; problem, por que não há instalador.
func (a *api) installerToken(r *http.Request, s panel.Session, sent string) (plain, from, problem string, err error) {
	ref, reopened := strings.CutPrefix(sent, tokenRef)
	if !reopened {
		if !enrollmentToken.MatchString(sent) {
			return "", "", "o token não veio da página que o criou", nil
		}
		return sent, "um token de registro", "", nil
	}
	id, err := strconv.ParseInt(ref, 10, 64)
	if err != nil {
		return "", "", "esse token não existe", nil
	}
	t, ok, err := a.enrollmentTokenByID(r, id)
	switch {
	case err != nil:
		return "", "", "", err
	case !ok || t.Order != 0:
		return "", "", "esse token não existe", nil
	case t.RevokedAt != nil:
		return "", "", fmt.Sprintf("o token %d foi revogado: crie outro", id), nil
	case t.Refuses(a.now()) != nil:
		return "", "", fmt.Sprintf("o token %d está %s: renove-o antes de baixar", id, t.Status(a.now())), nil
	}
	plain, hash := identity.NewSecret(identity.EnrollmentPrefix)
	if ok, err = a.store.CopyEnrollmentToken(r.Context(), id, hash, s.Username); err != nil {
		return "", "", "", err
	} else if !ok { // revogado no meio do caminho
		return "", "", fmt.Sprintf("o token %d foi revogado: crie outro", id), nil
	}
	return plain, fmt.Sprintf("o token %d", id), "", nil
}

func init() {
	template.Must(pages.New("token").Parse(`{{template "topo" .}}
<p><a href="/painel/configuracao?aba=agente">← Configuração › Agente</a></p>
<h1>Token de registro {{.ID}}{{with .Note}}: {{.}}{{end}}</h1>
<p class="muted">Criado em {{.Created}} · {{if .Valid}}vence{{else}}vencimento{{end}}: {{.Expires}} · {{.Uses}} de {{if .MaxUses}}{{.MaxUses}}{{else}}ilimitados{{end}} usos{{with .LastUse}}, o último {{.}}{{end}} · <b>{{.State}}</b></p>
{{if .Valid}}<p>Baixe quantas vezes precisar. Todos os instaladores deste token têm o mesmo prazo e contam juntos; o que você já distribuiu continua servindo. Revogar o token derruba todos.</p>
{{with .Relay}}<p class="muted">Vale dentro da rede e fora dela: o agente tenta o servidor direto e, sem resposta, o relé ({{.}}).</p>{{end}}
<div class="card" id="windows"><div class="card-cab"><h2>Windows</h2>{{with .Version}}<span class="muted">patchd-agent {{.}}</span>{{end}}</div>{{template "instalador-windows" .Windows}}</div>
<div class="card" id="linux"><div class="card-cab"><h2>Linux</h2></div>{{template "instalador-linux" .Linux}}</div>
{{template "instalador-mac" .Mac}}
<p class="muted">O valor escrito do token não aparece aqui: o servidor não o guarda. Quem instala com os arquivos separados precisa dele, e cria outro token.</p>
{{else if .Renew}}<p class="aviso atencao">Este token não registra mais ninguém. Renove-o para baixar os instaladores: os que já foram distribuídos voltam a servir também.</p>
<div class="card"><div class="card-cab"><h2>Renovar</h2></div>{{template "renovar-token" .Renew}}</div>
{{else}}<p class="aviso erro">Este token foi revogado e não volta. Crie outro em <a href="/painel/configuracao?aba=agente">Configuração › Agente</a>. Os computadores que já entraram com ele continuam funcionando.</p>{{end}}
{{template "fim" .}}`))
}
