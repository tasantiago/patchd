// Package telegram fala com a Bot API do Telegram (docs/telegram.md): os alertas no canal da
// equipe e o robô de aprovação. Só saída: o servidor busca as mensagens (getUpdates, long
// polling) e não abre porta para a internet.
//
// O token do robô é segredo e vai no caminho da URL (https://api.telegram.org/bot<token>/...):
// ele nunca aparece num erro, num log nem no painel. Os erros do net/http trazem a URL; aqui
// eles são refeitos sem ela.
package telegram

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

// apiHost: o endereço da Bot API.
const apiHost = "api.telegram.org"

// MaxText: o tamanho de uma mensagem (o Telegram aceita 4.096 caracteres; a folga cobre a
// contagem dele em UTF-16).
const MaxText = 4000

// maxResponse: o maior corpo de resposta lido (um getUpdates com 100 mensagens cabe folgado).
const maxResponse = 4 << 20

// channelName: o @nome público de um canal.
var channelName = regexp.MustCompile(`^@[A-Za-z][A-Za-z0-9_]{4,31}$`)

// tokenPattern: <id numérico do robô>:<35 caracteres>, como o BotFather entrega.
var tokenPattern = regexp.MustCompile(`^[0-9]{5,15}:[A-Za-z0-9_-]{30,60}$`)

// ValidToken diz se o texto tem o formato de um token de robô.
func ValidToken(token string) bool { return tokenPattern.MatchString(token) }

// Options: o cliente HTTP e, só nos testes, outro endereço (https em loopback).
type Options struct {
	HTTP    *http.Client
	BaseURL string // vazio: api.telegram.org
}

// Client fala com um robô.
type Client struct {
	token string
	base  *url.URL
	http  *http.Client
}

// New monta o cliente do robô do token.
func New(token string, o Options) (*Client, error) {
	token = strings.TrimSpace(token)
	if !ValidToken(token) {
		return nil, errors.New("token do robô do Telegram ausente ou fora do formato (<número>:<código>, como o BotFather entrega)")
	}
	base := &url.URL{Scheme: "https", Host: apiHost}
	if o.BaseURL != "" {
		u, err := url.Parse(o.BaseURL)
		if err != nil || u.Scheme != "https" || (u.Hostname() != "127.0.0.1" && u.Hostname() != "localhost") {
			return nil, errors.New("endereço alternativo do Telegram só para testes (https em loopback)")
		}
		base = u
	}
	hc := o.HTTP
	if hc == nil {
		hc = &http.Client{Timeout: 90 * time.Second}
	}
	cp := *hc
	// Sem seguir redirecionamento: o token está no caminho e iria junto para outro lugar.
	cp.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	return &Client{token: token, base: base, http: &cp}, nil
}

// APIError: o Telegram respondeu com erro.
type APIError struct {
	Method      string
	Code        int
	Description string
	RetryAfter  int // segundos (429)
}

func (e *APIError) Error() string {
	s := fmt.Sprintf("telegram %s: %d %s", e.Method, e.Code, e.Description)
	if e.RetryAfter > 0 {
		s += fmt.Sprintf(" (tentar de novo em %d s)", e.RetryAfter)
	}
	return s
}

// User: quem mandou.
type User struct {
	ID        int64  `json:"id"`
	IsBot     bool   `json:"is_bot"`
	FirstName string `json:"first_name"`
	Username  string `json:"username"`
}

// Chat: a conversa (private, group, supergroup, channel).
type Chat struct {
	ID       int64  `json:"id"`
	Type     string `json:"type"`
	Username string `json:"username,omitempty"` // só no público
}

// Message: uma mensagem.
type Message struct {
	MessageID int64  `json:"message_id"`
	From      *User  `json:"from"`
	Chat      Chat   `json:"chat"`
	Date      int64  `json:"date"`
	Text      string `json:"text"`
}

// CallbackQuery: o toque num botão.
type CallbackQuery struct {
	ID      string   `json:"id"`
	From    User     `json:"from"`
	Message *Message `json:"message"`
	Data    string   `json:"data"`
}

