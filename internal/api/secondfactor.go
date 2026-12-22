package api

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/hkdf"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"html/template"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/tasantiago/patchd/internal/identity"
	"github.com/tasantiago/patchd/internal/panel"
	"github.com/tasantiago/patchd/internal/store"
	"github.com/tasantiago/patchd/internal/totp"
)

// O segundo fator do login (docs/segundo-fator.md): depois da senha, o código de 6 dígitos do
// aplicativo autenticador, ou um código de reserva. Cada pessoa cadastra o seu; o parâmetro o exige
// dos administradores, ou de todos. Vale para a conta local e a do AD: no login pelo RHBK, quem
// cuida disso é o RHBK.
//
// Entre a senha e o código não há sessão: a página leva um bilhete cifrado e autenticado pelo
// servidor, que vale 5 minutos e só serve para esta etapa.

// SecondFactorKey: de quem o segundo fator é exigido.
const SecondFactorKey = "PATCHD_SEGUNDO_FATOR"

// Os valores do parâmetro.
const (
	FactorOptional = "opcional"
	FactorAdmins   = "admin"
	FactorAll      = "todos"
)

const (
	factorTicketTTL = 5 * time.Minute  // para digitar o código
	factorSetupTTL  = 15 * time.Minute // para instalar o aplicativo e ler o QR
	factorFailsIP   = 5                // códigos errados de uma conta, de um IP, em 15 minutos
	factorFailsAll  = 20               // e de todos os IPs juntos
	reserveCodes    = 10
)

