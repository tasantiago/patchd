package api

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"html/template"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/tasantiago/patchd/internal/machinebox"
	"github.com/tasantiago/patchd/internal/panel"
	"github.com/tasantiago/patchd/internal/qr"
	"github.com/tasantiago/patchd/internal/store"
	"github.com/tasantiago/patchd/internal/telegram"
	"github.com/tasantiago/patchd/internal/totp"
)

// Configuração › Telegram (docs/telegram.md): cada admin cadastra o autenticador (TOTP: Google
// Authenticator e afins, pelo QR) e vincula a própria conta do Telegram ao painel com um código
// de uso único. O robô só atende quem está vinculado, só na conversa privada, e pede o código
// do autenticador a cada aprovação. O segredo fica selado com a chave mestra das integrações.

// TelegramBot: o que o robô usa do servidor (cmd/server/telegram.go). Client devolve nil
// quando não há token; Chat, o canal dos alertas (vazio: sem canal).
type TelegramBot interface {
	Client() *telegram.Client
	Chat() string
}

// WithTelegram liga a aba Telegram e o robô de aprovação ao cliente do servidor. key é a chave
// mestra das integrações (a do Vision One e do Apple Business), que sela o segredo do
// autenticador; sem ela, keyProblem diz por quê. serve recebe o laço do robô (quem chama o roda
// sob a trava do banco, um servidor por vez); nil: só a aba.
func WithTelegram(b TelegramBot, key []byte, keyProblem string, serve func(run func(context.Context) error)) Option {
	return func(a *api) {
		a.tg, a.tgServe, a.tgKey, a.tgKeyProblem = b, serve, append([]byte(nil), key...), keyProblem
	}
}

const (
	telegramCodeTTL  = 10 * time.Minute    // o código de vínculo vale por 10 minutos, uma vez
	telegramLinkTTL  = 90 * 24 * time.Hour // depois disso o robô pede um vínculo novo
	telegramSetupTTL = 10 * time.Minute    // o QR mostrado espera a confirmação por 10 minutos
	telegramCodeLen  = 10
	telegramCodeAlfa = "ABCDEFGHJKLMNPQRSTUVWXYZ23456789" // sem 0/O nem 1/I: lido em voz alta e digitado no celular
	// Os rótulos das caixas (internal/machinebox): o segredo guardado e o do cadastro em andamento.
	totpPurpose      = "telegram-totp"
	totpSetupPurpose = "telegram-totp-setup"
)

type telegramRow struct {
	Source, Username, Telegram, LinkedAt, Expires, LockedUntil, TOTPAt string
	Blocked, BlockedAt                                                 string // a conta sem valer no AD (accounts.go)
	Linked, Expired, HasTOTP, Pending, Mine                            bool
}

// totpSetupView: o cadastro em andamento (só na resposta do POST).
type totpSetupView struct {
	QR      template.HTML // o SVG montado aqui (internal/qr), sem nada de fora
	Text    string        // a chave para digitar, se o celular não ler o QR
	Sealed  string        // o segredo selado, de volta na confirmação
	Account string
	Error   string
}

type telegramView struct {
	BotOn, ChatOn      bool
	KeyOn              bool
	KeyProblem         string
	Mine               telegramRow
	Rows               []telegramRow
	Code               string // o código recém-gerado: só na resposta do POST, nunca numa URL
	Setup              *totpSetupView
	CodeMinutes        int
	LinkDays           int
	Linked, NeedRelink int
	NBlocked           int
	Channel            *telegramChannelView // o canal dos avisos (nil: sem canal)
}

// telegramChannelView: o canal dos avisos, o que vai para ele e se ele recebe.
type telegramChannelView struct {
	Target, Kinds, Digest string
	OKAt, ErrAt, Err      string // a última entrega e a última falha (desde que o servidor subiu)
	Hint                  string // o que fazer com a falha
	Failing               bool   // a última tentativa falhou
	Public                bool   // qualquer pessoa do Telegram o lê
}

// telegramCodeHash: o que o banco guarda do código (maiúsculas, sem espaços).
func telegramCodeHash(code string) string {
	sum := sha256.Sum256([]byte(strings.ToUpper(strings.TrimSpace(code))))
	return hex.EncodeToString(sum[:])
}