// Update: uma novidade do getUpdates.
type Update struct {
	UpdateID      int64          `json:"update_id"`
	Message       *Message       `json:"message"`
	CallbackQuery *CallbackQuery `json:"callback_query"`
}

// Button: um botão embaixo da mensagem. Data chega de volta no CallbackQuery (até 64 bytes).
type Button struct {
	Text string `json:"text"`
	Data string `json:"callback_data"`
}

// Keyboard: as linhas de botões.
type Keyboard [][]Button

// MaxButtonData: o limite do Telegram para o dado do botão.
const MaxButtonData = 64

// Clip corta o texto em MaxText caracteres, sem partir um caractere, com "…" no fim.
func Clip(s string) string { return ClipTo(s, MaxText) }

// ClipTo corta em n caracteres (n >= 1), como o Clip.
func ClipTo(s string, n int) string {
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	r := []rune(s)
	return string(r[:n-1]) + "…"
}

// call faz o pedido e lê o resultado em out (nil: ignora).
func (c *Client) call(ctx context.Context, method string, params any, out any) error {
	body, err := json.Marshal(params)
	if err != nil {
		return err
	}
	u := *c.base
	u.Path = strings.TrimRight(u.Path, "/") + "/bot" + c.token + "/" + method
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, u.String(), bytes.NewReader(body))
	if err != nil {
		return fmt.Errorf("telegram %s: pedido inválido", method)
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.http.Do(req)
	if err != nil {
		return c.scrub(method, err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxResponse+1))
	if err != nil {
		return c.scrub(method, err)
	}
	if len(raw) > maxResponse {
		return fmt.Errorf("telegram %s: resposta grande demais", method)
	}
	var r struct {
		OK          bool            `json:"ok"`
		Result      json.RawMessage `json:"result"`
		ErrorCode   int             `json:"error_code"`
		Description string          `json:"description"`
		Parameters  struct {
			RetryAfter int `json:"retry_after"`
		} `json:"parameters"`
	}
	if err := json.Unmarshal(raw, &r); err != nil {
		return fmt.Errorf("telegram %s: resposta ilegível (HTTP %d)", method, resp.StatusCode)
	}
	if !r.OK {
		code := r.ErrorCode
		if code == 0 {
			code = resp.StatusCode
		}
		return &APIError{Method: method, Code: code, Description: c.redact(r.Description), RetryAfter: r.Parameters.RetryAfter}
	}
	if out != nil {
		if err := json.Unmarshal(r.Result, out); err != nil {
			return fmt.Errorf("telegram %s: resultado ilegível", method)
		}
	}
	return nil
}

// scrub refaz o erro do net/http sem a URL (que tem o token).
func (c *Client) scrub(method string, err error) error {
	var ue *url.Error
	if errors.As(err, &ue) {
		err = ue.Err
	}
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return fmt.Errorf("telegram %s: %w", method, err)
	}
	return fmt.Errorf("telegram %s: %s", method, c.redact(err.Error()))
}

// redact tira o token de um texto (por garantia: nenhum erro conhecido o repete).
func (c *Client) redact(s string) string { return strings.ReplaceAll(s, c.token, "<token>") }

// GetMe: o próprio robô (confere o token).
func (c *Client) GetMe(ctx context.Context) (User, error) {
	var u User
	err := c.call(ctx, "getMe", struct{}{}, &u)
	return u, err
}

// GetChat lê um chat. Com Username, ele é público: qualquer pessoa do Telegram o encontra e lê.
func (c *Client) GetChat(ctx context.Context, chat string) (Chat, error) {
	var out Chat
	err := c.call(ctx, "getChat", map[string]any{"chat_id": chat}, &out)
	return out, err
}

// GetUpdates espera novidades a partir de offset por até wait (long polling).
func (c *Client) GetUpdates(ctx context.Context, offset int64, wait time.Duration) ([]Update, error) {
	var out []Update
	err := c.call(ctx, "getUpdates", map[string]any{
		"offset":          offset,
		"timeout":         int(wait / time.Second),
		"allowed_updates": []string{"message", "callback_query"},
	}, &out)
	return out, err
}