// factorCipher: a cifra de uma finalidade, com a chave derivada da mestra das integrações. Sem ela, a
// da partida deste processo (basta para o bilhete do login; não para guardar o segredo).
func (a *api) factorCipher(purpose string) (cipher.AEAD, error) {
	master := a.tgKey
	if len(master) == 0 {
		master = a.factorKey[:]
	}
	key, err := hkdf.Key(sha256.New, master, nil, "patchd segundo fator v1: "+purpose, 32)
	if err != nil {
		return nil, err
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCMWithRandomNonce(block)
}

// factorTicket: o que a página leva de uma etapa para a outra.
type factorTicket struct {
	Kind   string    `json:"k"` // login (falta o código) ou cadastro (falta cadastrar)
	User   string    `json:"u"`
	Source string    `json:"s"`
	Name   string    `json:"n,omitempty"`
	Role   string    `json:"r,omitempty"`
	Secret []byte    `json:"x,omitempty"` // o segredo do cadastro
	Until  time.Time `json:"t"`
	// Over: o cadastro que este substitui (zero: nenhum). Se a conta mudou de autenticador desde que o
	// QR apareceu, o bilhete não serve: senão, um QR aberto antes trocaria o novo sem pedir o código dele.
	Over time.Time `json:"o,omitzero"`
}

const (
	ticketLogin = "login"
	ticketSetup = "cadastro"
)

func (a *api) sealTicket(t factorTicket) (string, error) {
	c, err := a.factorCipher("bilhete")
	if err != nil {
		return "", err
	}
	raw, err := json.Marshal(t) // #nosec G117 -- o segredo do cadastro sai daqui cifrado, na linha do Seal
	if err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(c.Seal(nil, nil, raw, nil)), nil // #nosec G407 -- NewGCMWithRandomNonce sorteia o nonce a cada Seal e exige nil aqui
}

func (a *api) openTicket(s string) (t factorTicket, ok bool) {
	raw, err := base64.RawURLEncoding.DecodeString(s)
	if err != nil {
		return t, false
	}
	c, err := a.factorCipher("bilhete")
	if err != nil {
		return t, false
	}
	plain, err := c.Open(nil, nil, raw, nil)
	if err != nil || json.Unmarshal(plain, &t) != nil {
		return t, false
	}
	return t, a.now().Before(t.Until)
}

// O segredo guardado fica preso à conta: a linha de uma não serve para outra.
func factorAccount(source, username string) []byte { return []byte(source + "\x00" + username) }

func (a *api) sealFactor(source, username string, secret []byte) ([]byte, error) {
	if len(a.tgKey) == 0 {
		return nil, errors.New("sem a chave mestra das integrações")
	}
	c, err := a.factorCipher("segredo")
	if err != nil {
		return nil, err
	}
	return c.Seal(nil, nil, secret, factorAccount(source, username)), nil // #nosec G407 -- idem
}

func (a *api) openFactor(f store.PanelFactor) ([]byte, error) {
	if len(a.tgKey) == 0 {
		return nil, errors.New("sem a chave mestra das integrações")
	}
	c, err := a.factorCipher("segredo")
	if err != nil {
		return nil, err
	}
	return c.Open(nil, nil, f.Secret, factorAccount(f.Source, f.Username))
}

// factorRequired: o parâmetro exige o segundo fator deste perfil. Sem a chave mestra não há como
// cadastrar, e exigir trancaria todo mundo do lado de fora: não se exige, e o log diz.
func (a *api) factorRequired(role string) bool {
	if a.params == nil {
		return false
	}
	switch a.params.Value(SecondFactorKey) {
	case FactorAll:
		return true
	case FactorAdmins:
		return role == panel.RoleAdmin
	}
	return false
}

// askSecondFactor responde com o pedido do código, ou com o cadastro, se for o caso. false: a sessão
// pode abrir.
func (a *api) askSecondFactor(w http.ResponseWriter, r *http.Request, user string, res authResult) bool {
	_, has, err := a.store.PanelFactor(r.Context(), res.source, user)
	if err != nil { // sem saber, não se entra
		a.internalError(w, r, "ler o segundo fator", err)
		return true
	}
	t := factorTicket{Kind: ticketLogin, User: user, Source: res.source, Name: res.name, Role: res.role, Until: a.now().Add(factorTicketTTL)}
	if !has {
		if !a.factorRequired(res.role) {
			return false
		}
		if len(a.tgKey) == 0 {
			a.logger.Error("o segundo fator é exigido, mas o servidor está sem a chave mestra das integrações: o login seguiu só com a senha",
				"username", user, "motivo", a.tgKeyProblem, "request_id", RequestID(r.Context()))
			return false
		}
		t.Kind, t.Secret, t.Until = ticketSetup, totp.NewSecret(), a.now().Add(factorSetupTTL)
	}
	a.renderSecondStep(w, r, http.StatusOK, t, "")
	return true
}

type secondStepData struct {
	Brand, Logo, Error, Ticket, Username string
	Setup                                *totpSetupView
	Codes                                []string // o cadastro terminou: a única vez em que aparecem
	Minutes                              int
	Next                                 string // para onde ir depois de guardar os códigos
}

func (a *api) renderSecondStep(w http.ResponseWriter, r *http.Request, status int, t factorTicket, msg string) {
	d := secondStepData{Brand: a.brandName(), Logo: a.logoURL(r.Context()), Error: msg, Username: t.User, Minutes: int(loginWindow / time.Minute)}
	sealed, err := a.sealTicket(t)
	if err == nil && t.Kind == ticketSetup {
		d.Setup, err = a.totpSetup(panel.Session{Username: t.User}, t.Secret, "")
	}
	if err != nil {
		a.internalError(w, r, "montar o segundo fator", err)
		return
	}
	d.Ticket = sealed
	pageHeaders(w)
	w.WriteHeader(status)
	_ = secondStepTemplate.Execute(w, d)
}

// factorQuotas: os códigos errados de uma conta, deste IP e de todos juntos.
func factorQuotas(source, user, ip string) (perIP, all quota) {
	k := "2f\x00" + source + "\x00" + user
	return quota{k + "\x00" + limitAddr(ip), factorFailsIP}, quota{k, factorFailsAll}
}

// checkFactor confere o código do aplicativo, ou o de reserva, e o gasta. why: por que não serviu.
func (a *api) checkFactor(r *http.Request, source, user, given string) (reserve bool, left int, why string, err error) {
	ip, now := remoteIP(r), a.now()
	perIP, all := factorQuotas(source, user, ip)
	n := a.limiter.take(now, perIP, all)
	if n == 0 {
		return false, 0, "Códigos errados demais. Aguarde 15 minutos.", nil
	}
	wrong := false // só o código que não confere fica na conta
	defer func() {
		if !wrong {
			a.limiter.giveBack(perIP, all)
		}
	}()
	f, found, err := a.store.PanelFactor(r.Context(), source, user)
	if err != nil {
		return false, 0, "", err
	}
	if !found {
		return false, 0, "Esta conta não tem mais o segundo fator. Entre de novo.", nil
	}
	digits := strings.ReplaceAll(strings.TrimSpace(given), " ", "")
	if hash, ok := reserveHash(given); ok {
		left, ok, err := a.store.UsePanelFactorCode(r.Context(), source, user, hash, now)
		if err != nil {
			return false, 0, "", err
		}
		if ok {
			a.limiter.forget(perIP)
			return true, left, "", nil
		}
	} else if len(digits) == totp.Digits {
		secret, err := a.openFactor(f)
		if err != nil {
			a.logger.Error("o segredo do segundo fator não abre (a chave mestra das integrações mudou?)", "username", user, "source", source, "error", err)
			return false, 0, "O servidor não consegue conferir o código (a chave mestra mudou). Use um código de reserva, ou peça a outro administrador para remover o seu segundo fator.", nil
		}
		if step, ok := totp.Verify(secret, digits, now); ok {
			fresh, err := a.store.UsePanelFactorStep(r.Context(), source, user, step, now)
			if err != nil {
				return false, 0, "", err
			}
			if !fresh {
				return false, 0, "Este código já foi usado. Espere o próximo aparecer no aplicativo.", nil
			}
			a.limiter.forget(perIP)
			return false, len(f.Codes), "", nil
		}
	}
	wrong = true
	a.auditAs(r, user, source, "login.codigo_recusado", "", "")
	if n == factorFailsIP {
		a.logger.Warn("segundo fator travado: a senha estava certa e os códigos, não", "username", user, "source", source, "remote", ip, "request_id", RequestID(r.Context()))
		a.auditAs(r, user, source, "login.codigo_bloqueado", user, fmt.Sprintf("%d códigos errados", factorFailsIP))
	}
	return false, 0, "O código não confere. Digite o que aparece agora no aplicativo; a hora do celular precisa estar automática.", nil
}

// secondStep: POST /painel/entrar/codigo (bilhete, codigo).
func (a *api) secondStep(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, maxLoginBody)
	if err := r.ParseForm(); err != nil {
		a.renderLogin(w, http.StatusBadRequest, loginData{Error: "Formulário inválido.", AD: a.directory != nil})
		return
	}
	t, ok := a.openTicket(r.PostFormValue("bilhete"))
	if !ok || t.Kind != ticketLogin && t.Kind != ticketSetup {
		a.renderLogin(w, http.StatusUnauthorized, loginData{Error: "O tempo para digitar o código acabou. Entre de novo.", AD: a.directory != nil})
		return
	}
	if t.Kind == ticketSetup {
		a.setupInLogin(w, r, t)
		return
	}
	reserve, left, why, err := a.checkFactor(r, t.Source, t.User, r.PostFormValue("codigo"))
	if err != nil {
		a.internalError(w, r, "conferir o segundo fator", err)
		return
	}
	if why != "" {
		a.count(loginsOf, "codigo", "recusado")
		a.renderSecondStep(w, r, http.StatusUnauthorized, t, why)
		return
	}
	if !a.openSession(w, r, t.User, t.Name, t.Role, t.Source) {
		return
	}
	a.count(loginsOf, "codigo", "ok")
	if reserve {
		a.auditAs(r, t.User, t.Source, "login.codigo_reserva", t.User, fmt.Sprintf("restam %d", left))
		http.Redirect(w, r, fmt.Sprintf("/painel/autenticador?reserva=%d", left), http.StatusSeeOther)
		return
	}
	http.Redirect(w, r, afterLogin(w, r), http.StatusSeeOther)
}

