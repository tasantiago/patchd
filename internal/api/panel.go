package api

import (
	"context"
	"errors"
	"fmt"
	"html/template"
	"net"
	"net/http"
	"net/netip"
	"strings"
	"sync"
	"time"

	"github.com/tasantiago/patchd/internal/identity"
	"github.com/tasantiago/patchd/internal/panel"
	"github.com/tasantiago/patchd/internal/siem"
	"github.com/tasantiago/patchd/internal/store"
)

// sessionCookie é o cookie da sessão do painel. Leva o segredo; o banco guarda o hash.
const sessionCookie = "patchd_sessao"

// sessionCookieName: com TLS, o nome leva o prefixo __Host-. O navegador só aceita um cookie assim se ele
// vier por HTTPS, deste endereço exato, sem Domain: outro site do mesmo domínio (ou uma página em HTTP)
// não consegue plantar aqui a sessão de outra conta.
func sessionCookieName(r *http.Request) string {
	if r.TLS != nil {
		return "__Host-" + sessionCookie
	}
	return sessionCookie
}

// sessionSecret: o segredo da sessão que o navegador mandou.
func sessionSecret(r *http.Request) (string, bool) {
	c, err := r.Cookie(sessionCookieName(r))
	if err != nil || !strings.HasPrefix(c.Value, panel.SessionPrefix) {
		return "", false
	}
	return c.Value, true
}

// Limites do login (Aula 7.2). As falhas contam por usuário+IP (quem erra a própria
// senha) e por IP (quem testa muitos nomes). A janela é a mesma: 15 minutos.
const (
	loginWindow       = 15 * time.Minute
	loginFailsPerUser = 5
	loginFailsPerIP   = 20
	// Conferências de senha simultâneas: cada uma gasta ~0,2 s de CPU (PBKDF2); sem o
	// limite, uma rajada de logins pararia o servidor.
	loginConcurrent = 4
	maxLoginBody    = 8 << 10
	// Recusas de quem ainda não entrou, por IP, que vão para a auditoria em loginWindow.
	refusalsAudited = 40
	touchEvery      = time.Minute // o uso da sessão é gravado no máximo uma vez por minuto
)

// PanelStore é o que o painel precisa do armazenamento (parte de Store).
type PanelStore interface {
	PanelUser(ctx context.Context, name string) (panel.User, bool, error)
	CreatePanelSession(ctx context.Context, tokenHash []byte, s panel.Session) error
	PanelSession(ctx context.Context, tokenHash []byte) (panel.Session, bool, error)
	TouchPanelSession(ctx context.Context, tokenHash []byte, at time.Time) error
	DeletePanelSession(ctx context.Context, tokenHash []byte) error
	DeleteExpiredPanelSessions(ctx context.Context, now time.Time) (int64, error)
}

// loginLimiter conta as falhas de login na memória do processo. Reiniciar o servidor
// zera a contagem: aceitável, porque reiniciar não está ao alcance de quem tenta senhas.
type loginLimiter struct {
	mu    sync.Mutex
	fails map[string][]time.Time
}

func (l *loginLimiter) recent(key string, now time.Time) []time.Time {
	kept := l.fails[key][:0]
	for _, t := range l.fails[key] {
		if now.Sub(t) < loginWindow {
			kept = append(kept, t)
		}
	}
	if len(kept) == 0 {
		delete(l.fails, key)
		return nil
	}
	l.fails[key] = kept
	return kept
}

// quota é o limite de uma chave: no máximo limit tentativas erradas em loginWindow.
type quota struct {
	key   string
	limit int
}

// take reserva uma tentativa em todas as chaves, ou em nenhuma, e devolve quantas a primeira chave
// já tem com esta; 0 é "tentativas demais". A
// reserva vem antes de conferir a senha ou o código. Conferir o limite antes e anotar a falha só
// depois deixaria passar, numa rajada, tudo o que coubesse no meio. Quem acertou, ou não chegou a
// ser conferido, devolve a reserva (giveBack).
func (l *loginLimiter) take(now time.Time, qs ...quota) int {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.fails == nil {
		l.fails = map[string][]time.Time{}
	}
	// Limpeza das chaves antigas: sem ela, nomes inventados acumulariam para sempre.
	if len(l.fails) > 10_000 {
		for k := range l.fails {
			l.recent(k, now)
		}
	}
	for _, q := range qs {
		if len(l.recent(q.key, now)) >= q.limit {
			return 0
		}
	}
	for _, q := range qs {
		l.fails[q.key] = append(l.fails[q.key], now)
	}
	return len(l.fails[qs[0].key])
}