// newTelegramCode sorteia o código de vínculo.
func newTelegramCode() string {
	b := make([]byte, telegramCodeLen)
	_, _ = rand.Read(b) // nunca falha (crypto/rand, Go 1.24+)
	for i := range b {
		b[i] = telegramCodeAlfa[b[i]%32] // 32 letras: 256 é múltiplo, sem viés
	}
	return string(b)
}

// telegramLinkValid: o vínculo existe e está dentro do prazo.
func telegramLinkValid(l store.TelegramLink, now time.Time) bool {
	return l.TelegramID != 0 && l.LinkedAt != nil && now.Before(l.LinkedAt.Add(telegramLinkTTL))
}

// totpAccount: a conta dentro da caixa (o segredo só abre para a linha dela).
func totpAccount(source, username string) []byte { return []byte(source + "\x00" + username + "\x00") }

// sealTOTP fecha o segredo para guardar no banco, preso à conta.
func (a *api) sealTOTP(source, username string, secret []byte) ([]byte, error) {
	pub, err := machinebox.Public(a.tgKey)
	if err != nil {
		return nil, err
	}
	return machinebox.Seal(pub, totpPurpose, append(totpAccount(source, username), secret...))
}

// openTOTP abre o segredo guardado da conta.
func (a *api) openTOTP(l store.TelegramLink) ([]byte, error) {
	if len(a.tgKey) == 0 {
		return nil, errors.New("sem a chave mestra das integrações")
	}
	plain, err := machinebox.Open(a.tgKey, totpPurpose, l.TOTPSecret)
	if err != nil {
		return nil, err
	}
	pre := totpAccount(l.Source, l.Username)
	if !bytes.HasPrefix(plain, pre) || len(plain)-len(pre) != totp.SecretLen {
		return nil, errors.New("o segredo do autenticador é de outra conta")
	}
	return plain[len(pre):], nil
}

// sealSetup: o cadastro em andamento vai e volta no formulário, selado (a hora, a conta, o
// segredo): nada fica no banco antes da confirmação.
func (a *api) sealSetup(source, username string, secret []byte, at time.Time) (string, error) {
	pub, err := machinebox.Public(a.tgKey)
	if err != nil {
		return "", err
	}
	var ts [8]byte
	binary.BigEndian.PutUint64(ts[:], uint64(at.Unix())) // #nosec G115 -- instante depois de 1970
	b, err := machinebox.Seal(pub, totpSetupPurpose, append(append(ts[:], totpAccount(source, username)...), secret...))
	return base64.RawURLEncoding.EncodeToString(b), err
}

func (a *api) openSetup(source, username, sealed string, now time.Time) ([]byte, bool) {
	b, err := base64.RawURLEncoding.DecodeString(sealed)
	if err != nil || len(a.tgKey) == 0 {
		return nil, false
	}
	plain, err := machinebox.Open(a.tgKey, totpSetupPurpose, b)
	pre := totpAccount(source, username)
	if err != nil || len(plain) != 8+len(pre)+totp.SecretLen || !bytes.Equal(plain[8:8+len(pre)], pre) {
		return nil, false
	}
	at := time.Unix(int64(binary.BigEndian.Uint64(plain[:8])), 0) // #nosec G115 -- o que sealSetup gravou
	if now.Sub(at) > telegramSetupTTL || at.After(now.Add(time.Minute)) {
		return nil, false
	}
	return plain[8+len(pre):], true
}

func (a *api) telegramOn() bool { return a.tg != nil && a.tg.Client() != nil }