// setupInLogin termina o cadastro exigido no login: grava, abre a sessão e mostra os códigos de reserva.
func (a *api) setupInLogin(w http.ResponseWriter, r *http.Request, t factorTicket) {
	// O bilhete antigo não troca o autenticador de quem já o cadastrou noutra janela.
	if _, has, err := a.store.PanelFactor(r.Context(), t.Source, t.User); err != nil || has {
		if err != nil {
			a.internalError(w, r, "ler o segundo fator", err)
			return
		}
		a.renderLogin(w, http.StatusConflict, loginData{Error: "O segundo fator desta conta já foi cadastrado. Entre de novo.", AD: a.directory != nil})
		return
	}
	codes, ok, err := a.enrollFactor(r, t.Source, t.User, t.Secret, r.PostFormValue("codigo"))
	if err != nil {
		a.internalError(w, r, "gravar o segundo fator", err)
		return
	}
	if !ok {
		a.renderSecondStep(w, r, http.StatusUnprocessableEntity, t, "O código não confere. Digite o que aparece agora no aplicativo; a hora do celular precisa estar automática.")
		return
	}
	a.endOthers(r, panel.Session{Username: t.User, Source: t.Source}, t.Source, t.User, false)
	if !a.openSession(w, r, t.User, t.Name, t.Role, t.Source) {
		return
	}
	a.count(loginsOf, "codigo", "ok")
	next := afterLogin(w, r)
	pageHeaders(w)
	_ = secondStepTemplate.Execute(w, secondStepData{Brand: a.brandName(), Logo: a.logoURL(r.Context()), Username: t.User, Codes: codes, Next: next})
}