// giveBack devolve uma tentativa que não era falha.
func (l *loginLimiter) giveBack(qs ...quota) {
	l.mu.Lock()
	defer l.mu.Unlock()
	for _, q := range qs {
		if n := len(l.fails[q.key]); n > 1 {
			l.fails[q.key] = l.fails[q.key][:n-1]
		} else {
			delete(l.fails, q.key)
		}
	}
}

// forget zera a contagem da chave: quem acertou recomeça.
func (l *loginLimiter) forget(q quota) {
	l.mu.Lock()
	defer l.mu.Unlock()
	delete(l.fails, q.key)
}

// loginQuotas: o usuário neste IP e o IP inteiro.
func loginQuotas(user, ip string) (perUser, perIP quota) {
	ip = limitAddr(ip)
	return quota{"u\x00" + user + "\x00" + ip, loginFailsPerUser}, quota{"ip\x00" + ip, loginFailsPerIP}
}

// limitAddr é o endereço como os limites o contam. No IPv6, um computador escolhe à vontade entre os
// endereços da rede dele (/64): a rede inteira conta como um só.
func limitAddr(ip string) string {
	a, err := netip.ParseAddr(ip)
	if err != nil {
		return ip
	}
	if a = a.Unmap().WithZone(""); a.Is6() {
		if p, err := a.Prefix(64); err == nil {
			return p.String()
		}
	}
	return a.String()
}

// remoteIP é o IP de quem conectou. Atrás de um proxy reverso (Módulo 9), viria do
// cabeçalho que o proxy preenche, e só dele.
func remoteIP(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

type sessionKey struct{}

// SessionFrom devolve a sessão do painel que autenticou a requisição.
func SessionFrom(ctx context.Context) (panel.Session, bool) {
	s, ok := ctx.Value(sessionKey{}).(panel.Session)
	return s, ok
}

// currentSession lê o cookie e devolve a sessão válida. Sessão vencida é apagada.
func (a *api) currentSession(r *http.Request) (panel.Session, []byte, bool, error) {
	secret, ok := sessionSecret(r)
	if !ok {
		return panel.Session{}, nil, false, nil
	}
	hash := identity.Hash(secret)
	s, found, err := a.store.PanelSession(r.Context(), hash)
	if err != nil || !found {
		return panel.Session{}, nil, false, err
	}
	now := a.now()
	if !s.Valid(now) {
		if err := a.store.DeletePanelSession(r.Context(), hash); err != nil {
			return panel.Session{}, nil, false, err
		}
		return panel.Session{}, nil, false, nil
	}
	if now.Sub(s.LastSeenAt) >= touchEvery {
		if err := a.store.TouchPanelSession(r.Context(), hash, now); err != nil {
			return panel.Session{}, nil, false, err
		}
		s.LastSeenAt = now
	}
	return s, hash, true, nil
}

// sessionAuth protege as rotas de leitura da API: sem sessão, 401 em JSON.
func (a *api) sessionAuth(next http.HandlerFunc) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s, _, ok, err := a.currentSession(r)
		if err != nil {
			a.internalError(w, r, "conferir sessão", err)
			return
		}
		if !ok {
			writeError(w, http.StatusUnauthorized, "unauthorized", "sessão do painel ausente ou vencida: entre em /painel/entrar")
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		next(w, r.WithContext(context.WithValue(r.Context(), sessionKey{}, s)))
	})
}

// panelPage protege as páginas do painel: sem sessão, volta para o login.
func (a *api) panelPage(next http.HandlerFunc) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s, _, ok, err := a.currentSession(r)
		if err != nil {
			a.internalError(w, r, "conferir sessão", err)
			return
		}
		if !ok {
			a.toLogin(w, r)
			return
		}
		ctx := context.WithValue(r.Context(), sessionKey{}, s)
		if r.Method == http.MethodGet || r.Method == http.MethodHead {
			ctx = context.WithValue(ctx, screenRead{}, true)
		}
		next(w, r.WithContext(ctx))
	})
}