// telegramTab monta a aba.
func (a *api) telegramTab(r *http.Request, s panel.Session, v *settingsView) error {
	links, err := a.store.TelegramLinks(r.Context())
	if err != nil {
		return err
	}
	now := a.now()
	tv := &telegramView{BotOn: a.telegramOn(), KeyOn: len(a.tgKey) > 0, KeyProblem: a.tgKeyProblem,
		CodeMinutes: int(telegramCodeTTL / time.Minute), LinkDays: int(telegramLinkTTL / (24 * time.Hour))}
	tv.ChatOn = tv.BotOn && a.tg.Chat() != ""
	if tv.ChatOn {
		tv.Channel = a.telegramChannelView()
	}
	tv.Mine = telegramRow{Source: s.Source, Username: s.Username, Mine: true}
	for _, l := range links {
		row := telegramRow{Source: l.Source, Username: l.Username, Telegram: l.TelegramName, HasTOTP: l.HasTOTP,
			Linked: l.TelegramID != 0, Mine: l.Source == s.Source && l.Username == s.Username}
		if row.Telegram == "" && row.Linked {
			row.Telegram = "(sem nome)"
		}
		if l.LinkedAt != nil {
			row.LinkedAt = a.stamp(*l.LinkedAt)
			row.Expires = a.stamp(l.LinkedAt.Add(telegramLinkTTL))
			row.Expired = !telegramLinkValid(l, now)
		}
		if l.TOTPAt != nil {
			row.TOTPAt = a.stamp(*l.TOTPAt)
		}
		if row.Blocked = l.Blocked; l.BlockedAt != nil {
			row.BlockedAt = a.stamp(*l.BlockedAt)
		}
		row.Pending = !row.Linked && l.CodeExpires != nil && now.Before(*l.CodeExpires)
		if l.LockedUntil != nil && now.Before(*l.LockedUntil) {
			row.LockedUntil = a.stamp(*l.LockedUntil)
		}
		switch {
		case row.Blocked != "":
			tv.NBlocked++
		case row.Linked && row.Expired:
			tv.NeedRelink++
		case row.Linked:
			tv.Linked++
		}
		if row.Mine {
			tv.Mine = row
		}
		tv.Rows = append(tv.Rows, row)
	}
	v.Telegram = tv
	return nil
}

func telegramFlash(q url.Values, v *settingsView) {
	switch q.Get("telegram") {
	case "autenticador":
		v.Flash = "Autenticador cadastrado. O robô pede o código dele a cada aprovação; as tentativas erradas foram zeradas."
	case "canal-ok":
		v.Flash = "Mensagem de teste publicada no canal. Se ela não aparece lá, confira se o canal é o certo (Configuração › Parâmetros › Telegram)."
	case "desvinculado":
		v.Flash = "Vínculo de " + q.Get("de") + " desfeito: o robô deixa de atender esse Telegram na hora."
	}
	if msg, ok := map[string]string{
		"sem-autenticador": "Cadastre o autenticador antes de gerar o código: o robô pede o código dele a cada aprovação.",
		"sem-chave":        "Sem a chave mestra das integrações (PATCHD_INTEGRATIONS_KEY_FILE) o servidor não guarda o segredo do autenticador.",
		"cadastro-vencido": "O QR passou de 10 minutos (ou não é desta conta): comece o cadastro de novo.",
		"sem-robo":         "O robô está desligado: configure PATCHD_TELEGRAM_TOKEN (ou PATCHD_TELEGRAM_TOKEN_FILE) no servidor.",
		"inexistente":      "Esse vínculo não existe; nada mudou.",
		"sem-canal":        "Sem canal dos avisos: informe-o em Configuração › Parâmetros › Telegram.",
		"canal-falhou":     "O canal recusou a mensagem de teste. Veja o motivo e o que fazer no quadro Canal dos avisos.",
		"desvincular":      "Informe a conta a desvincular.",
		"n1-desligado":     "O robô ainda não atende o perfil atendimento. Um administrador liga em Configuração › Parâmetros › Telegram.",
	}[q.Get("telegram-erro")]; ok {
		v.Error = msg
	}
}

// telegramBack: a página do vínculo de cada perfil.
func telegramBack(s panel.Session, q string) string {
	if s.Role != panel.RoleAdmin {
		return "/painel/telegram?" + q
	}
	return "/painel/configuracao?aba=telegram&" + q
}