// enrollFactor confere o primeiro código e grava. ok falso: o código não confere.
func (a *api) enrollFactor(r *http.Request, source, user string, secret []byte, given string) (codes []string, ok bool, err error) {
	now := a.now()
	step, ok := totp.Verify(secret, given, now)
	if !ok {
		return nil, false, nil
	}
	box, err := a.sealFactor(source, user, secret)
	if err != nil {
		return nil, false, err
	}
	codes, hashes := newReserveCodes()
	if err := a.store.SavePanelFactor(r.Context(), store.PanelFactor{Source: source, Username: user, Secret: box, Codes: hashes, EnabledAt: now, LastStep: step}); err != nil {
		return nil, false, err
	}
	a.logger.Info("segundo fator cadastrado", "username", user, "source", source, "request_id", RequestID(r.Context()))
	a.auditAs(r, user, source, "fator.cadastrar", user, "")
	return codes, true, nil
}

// newReserveCodes sorteia os códigos de reserva: 15 letras e números cada (75 bits). O banco guarda
// só o hash.
func newReserveCodes() (codes, hashes []string) {
	for range reserveCodes {
		b := make([]byte, 15)
		_, _ = rand.Read(b) // nunca falha (crypto/rand, Go 1.24+)
		for i := range b {
			b[i] = telegramCodeAlfa[b[i]%32]
		}
		c := string(b[:5]) + "-" + string(b[5:10]) + "-" + string(b[10:])
		h, _ := reserveHash(c)
		codes, hashes = append(codes, c), append(hashes, h)
	}
	return codes, hashes
}

// reserveHash: o hash do que foi digitado, se tem a forma de um código de reserva.
func reserveHash(s string) (string, bool) {
	s = strings.ToUpper(strings.NewReplacer("-", "", " ", "").Replace(strings.TrimSpace(s)))
	if len(s) != 15 || strings.Trim(s, telegramCodeAlfa) != "" {
		return "", false
	}
	sum := sha256.Sum256([]byte("patchd reserva v1\x00" + s))
	return hex.EncodeToString(sum[:]), true
}

// --- A página da própria conta ----------------------------------------------------------

type factorRow struct{ Source, SourceLabel, Username, Since, Used string }

type factorView struct {
	pageBase
	OIDC       bool // o login foi pelo RHBK
	KeyOn      bool
	KeyProblem string
	Has        bool
	Required   bool
	Since      string
	Left       int
	Setup      *totpSetupView
	Codes      []string
	Rows       []factorRow // só para o admin
	Policy     string
}

func (a *api) factorView(r *http.Request, s panel.Session) (factorView, error) {
	v := factorView{pageBase: a.baseFor(r.Context(), s, "Segundo fator", ""), OIDC: s.Source == panel.SourceOIDC, KeyOn: len(a.tgKey) > 0, KeyProblem: a.tgKeyProblem,
		Required: a.factorRequired(s.Role)}
	f, has, err := a.store.PanelFactor(r.Context(), s.Source, s.Username)
	if err != nil {
		return v, err
	}
	if has {
		v.Has, v.Since, v.Left = true, a.stamp(f.EnabledAt), len(f.Codes)
	}
	if s.Role != panel.RoleAdmin {
		return v, nil
	}
	v.Policy = FactorOptional
	if a.params != nil && a.params.Value(SecondFactorKey) != "" {
		v.Policy = a.params.Value(SecondFactorKey)
	}
	list, err := a.store.PanelFactors(r.Context())
	for _, f := range list {
		row := factorRow{Source: f.Source, SourceLabel: panel.Session{Source: f.Source}.SourceLabel(), Username: f.Username, Since: a.stamp(f.EnabledAt), Used: "nunca"}
		if f.UsedAt != nil {
			row.Used = a.stamp(*f.UsedAt)
		}
		v.Rows = append(v.Rows, row)
	}
	return v, err
}