// sameOrigin recusa POSTs que um navegador enviou a partir de outro site (CSRF), com a
// proteção da biblioteca padrão (Go 1.25): Sec-Fetch-Site, ou Origin contra o Host.
// Pedidos sem esses cabeçalhos (curl, scripts) passam: não vêm de navegador, não há CSRF.
func (a *api) sameOrigin(next http.HandlerFunc) http.Handler {
	cop := http.NewCrossOriginProtection()
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := cop.Check(r); err != nil {
			a.logger.Warn("formulário do painel recusado: outra origem", "error", err,
				"remote", remoteIP(r), "request_id", RequestID(r.Context()))
			if a.siemConfig().On() && a.siemSeen.once("origem\x00"+limitAddr(remoteIP(r)), 15*time.Minute, a.now()) {
				a.security(r.Context(), store.SecurityEvent{Action: siem.OtherOrigin, Target: r.URL.Path, Remote: remoteIP(r), Detail: "origem: " + r.Header.Get("Origin")})
			}
			http.Error(w, "pedido de outra origem recusado", http.StatusForbidden)
			return
		}
		if err := checkFormText(w, r); err != nil {
			a.logger.Warn("formulário do painel recusado", "error", err, "path", r.URL.Path,
				"remote", remoteIP(r), "request_id", RequestID(r.Context()))
			status := http.StatusBadRequest
			if _, big := errors.AsType[*http.MaxBytesError](err); big {
				status = http.StatusRequestEntityTooLarge
			}
			http.Error(w, "formulário recusado: "+err.Error(), status)
			return
		}
		next(w, r)
		// O formulário pode ter mudado a lista do Inventário (listcache.go). Os comandos da Tela
		// remota (clique, tecla, texto: um por segundo numa sessão) não mudam: zerar a cópia a
		// cada clique mandaria a lista de todos os admins de volta ao banco.
		if !strings.HasPrefix(r.URL.Path, "/painel/tela/") {
			a.listChanged()
		}
	})
}

// pageHeaders: páginas do painel nunca vão para cache nem para dentro de frames, e só
// carregam o que vem delas mesmas.
func pageHeaders(w http.ResponseWriter) {
	h := w.Header()
	h.Set("Content-Type", "text/html; charset=utf-8")
	h.Set("Cache-Control", "no-store")
	h.Set("Content-Security-Policy", "default-src 'none'; img-src 'self'; style-src 'self'; form-action 'self'; frame-ancestors 'none'; base-uri 'none'")
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Referrer-Policy", "same-origin")
}

type loginData struct {
	Username string
	Error    string
	AD       bool // o login é pelo AD: a dica diz para usar o usuário da rede
	OIDC     bool // botão "Entrar com o RHBK" (Aula 9.4)
	Brand    string
	Logo     string // Aula 19.1: o logotipo enviado pelo admin; vazio: o ícone padrão
	Back     string // o link veio de outro site: a pessoa pode já ter entrado (goback.go)
	Kept     string // o texto que não foi enviado porque a sessão venceu
}

func (a *api) renderLogin(w http.ResponseWriter, status int, d loginData) {
	d.OIDC, d.Brand, d.Logo = a.oidc != nil, a.brandName(), a.logoURL(context.Background())
	pageHeaders(w)
	w.WriteHeader(status)
	_ = loginTemplate.Execute(w, d)
}

// loginForm mostra o formulário; com sessão válida, vai direto ao painel.
func (a *api) loginForm(w http.ResponseWriter, r *http.Request) {
	if _, _, ok, err := a.currentSession(r); err == nil && ok {
		http.Redirect(w, r, afterLogin(w, r), http.StatusSeeOther)
		return
	}
	a.renderLogin(w, http.StatusOK, loginData{AD: a.directory != nil, Back: alreadyIn(r)})
}