// SendMessage manda a mensagem (HTML do Telegram: o que veio de fora já escapado, pelo Fmt ou
// pelo Plain) para o chat (o ID numérico ou o @nome do canal). Se o Telegram recusar a
// marcação, manda o mesmo texto sem formatação.
func (c *Client) SendMessage(ctx context.Context, chat string, text HTML, kb Keyboard) (Message, error) {
	return c.SendMessageQuiet(ctx, chat, text, kb, false)
}

// SendMessageQuiet: com quiet, a mensagem chega sem som (o horário de silêncio do canal).
func (c *Client) SendMessageQuiet(ctx context.Context, chat string, text HTML, kb Keyboard, quiet bool) (Message, error) {
	p := map[string]any{"chat_id": chat, "text": string(ClipHTML(text)), "parse_mode": "HTML", "disable_web_page_preview": true}
	if kb != nil {
		p["reply_markup"] = map[string]any{"inline_keyboard": kb}
	}
	if quiet {
		p["disable_notification"] = true
	}
	var m Message
	err := c.call(ctx, "sendMessage", p, &m)
	if entityError(err) {
		p["text"] = Clip(StripHTML(text))
		delete(p, "parse_mode")
		err = c.call(ctx, "sendMessage", p, &m)
	}
	return m, err
}

// EditMessageText troca o texto (e os botões; nil tira os botões) de uma mensagem do robô.
func (c *Client) EditMessageText(ctx context.Context, chatID, messageID int64, text HTML, kb Keyboard) error {
	p := map[string]any{"chat_id": chatID, "message_id": messageID, "text": string(ClipHTML(text)), "parse_mode": "HTML", "disable_web_page_preview": true}
	if kb != nil {
		p["reply_markup"] = map[string]any{"inline_keyboard": kb}
	}
	err := c.call(ctx, "editMessageText", p, nil)
	if entityError(err) {
		p["text"] = Clip(StripHTML(text))
		delete(p, "parse_mode")
		err = c.call(ctx, "editMessageText", p, nil)
	}
	return err
}

// entityError: o Telegram recusou a marcação ("can't parse entities").
func entityError(err error) bool {
	var ae *APIError
	return errors.As(err, &ae) && ae.Code == 400 && strings.Contains(strings.ToLower(ae.Description), "entit")
}

// AnswerCallback responde ao toque no botão (o aviso rápido no alto da tela).
func (c *Client) AnswerCallback(ctx context.Context, id, text string) error {
	return c.call(ctx, "answerCallbackQuery", map[string]any{"callback_query_id": id, "text": text}, nil)
}

// DeleteMessage apaga uma mensagem (no privado, o robô apaga também as da pessoa: o PIN não
// fica no histórico).
func (c *Client) DeleteMessage(ctx context.Context, chatID, messageID int64) error {
	return c.call(ctx, "deleteMessage", map[string]any{"chat_id": chatID, "message_id": messageID}, nil)
}

// Command é uma linha do menu de comandos do robô.
type Command struct {
	Command     string `json:"command"`
	Description string `json:"description"`
}

// SetMyCommands põe o menu de comandos, só nas conversas privadas.
func (c *Client) SetMyCommands(ctx context.Context, l []Command) error {
	return c.call(ctx, "setMyCommands", map[string]any{"commands": l, "scope": map[string]string{"type": "all_private_chats"}}, nil)
}

// ChatTarget valida o destino do canal: o ID numérico (-100…) ou o @nome público.
func ChatTarget(s string) (string, error) {
	s = strings.TrimSpace(s)
	if strings.HasPrefix(s, "@") {
		if channelName.MatchString(s) {
			return s, nil
		}
		return "", fmt.Errorf("canal %q: o @nome tem de 5 a 32 letras, números ou _", s)
	}
	if n, err := strconv.ParseInt(s, 10, 64); err == nil && n != 0 {
		return s, nil
	}
	return "", fmt.Errorf("canal %q: use o ID numérico (ex.: -1001234567890) ou o @nome do canal", s)
}