func (a *api) renderFactor(w http.ResponseWriter, r *http.Request, s panel.Session, status int, edit func(*factorView)) {
	w.Header().Set("Cache-Control", "no-store")
	v, err := a.factorView(r, s)
	if err != nil {
		a.internalError(w, r, "ler o segundo fator", err)
		return
	}
	if edit != nil {
		edit(&v)
	}
	a.render(w, r, status, "segundo-fator", v)
}

// factorPage: GET /painel/autenticador.
func (a *api) factorPage(w http.ResponseWriter, r *http.Request) {
	s, _ := SessionFrom(r.Context())
	a.renderFactor(w, r, s, http.StatusOK, func(v *factorView) {
		switch q := r.URL.Query(); {
		case q.Get("reserva") != "":
			v.Error = fmt.Sprintf("Você entrou com um código de reserva; restam %d. Se perdeu o celular, cadastre o autenticador de novo agora.", v.Left)
		case q.Get("feito") == "removido":
			v.Flash = "Segundo fator removido: o próximo login pede só a senha."
		case q.Get("feito") == "zerado":
			v.Flash = "Segundo fator removido da conta. No próximo login, a pessoa entra só com a senha, ou cadastra outro, se for exigido."
		case q.Get("erro") != "":
			v.Error = shortError(q.Get("erro"), 300)
		}
	})
}

func factorBack(w http.ResponseWriter, r *http.Request, why string) {
	http.Redirect(w, r, "/painel/autenticador?"+url.Values{"erro": {why}}.Encode(), http.StatusSeeOther)
}

// factorConfirm confere o código de quem já tem o segundo fator. Uma sessão deixada aberta não basta
// para trocar o autenticador da conta. false: já respondeu.
func (a *api) factorConfirm(w http.ResponseWriter, r *http.Request, s panel.Session) bool {
	_, _, why, err := a.checkFactor(r, s.Source, s.Username, r.PostFormValue("codigo"))
	if err != nil {
		a.internalError(w, r, "conferir o segundo fator", err)
		return false
	}
	if why != "" {
		factorBack(w, r, why)
		return false
	}
	return true
}

// factorNewAction: POST /painel/autenticador/novo (codigo, se já tem um).
func (a *api) factorNewAction(w http.ResponseWriter, r *http.Request, s panel.Session) {
	r.Body = http.MaxBytesReader(w, r.Body, maxLoginBody)
	switch {
	case s.Source == panel.SourceOIDC:
		factorBack(w, r, "Você entra pelo RHBK: o segundo fator é o de lá.")
		return
	case len(a.tgKey) == 0:
		factorBack(w, r, "O servidor está sem a chave mestra das integrações, que guarda o segredo do autenticador.")
		return
	}
	old, has, err := a.store.PanelFactor(r.Context(), s.Source, s.Username)
	if err != nil {
		a.internalError(w, r, "ler o segundo fator", err)
		return
	}
	if has && !a.factorConfirm(w, r, s) {
		return
	}
	a.renderFactorSetup(w, r, s, http.StatusOK, factorTicket{Kind: ticketSetup, User: s.Username, Source: s.Source, Secret: totp.NewSecret(),
		Until: a.now().Add(factorSetupTTL), Over: old.EnabledAt}, "")
}

func (a *api) renderFactorSetup(w http.ResponseWriter, r *http.Request, s panel.Session, status int, t factorTicket, msg string) {
	sealed, err := a.sealTicket(t)
	if err != nil {
		a.internalError(w, r, "montar o segundo fator", err)
		return
	}
	setup, err := a.totpSetup(s, t.Secret, sealed)
	if err != nil {
		a.internalError(w, r, "montar o QR do autenticador", err)
		return
	}
	setup.Error = msg
	a.renderFactor(w, r, s, status, func(v *factorView) { v.Setup = setup })
}