// login confere usuário e senha e abre a sessão. A mensagem de erro é sempre a mesma:
// dizer "usuário não existe" ajudaria quem tenta adivinhar.
func (a *api) login(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, maxLoginBody)
	if err := r.ParseForm(); err != nil {
		a.renderLogin(w, http.StatusBadRequest, loginData{Error: "Formulário inválido.", AD: a.directory != nil})
		return
	}
	user := panel.NormalizeUsername(r.PostFormValue("usuario"))
	pw := r.PostFormValue("senha")
	ip, now := remoteIP(r), a.now()
	logUser := user
	if !panel.ValidUsername(user) {
		logUser = "(fora do padrão)" // o que se digita no campo errado pode ser a senha
	}

	perUser, perIP := loginQuotas(user, ip)
	tries := a.limiter.take(now, perIP, perUser)
	if tries == 0 {
		a.count(loginsOf, "senha", "bloqueado")
		a.logger.Warn("login bloqueado: tentativas demais", "username", logUser, "remote", ip, "request_id", RequestID(r.Context()))
		a.auditRefusal(r, logUser, "", "login.bloqueado", "tentativas demais")
		a.renderLogin(w, http.StatusTooManyRequests, loginData{Username: user, Error: "Tentativas demais. Aguarde 15 minutos.", AD: a.directory != nil})
		return
	}

	res, err := a.authenticate(r, user, pw)
	if err != nil {
		a.limiter.giveBack(perUser, perIP) // não chegou a ser conferida
		a.internalError(w, r, "conferir usuário do painel", err)
		return
	}
	if !res.ok {
		a.count(loginsOf, "senha", "recusado")
		a.logger.Warn("login recusado", "username", logUser, "reason", res.reason, "remote", ip, "request_id", RequestID(r.Context()))
		a.auditRefusal(r, logUser, "", "login.recusado", res.reason)
		if tries == loginFailsPerIP { // uma vez por ataque: vira aviso de segurança (internal/alerts)
			a.logger.Warn("muitas senhas erradas do mesmo endereço", "remote", ip, "request_id", RequestID(r.Context()))
			a.auditAs(r, "", "", "login.ataque", ip, fmt.Sprintf("%d senhas erradas em 15 minutos, a última para %s", tries, logUser))
		}
		a.renderLogin(w, http.StatusUnauthorized, loginData{Username: user, Error: "Usuário ou senha inválidos.", AD: a.directory != nil})
		return
	}
	a.limiter.forget(perUser)
	a.limiter.giveBack(perIP)
	if a.askSecondFactor(w, r, user, res) { // pediu o código, ou o cadastro: a sessão ainda não abre
		return
	}
	if !a.openSession(w, r, user, res.name, res.role, res.source) {
		return
	}
	a.count(loginsOf, "senha", "ok")
	http.Redirect(w, r, afterLogin(w, r), http.StatusSeeOther)
}

// openSession abre a sessão e põe o cookie (login por senha e pelo RHBK). name é o nome
// de exibição (vazio na conta local). Em erro, já respondeu e devolve false.
func (a *api) openSession(w http.ResponseWriter, r *http.Request, user, name, role, source string) bool {
	now := a.now()
	if n, err := a.store.DeleteExpiredPanelSessions(r.Context(), now); err != nil {
		a.logger.Warn("limpeza das sessões vencidas", "error", err)
	} else if n > 0 {
		a.logger.Info("sessões vencidas apagadas", "count", n)
	}
	// Segredo novo a cada login: um cookie antigo plantado no navegador nunca vira sessão.
	plain, hash := identity.NewSecret(panel.SessionPrefix)
	s := panel.Session{Username: user, DisplayName: panel.CleanDisplayName(name), Role: role, Source: source,
		CreatedAt: now, ExpiresAt: now.Add(panel.SessionMaxAge), LastSeenAt: now}
	if err := a.store.CreatePanelSession(r.Context(), hash, s); err != nil {
		a.internalError(w, r, "abrir sessão do painel", err)
		return false
	}
	// O robô do Telegram segue o perfil do último login: quem saiu do grupo perde o robô aqui.
	if err := a.store.SetTelegramRole(r.Context(), source, user, role); err != nil {
		a.logger.Error("gravar o perfil do vínculo do Telegram", "error", err, "username", user)
	}
	// #nosec G124 -- Secure segue o TLS da conexão (o laboratório roda sem TLS)
	http.SetCookie(w, &http.Cookie{
		Name: sessionCookieName(r), Value: plain, Path: "/",
		HttpOnly: true, SameSite: http.SameSiteStrictMode, Secure: r.TLS != nil,
	})
	a.logger.Info("login no painel", "username", s.Username, "role", s.Role, "source", s.Source,
		"remote", remoteIP(r), "request_id", RequestID(r.Context()))
	a.audit(r, s, "login.ok", "", "perfil "+s.Role)
	return true
}

// Directory confere a senha num diretório externo (o AD, Aula 7.3) e devolve o perfil e
// o nome de exibição (Aula 15.5; vazio quando o diretório não tem). Erros: panel.ErrBadCredentials e panel.ErrNoRole recusam o login; qualquer outro quer
// dizer "não foi possível conferir", e só aí a conta local de contingência é tentada.
type Directory interface {
	Authenticate(ctx context.Context, user, password string) (role, name string, err error)
}

// WithDirectory liga o login pelo AD.
func WithDirectory(d Directory) Option {
	return func(a *api) { a.directory = d }
}

type authResult struct {
	ok                 bool
	role, source, name string
	reason             string // por que foi recusado (só para o log)
}