// renderTelegram: a aba Telegram com o que a ação mostra (o código ou o cadastro).
func (a *api) renderTelegram(w http.ResponseWriter, r *http.Request, s panel.Session, status int, edit func(*telegramView)) {
	if s.Role != panel.RoleAdmin {
		a.renderMyTelegram(w, r, s, status, edit)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	v := settingsView{pageBase: a.baseFor(r.Context(), s, "Configuração", "configuracao"), Tab: "telegram"}
	v.Sub, v.HealthOn = v.Tab, a.health != nil
	if err := a.telegramTab(r, s, &v); err != nil {
		a.internalError(w, r, "montar a aba Telegram", err)
		return
	}
	edit(v.Telegram)
	a.render(w, r, status, "configuracao", v)
}

// totpSetup monta o QR e a chave do cadastro.
func (a *api) totpSetup(s panel.Session, secret []byte, sealed string) (*totpSetupView, error) {
	brand := a.brand
	if brand == "" {
		brand = "patchd"
	}
	code, err := qr.Encode([]byte(totp.URI(secret, brand, s.Username)))
	if err != nil {
		return nil, err
	}
	// #nosec G203 -- o SVG é montado por internal/qr só com números; o título é fixo
	return &totpSetupView{QR: template.HTML(code.SVG("QR do autenticador")), Text: totp.Text(secret), Sealed: sealed, Account: brand + ": " + s.Username}, nil
}

// telegramTOTPNewAction começa o cadastro do autenticador: sorteia o segredo e mostra o QR
// (na resposta, sem cache; nada é gravado até a confirmação com um código certo).
func (a *api) telegramTOTPNewAction(w http.ResponseWriter, r *http.Request, s panel.Session) {
	if !a.telegramGate(w, r, s) {
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	if len(a.tgKey) == 0 {
		http.Redirect(w, r, telegramBack(s, "telegram-erro=sem-chave"), http.StatusSeeOther)
		return
	}
	secret := totp.NewSecret()
	sealed, err := a.sealSetup(s.Source, s.Username, secret, a.now())
	if err != nil {
		a.internalError(w, r, "selar o segredo do autenticador", err)
		return
	}
	setup, err := a.totpSetup(s, secret, sealed)
	if err != nil {
		a.internalError(w, r, "montar o QR do autenticador", err)
		return
	}
	a.renderTelegram(w, r, s, http.StatusOK, func(tv *telegramView) { tv.Setup = setup })
}

// telegramTOTPAction confirma o cadastro com o código que o autenticador mostra e grava o
// segredo selado. Código errado: o mesmo QR de novo, com o aviso.
func (a *api) telegramTOTPAction(w http.ResponseWriter, r *http.Request, s panel.Session) {
	if !a.telegramGate(w, r, s) {
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	r.Body = http.MaxBytesReader(w, r.Body, 4096)
	if len(a.tgKey) == 0 {
		http.Redirect(w, r, telegramBack(s, "telegram-erro=sem-chave"), http.StatusSeeOther)
		return
	}
	now := a.now()
	sealed := r.PostFormValue("selado")
	secret, ok := a.openSetup(s.Source, s.Username, sealed, now)
	if !ok {
		http.Redirect(w, r, telegramBack(s, "telegram-erro=cadastro-vencido"), http.StatusSeeOther)
		return
	}
	step, ok := totp.Verify(secret, r.PostFormValue("codigo"), now)
	if !ok {
		setup, err := a.totpSetup(s, secret, sealed)
		if err != nil {
			a.internalError(w, r, "montar o QR do autenticador", err)
			return
		}
		setup.Error = "O código não confere. Confira a hora do celular (automática) e digite o código que aparece agora."
		a.renderTelegram(w, r, s, http.StatusUnprocessableEntity, func(tv *telegramView) { tv.Setup = setup })
		return
	}
	box, err := a.sealTOTP(s.Source, s.Username, secret)
	if err != nil {
		a.internalError(w, r, "selar o segredo do autenticador", err)
		return
	}
	if err := a.store.SetTelegramTOTP(r.Context(), s.Source, s.Username, box, step, now); err != nil {
		a.internalError(w, r, "gravar o autenticador do Telegram", err)
		return
	}
	if err := a.store.SetTelegramRole(r.Context(), s.Source, s.Username, s.Role); err != nil {
		a.internalError(w, r, "gravar o perfil do vínculo do Telegram", err)
		return
	}
	a.logger.Info("autenticador do Telegram cadastrado", "username", s.Username, "source", s.Source, "request_id", RequestID(r.Context()))
	a.audit(r, s, "telegram.autenticador", s.Username, "")
	http.Redirect(w, r, telegramBack(s, "telegram=autenticador"), http.StatusSeeOther)
}

// telegramCodeAction gera o código de vínculo e mostra na própria resposta (nunca na URL,
// que vai para o histórico do navegador e para os logs de acesso).
func (a *api) telegramCodeAction(w http.ResponseWriter, r *http.Request, s panel.Session) {
	if !a.telegramGate(w, r, s) {
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	if !a.telegramOn() {
		http.Redirect(w, r, telegramBack(s, "telegram-erro=sem-robo"), http.StatusSeeOther)
		return
	}
	links, err := a.store.TelegramLinks(r.Context())
	if err != nil {
		a.internalError(w, r, "ler os vínculos do Telegram", err)
		return
	}
	has := false
	for _, l := range links {
		if l.Source == s.Source && l.Username == s.Username {
			has = l.HasTOTP
		}
	}
	if !has {
		http.Redirect(w, r, telegramBack(s, "telegram-erro=sem-autenticador"), http.StatusSeeOther)
		return
	}
	// Antes do código: sem o perfil certo gravado, o vínculo não pode nascer.
	if err := a.store.SetTelegramRole(r.Context(), s.Source, s.Username, s.Role); err != nil {
		a.internalError(w, r, "gravar o perfil do vínculo do Telegram", err)
		return
	}
	code, now := newTelegramCode(), a.now()
	if err := a.store.NewTelegramCode(r.Context(), s.Source, s.Username, telegramCodeHash(code), now.Add(telegramCodeTTL), now); err != nil {
		a.internalError(w, r, "gravar o código do Telegram", err)
		return
	}
	a.logger.Info("código de vínculo do Telegram gerado", "username", s.Username, "source", s.Source, "request_id", RequestID(r.Context()))
	a.audit(r, s, "telegram.codigo", s.Username, "")
	a.renderTelegram(w, r, s, http.StatusOK, func(tv *telegramView) { tv.Code = code })
}

// telegramUnlinkAction desfaz um vínculo: o próprio ou, para o admin, o de qualquer conta.
func (a *api) telegramUnlinkAction(w http.ResponseWriter, r *http.Request, s panel.Session) {
	if !a.telegramGate(w, r, s) {
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 4096)
	source, user := r.PostFormValue("source"), r.PostFormValue("usuario")
	if source == "" || user == "" {
		http.Redirect(w, r, telegramBack(s, "telegram-erro=desvincular"), http.StatusSeeOther)
		return
	}
	if s.Role != panel.RoleAdmin && (source != s.Source || user != s.Username) {
		a.audit(r, s, "acesso.negado", user, "desvincular o Telegram de outra conta")
		http.Error(w, "só um administrador desfaz o vínculo de outra conta", http.StatusForbidden)
		return
	}
	found, err := a.store.DeleteTelegramLink(r.Context(), source, user)
	if err != nil {
		a.internalError(w, r, "desfazer o vínculo do Telegram", err)
		return
	}
	if !found {
		http.Redirect(w, r, telegramBack(s, "telegram-erro=inexistente"), http.StatusSeeOther)
		return
	}
	a.logger.Warn("vínculo do Telegram desfeito", "linked_user", user, "linked_source", source, "username", s.Username,
		"request_id", RequestID(r.Context()))
	a.audit(r, s, "telegram.desvincular", user, "origem "+source)
	http.Redirect(w, r, telegramBack(s, url.Values{"telegram": {"desvinculado"}, "de": {user}}.Encode()), http.StatusSeeOther)
}

// telegramCSS: o cadastro do autenticador (o QR sempre em fundo branco, legível no tema escuro).
const telegramCSS = `
.totp-cadastro{display:flex;flex-wrap:wrap;gap:1.25rem;align-items:flex-start;margin:.5rem 0 1rem}
.totp-qr{flex:0 0 auto;padding:.5rem;background:#fff;border:1px solid var(--borda);border-radius:6px}
.totp-qr svg.qr{display:block;margin:0 auto;width:13.75rem;height:13.75rem;max-width:100%}
.totp-cadastro ol{margin:0 0 .75rem;padding-left:1.2rem}.totp-cadastro li{margin:.3rem 0}
.totp-chave{word-break:break-all;letter-spacing:.05em}
`