// factorConfirmAction: POST /painel/autenticador/confirmar (bilhete, codigo).
func (a *api) factorConfirmAction(w http.ResponseWriter, r *http.Request, s panel.Session) {
	r.Body = http.MaxBytesReader(w, r.Body, maxLoginBody)
	t, ok := a.openTicket(r.PostFormValue("bilhete"))
	if !ok || t.Kind != ticketSetup || t.Source != s.Source || t.User != s.Username || t.Role != "" {
		factorBack(w, r, "O QR venceu: comece o cadastro de novo.")
		return
	}
	if now, _, err := a.store.PanelFactor(r.Context(), s.Source, s.Username); err != nil {
		a.internalError(w, r, "ler o segundo fator", err)
		return
	} else if !now.EnabledAt.Equal(t.Over) {
		factorBack(w, r, "O autenticador desta conta mudou depois que este QR apareceu: comece o cadastro de novo.")
		return
	}
	codes, ok, err := a.enrollFactor(r, s.Source, s.Username, t.Secret, r.PostFormValue("codigo"))
	if err != nil {
		a.internalError(w, r, "gravar o segundo fator", err)
		return
	}
	if !ok {
		a.renderFactorSetup(w, r, s, http.StatusUnprocessableEntity, t, "O código não confere. Digite o que aparece agora no aplicativo; a hora do celular precisa estar automática.")
		return
	}
	ended := a.endOthers(r, s, s.Source, s.Username, true)
	a.renderFactor(w, r, s, http.StatusOK, func(v *factorView) {
		v.Codes, v.Flash = codes, "Segundo fator cadastrado: o próximo login pede o código."+ended
	})
}

// endOthers encerra as outras sessões da conta quando o segundo fator dela muda: quem troca o
// autenticador porque desconfia de alguém espera que esse alguém saia. Devolve a frase para a tela.
func (a *api) endOthers(r *http.Request, by panel.Session, source, user string, keepThis bool) string {
	var keep []byte
	if c, err := r.Cookie(sessionCookie); err == nil && keepThis {
		keep = identity.Hash(c.Value)
	}
	n, err := a.store.EndOtherSessions(r.Context(), source, user, keep)
	switch {
	case err != nil:
		a.logger.Error("encerrar as outras sessões da conta", "error", err, "username", user, "request_id", RequestID(r.Context()))
		return " As outras sessões desta conta não puderam ser encerradas: confira em Configuração › Acesso."
	case n == 0:
		return ""
	}
	a.audit(r, by, "sessao.encerrar", user, fmt.Sprintf("%d sessão(ões): o segundo fator da conta mudou", n))
	return fmt.Sprintf(" As outras sessões abertas desta conta (%d) foram encerradas.", n)
}

// factorCodesAction: POST /painel/autenticador/reserva (codigo): códigos novos, os antigos deixam de valer.
func (a *api) factorCodesAction(w http.ResponseWriter, r *http.Request, s panel.Session) {
	r.Body = http.MaxBytesReader(w, r.Body, maxLoginBody)
	if !a.factorConfirm(w, r, s) {
		return
	}
	codes, hashes := newReserveCodes()
	if _, err := a.store.SetPanelFactorCodes(r.Context(), s.Source, s.Username, hashes); err != nil {
		a.internalError(w, r, "gravar os códigos de reserva", err)
		return
	}
	a.audit(r, s, "fator.reserva", s.Username, "")
	a.renderFactor(w, r, s, http.StatusOK, func(v *factorView) {
		v.Codes, v.Flash = codes, "Códigos de reserva novos. Os anteriores deixaram de valer."
	})
}

// factorRemoveAction: POST /painel/autenticador/remover (codigo).
func (a *api) factorRemoveAction(w http.ResponseWriter, r *http.Request, s panel.Session) {
	r.Body = http.MaxBytesReader(w, r.Body, maxLoginBody)
	if a.factorRequired(s.Role) {
		factorBack(w, r, "O segundo fator é exigido do seu perfil: dá para trocar o autenticador, não para ficar sem.")
		return
	}
	if !a.factorConfirm(w, r, s) {
		return
	}
	if _, err := a.store.DeletePanelFactor(r.Context(), s.Source, s.Username); err != nil {
		a.internalError(w, r, "remover o segundo fator", err)
		return
	}
	a.audit(r, s, "fator.remover", s.Username, "")
	a.endOthers(r, s, s.Source, s.Username, true)
	http.Redirect(w, r, "/painel/autenticador?feito=removido", http.StatusSeeOther)
}