// authenticate decide quem confere a senha. Com o AD ligado, só ele; a conta local
// entra apenas quando o AD não pôde responder (rede, certificado, configuração). Se a
// conta local valesse sempre, seria uma porta lateral fora do ciclo de vida do AD
// (desligamento, bloqueio, troca de senha).
func (a *api) authenticate(r *http.Request, user, pw string) (authResult, error) {
	if a.directory != nil {
		role, name, err := a.directory.Authenticate(r.Context(), user, pw)
		switch {
		case err == nil:
			return authResult{ok: true, role: role, name: name, source: panel.SourceAD}, nil
		case errors.Is(err, panel.ErrBadCredentials), errors.Is(err, panel.ErrNoRole):
			return authResult{reason: "AD: " + err.Error()}, nil
		}
		a.logger.Warn("AD indisponível: o login tenta a conta local de contingência",
			"error", err.Error(), "request_id", RequestID(r.Context()))
	}
	u, ok, err := a.checkLocal(r.Context(), user, pw)
	if err != nil || !ok {
		reason := "conta local recusada"
		if a.directory != nil {
			reason = "AD indisponível e conta local recusada"
		}
		return authResult{reason: reason}, err
	}
	return authResult{ok: true, role: u.Role, source: panel.SourceLocal}, nil
}

// checkLocal confere a senha do usuário local. Senha vazia nunca confere (no AD, um bind
// com senha vazia "funciona" sem autenticar: a regra vale desde já para as duas origens).
func (a *api) checkLocal(ctx context.Context, user, pw string) (panel.User, bool, error) {
	if pw == "" || len(pw) > panel.MaxPasswordBytes || !panel.ValidUsername(user) {
		return panel.User{}, false, nil
	}
	u, found, err := a.store.PanelUser(ctx, user)
	if err != nil {
		return panel.User{}, false, err
	}
	select {
	case a.hashSlots <- struct{}{}:
		defer func() { <-a.hashSlots }()
	case <-ctx.Done():
		return panel.User{}, false, ctx.Err()
	}
	if !found {
		return panel.User{}, panel.CheckPasswordUnknownUser(pw), nil
	}
	return u, panel.CheckPassword(u.PasswordHash, pw), nil
}

// logout encerra a sessão no servidor e apaga o cookie.
func (a *api) logout(w http.ResponseWriter, r *http.Request) {
	s, hash, ok, err := a.currentSession(r)
	if err != nil {
		a.internalError(w, r, "conferir sessão", err)
		return
	}
	if ok {
		if err := a.store.DeletePanelSession(r.Context(), hash); err != nil {
			a.internalError(w, r, "encerrar sessão do painel", err)
			return
		}
		a.logger.Info("saída do painel", "username", s.Username, "remote", remoteIP(r), "request_id", RequestID(r.Context()))
		a.audit(r, s, "sessao.sair", "", "")
	}
	// #nosec G124 -- apaga o cookie da sessão; os atributos repetem os de quem o criou
	http.SetCookie(w, &http.Cookie{Name: sessionCookieName(r), Value: "", Path: "/", MaxAge: -1,
		HttpOnly: true, SameSite: http.SameSiteStrictMode, Secure: r.TLS != nil})
	http.Redirect(w, r, "/painel/entrar", http.StatusSeeOther)
}

var loginTemplate = template.Must(template.New("entrar").Parse(`<!doctype html>
<html lang="pt-BR"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1">
<title>{{.Brand}} · entrar</title>` + faviconLink + styleLink + `</head><body class="entrar">
<div class="entrar-marca">{{if .Logo}}<img src="{{.Logo}}" alt="">{{else}}<span class="escudo">` + shieldSVG + `</span>{{end}}<span>{{.Brand}}</span></div>
<main class="entrar"><div class="card">
<h1>Entrar</h1>
{{if .Error}}<p class="aviso erro" role="alert">{{.Error}}</p>{{end}}
{{if .Kept}}<p class="aviso erro" role="alert"><strong>A sessão venceu e o texto não foi enviado.</strong> Copie-o antes de entrar: você volta para a mesma página.</p>
<label>O que você escreveu <textarea rows="6" readonly>{{.Kept}}</textarea></label>{{end}}
{{if .Back}}<p class="aviso">Já entrou neste navegador? <a href="{{.Back}}">Abrir a página do link</a></p>{{end}}
{{if .OIDC}}<a class="sso" href="/painel/oidc/entrar">Entrar com o RHBK (login único)</a>
<p class="ou">ou com usuário e senha</p>{{end}}
<form method="post" action="/painel/entrar">
<label>Usuário <input name="usuario" value="{{.Username}}" autocomplete="username" required{{if not .Kept}} autofocus{{end}}></label>
{{if .AD}}<small>O usuário da rede, sem o domínio.</small>{{end}}
<label>Senha <input name="senha" type="password" autocomplete="current-password" required></label>
<button type="submit">Entrar</button>
</form></div></main></body></html>
`))