// factorResetAction: POST /painel/autenticador/zerar (source, usuario): o admin tira o de outra pessoa,
// que perdeu o celular e os códigos de reserva. O próprio, não: aí o caminho é o que pede o código.
func (a *api) factorResetAction(w http.ResponseWriter, r *http.Request, s panel.Session) {
	r.Body = http.MaxBytesReader(w, r.Body, maxLoginBody)
	source, user := r.PostFormValue("source"), r.PostFormValue("usuario")
	if source == s.Source && user == s.Username {
		factorBack(w, r, "Para o seu próprio, use o código do aplicativo ou um de reserva.")
		return
	}
	found, err := a.store.DeletePanelFactor(r.Context(), source, user)
	if err != nil {
		a.internalError(w, r, "remover o segundo fator", err)
		return
	}
	if !found {
		factorBack(w, r, "Essa conta não tem segundo fator; nada mudou.")
		return
	}
	a.logger.Warn("segundo fator removido por outro administrador", "conta", user, "origem", source, "username", s.Username, "request_id", RequestID(r.Context()))
	a.audit(r, s, "fator.zerar", user, "origem "+source)
	a.endOthers(r, s, source, user, false)
	http.Redirect(w, r, "/painel/autenticador?feito=zerado", http.StatusSeeOther)
}

const factorCodesTemplate = `<p>Guarde estes códigos num lugar seguro, fora do celular. Cada um entra <strong>uma vez</strong> no lugar do código do aplicativo, se você perder o celular. <strong>Eles não aparecem de novo.</strong></p><pre class="comando reserva">{{range .Codes}}{{.}}
{{end}}</pre>`

var secondStepTemplate = template.Must(template.New("codigo").Parse(`<!doctype html>
<html lang="pt-BR"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1">
<title>{{.Brand}} · confirmar</title>` + faviconLink + styleLink + `</head><body class="entrar">
<div class="entrar-marca">{{if .Logo}}<img src="{{.Logo}}" alt="">{{else}}<span class="escudo">` + shieldSVG + `</span>{{end}}<span>{{.Brand}}</span></div>
<main class="entrar"><div class="card">
{{if .Codes}}<h1>Segundo fator cadastrado</h1>` + factorCodesTemplate + `<p><a class="btn" href="{{.Next}}">Já guardei: abrir o painel</a></p>
{{else}}<h1>{{if .Setup}}Cadastre o segundo fator{{else}}Digite o código{{end}}</h1>
{{if .Error}}<p class="aviso erro" role="alert">{{.Error}}</p>{{end}}
{{if .Setup}}<p>Além da senha, sua conta pede um código do celular. Instale um aplicativo autenticador (Google, Microsoft ou FreeOTP) e leia o QR:</p>
<div class="totp-qr">{{.Setup.QR}}</div><p class="muted">Sem câmera? Digite a chave no aplicativo:<br><code>{{.Setup.Text}}</code></p>{{else}}<p class="muted">{{.Username}}, abra o aplicativo autenticador do celular.</p>{{end}}
<form method="post" action="/painel/entrar/codigo" autocomplete="off"><input type="hidden" name="bilhete" value="{{.Ticket}}">
<label>Código de 6 dígitos <input name="codigo" inputmode="{{if .Setup}}numeric{{else}}text{{end}}" autocomplete="one-time-code" maxlength="24" required autofocus></label>
{{if not .Setup}}<small>Perdeu o celular? Digite um dos códigos de reserva. Sem eles, peça a um administrador.</small>{{end}}
<button type="submit">Entrar</button></form><p class="ou"><a href="/painel/entrar">Entrar com outra conta</a></p>{{end}}
</div></main></body></html>
`))

func init() {
	template.Must(pages.New("segundo-fator").Parse(`{{template "topo" .}}
<h1>Segundo fator</h1>
<p class="muted">Com ele, quem descobre a sua senha ainda não entra: o login pede também o código do aplicativo autenticador do seu celular.</p>
{{if .OIDC}}<div class="vazio"><strong>Você entra pelo RHBK.</strong>O segundo fator é o de lá.</div>
{{else}}{{if .Codes}}<div class="card"><div class="card-cab"><h2>Códigos de reserva</h2></div>` + factorCodesTemplate + `</div>{{end}}
<div class="card"><div class="card-cab"><h2>Minha conta</h2><span class="muted">{{.Session.Username}}</span></div>
{{if .Setup}}{{if .Setup.Error}}<p class="aviso erro" role="alert">{{.Setup.Error}}</p>{{end}}
<p>Leia o QR com o aplicativo (Google Authenticator, Microsoft Authenticator, FreeOTP) e digite o código que ele mostrar:</p>
<div class="totp-qr">{{.Setup.QR}}</div><p class="muted">Sem câmera? Digite a chave: <code>{{.Setup.Text}}</code></p>
<form class="acao" method="post" action="/painel/autenticador/confirmar" autocomplete="off"><input type="hidden" name="bilhete" value="{{.Setup.Sealed}}"><input name="codigo" inputmode="numeric" autocomplete="one-time-code" maxlength="10" required placeholder="000000" aria-label="código do aplicativo"><button type="submit">Confirmar</button></form>
{{else if .Has}}<p><span class="nivel-pill ok">ligado</span> desde {{.Since}} · {{.Left}} código(s) de reserva.{{if lt .Left 3}} <span class="nivel-atencao">Gere outros.</span>{{end}}</p>
<p class="muted">Cada mudança pede o código do aplicativo (ou um de reserva).</p>
<form class="acao" method="post" action="/painel/autenticador/novo" autocomplete="off"><input name="codigo" autocomplete="one-time-code" maxlength="24" required placeholder="código" aria-label="código do aplicativo ou de reserva"><button class="sec" type="submit">Trocar de celular ou de aplicativo</button><button class="sec" type="submit" formaction="/painel/autenticador/reserva">Gerar códigos de reserva novos</button>{{if not .Required}}<button class="perigo" type="submit" formaction="/painel/autenticador/remover">Desligar</button>{{end}}</form>
{{else if not .KeyOn}}<p class="aviso atencao">O servidor não guarda o segredo do autenticador ainda: {{.KeyProblem}}</p>
{{else}}<p><span class="nivel-pill atencao">desligado</span>{{if .Required}} É exigido do seu perfil: o próximo login vai pedir o cadastro.{{end}}</p><form class="acao" method="post" action="/painel/autenticador/novo"><button type="submit">Cadastrar</button></form>{{end}}</div>{{end}}
{{if .Admin}}<div class="card" id="contas"><div class="card-cab"><h2>Quem já tem <span class="muted">({{len .Rows}})</span></h2><span class="muted">{{if eq .Policy "todos"}}exigido de todos{{else if eq .Policy "admin"}}exigido dos administradores{{else}}opcional{{end}} · <a href="/painel/configuracao?aba=parametros">mudar em Parâmetros › Acesso</a></span></div>
{{if .Rows}}<div class="tabela"><table><thead><tr><th>Conta</th><th>Desde</th><th>Último uso</th><th></th></tr></thead><tbody>{{range .Rows}}<tr><td>{{.Username}} <small class="muted">{{.SourceLabel}}</small></td><td class="nowrap">{{.Since}}</td><td class="nowrap">{{.Used}}</td><td>{{if not (and (eq .Username $.Session.Username) (eq .Source $.Session.Source))}}<form class="inline" method="post" action="/painel/autenticador/zerar"><input type="hidden" name="source" value="{{.Source}}"><input type="hidden" name="usuario" value="{{.Username}}"><button class="perigo" type="submit" title="A pessoa perdeu o celular e os códigos de reserva">Remover</button></form>{{end}}</td></tr>{{end}}</tbody></table></div><p class="muted">Remova só depois de confirmar quem é a pessoa: quem pede pode ser quem roubou a senha.</p>
{{else}}<p class="muted">Ninguém cadastrou ainda.</p>{{end}}</div>{{end}}
{{template "fim" .}}`))
}
