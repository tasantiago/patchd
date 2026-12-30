package main

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/tasantiago/patchd/internal/alerts"
	"github.com/tasantiago/patchd/internal/api"
	"github.com/tasantiago/patchd/internal/config"
	"github.com/tasantiago/patchd/internal/store"
	"github.com/tasantiago/patchd/internal/telegram"
)

// O Telegram (docs/telegram.md): os avisos no canal da equipe e o robô de aprovação. O token
// do robô fica só no ambiente (PATCHD_TELEGRAM_TOKEN ou PATCHD_TELEGRAM_TOKEN_FILE), como a
// senha do SMTP; o canal e os avisos também vêm de Configuração › Parâmetros.

// telegramConfig lê a configuração. on=false: sem token (desligado).
func telegramConfig(look config.Lookup) (token, chat string, kinds []string, on bool, err error) {
	// O compose monta deploy/secrets/telegram_token sempre: vazio, o Telegram fica desligado.
	token, err = config.OptionalSecret(look, "PATCHD_TELEGRAM_TOKEN")
	if err != nil || token == "" {
		return "", "", nil, false, err
	}
	if !telegram.ValidToken(token) {
		return "", "", nil, true, errors.New("PATCHD_TELEGRAM_TOKEN: fora do formato do token do robô (<número>:<código>, como o BotFather entrega)")
	}
	if c, _ := look("PATCHD_TELEGRAM_CHAT"); strings.TrimSpace(c) != "" {
		if chat, err = telegram.ChatTarget(c); err != nil {
			return "", "", nil, true, fmt.Errorf("PATCHD_TELEGRAM_CHAT: %w", err)
		}
	}
	v, _ := look("PATCHD_TELEGRAM_EVENTS")
	if kinds, err = alerts.ParseKindsOr(v, alerts.TelegramDefaultKinds); err != nil {
		return "", "", nil, true, fmt.Errorf("PATCHD_TELEGRAM_EVENTS: %s", strings.TrimPrefix(err.Error(), "PATCHD_NOTIFY_EVENTS: "))
	}
	return token, chat, kinds, true, nil
}

// liveTelegram: o Telegram como vale agora (a tela por cima do .env). O cliente é remontado
// quando o token muda; o canal e os avisos são lidos a cada uso.
type liveTelegram struct {
	look config.Lookup

	mu     sync.Mutex
	key    string
	client *telegram.Client
	opts   telegram.Options // só nos testes (o Telegram de mentira)

	// O último envio ao canal (desde que o servidor subiu): o painel mostra se o canal recebe.
	stMu    sync.Mutex
	okAt    time.Time
	errAt   time.Time
	lastErr string
}

// NoteChannel guarda o resultado de um envio ao canal (nil: entregue).
func (l *liveTelegram) NoteChannel(err error, at time.Time) {
	l.stMu.Lock()
	defer l.stMu.Unlock()
	if err == nil {
		l.okAt = at
		return
	}
	l.errAt, l.lastErr = at, err.Error()
}

// ChannelStatus: a última entrega ao canal e a última falha (zero: nenhuma desde que o
// servidor subiu).
func (l *liveTelegram) ChannelStatus() (okAt, errAt time.Time, lastErr string) {
	l.stMu.Lock()
	defer l.stMu.Unlock()
	return l.okAt, l.errAt, l.lastErr
}

// Kinds: os avisos ligados para o canal.
func (l *liveTelegram) Kinds() []string {
	_, _, kinds, err := l.current()
	if err != nil {
		return nil
	}
	return kinds
}

func newLiveTelegram(look config.Lookup) *liveTelegram { return &liveTelegram{look: look} }

// current: o cliente (nil: desligado), o canal ("" sem canal: só o robô), os avisos e o erro.
func (l *liveTelegram) current() (*telegram.Client, string, []string, error) {
	token, chat, kinds, on, err := telegramConfig(l.look)
	if err != nil || !on {
		return nil, "", nil, err
	}
	sum := sha256.Sum256([]byte(token))
	key := fmt.Sprintf("%x", sum[:8])
	l.mu.Lock()
	defer l.mu.Unlock()
	if key != l.key || l.client == nil {
		c, err := telegram.New(token, l.opts)
		if err != nil {
			return nil, "", nil, err
		}
		l.key, l.client = key, c
	}
	return l.client, chat, kinds, nil
}

// Client: o cliente de agora (o robô de aprovação); nil desligado ou com erro.
func (l *liveTelegram) Client() *telegram.Client {
	c, _, _, err := l.current()
	if err != nil {
		return nil
	}
	return c
}

// Chat: o canal dos avisos ("" sem canal).
func (l *liveTelegram) Chat() string {
	_, chat, _, err := l.current()
	if err != nil {
		return ""
	}
	return chat
}

// channelSender entrega os avisos do Watcher ao canal configurado.
type channelSender struct {
	c    *telegram.Client
	chat string
	loc  *time.Location
	note func(error, time.Time) // o resultado, para o painel (nil: não guarda)
	hush bool                   // no horário de silêncio: a mensagem chega sem som
}

// SendUrgent toca mesmo no horário de silêncio (alerts.UrgentSender).
func (s channelSender) SendUrgent(ctx context.Context, subject, body string) error {
	s.hush = false
	return s.Send(ctx, subject, body)
}

func (s channelSender) Send(ctx context.Context, subject, body string) error {
	return s.sendText(ctx, telegram.Fmt("🔔 <b>patchd: %s</b>\n\n%s", strings.TrimPrefix(subject, "patchd: "), body), nil)
}

func (s channelSender) SendCard(ctx context.Context, card alerts.Card, publicURL string, urgent bool) error {
	if urgent {
		s.hush = false
	}
	var kb telegram.Keyboard
	if card.Campaign > 0 {
		kb = telegram.Keyboard{{api.TelegramCampaignButton(card.Campaign)}}
	}
	return s.sendText(ctx, formatAlert(card, publicURL, s.loc), kb)
}

func (s channelSender) sendText(ctx context.Context, text telegram.HTML, kb telegram.Keyboard) error {
	_, err := s.c.SendMessageQuiet(ctx, s.chat, text, kb, s.hush)
	if s.note != nil && ctx.Err() == nil {
		s.note(err, time.Now())
	}
	return err
}

// quiet indica se o horário informado no fuso do painel é de silêncio.
func (l *liveTelegram) quiet(now time.Time) bool {
	v, _ := l.look(api.TelegramQuietKey)
	r, err := api.ParseTelegramHours(v, false, true)
	if err != nil {
		return false
	}
	return r.Has(now)
}

func (l *liveTelegram) location() *time.Location {
	if tz, _ := l.look("PATCHD_TIMEZONE"); tz != "" {
		if x, err := time.LoadLocation(tz); err == nil {
			return x
		}
	}
	return time.Local
}

// channel: o canal dos avisos para o alertLoop (nil sem token ou sem canal). Os pedidos do
// autoatendimento saem pelo robô, com o botão de aprovar (internal/api, tgChannelAlerts): o
// aviso comum deles não vai, para não chegar duas vezes. O mesmo com quem aprovou o quê, os pedidos de ajuda, os sistemas, os registros recusados e o provisionamento.
func (l *liveTelegram) channel() (alerts.Sender, string, []string, error) {
	c, chat, kinds, err := l.current()
	kinds = slices.DeleteFunc(slices.Clone(kinds), func(k string) bool {
		return k == alerts.KindRequests || k == alerts.KindApprovals || k == alerts.KindHelp || k == alerts.KindSystems || k == alerts.KindEnroll || k == alerts.KindProvision
	})
	if err != nil || c == nil || chat == "" {
		return nil, "", kinds, err
	}
	loc := l.location()
	return channelSender{c: c, chat: chat, note: l.NoteChannel, loc: loc, hush: l.quiet(time.Now().In(loc))}, "canal " + chat, kinds, nil
}

// telegramBotLoop roda o robô de aprovação (internal/api/telegram_bot.go) sob a trava do banco:
// um servidor por vez lê o Telegram (dois getUpdates ao mesmo tempo levam 409 do Telegram).
// Sem token, confere a cada minuto; com erro, espera 30 s (ou o que o Telegram pedir).
func telegramBotLoop(ctx context.Context, logger *slog.Logger, lock campaignLocker, tg *liveTelegram, run func(context.Context) error) {
	last, holding := "", false
	for ctx.Err() == nil {
		wait := time.Minute
		if tg.Client() != nil {
			ok, err := lock.WithAdvisoryLock(ctx, store.LockTelegramBot, func(ctx context.Context) error {
				if !holding {
					logger.Info("robô do Telegram atendendo (este servidor lê as mensagens)")
					holding = true
				}
				return run(ctx)
			})
			switch {
			case ctx.Err() != nil:
				return
			case err != nil:
				if err.Error() != last {
					logger.Warn("robô do Telegram parou; tento de novo em instantes", "error", err)
				}
				last, wait = err.Error(), 30*time.Second
				if ae, isAPI := errors.AsType[*telegram.APIError](err); isAPI && ae.RetryAfter > 0 {
					wait = max(wait, time.Duration(ae.RetryAfter)*time.Second)
				}
			case ok:
				if last != "" {
					logger.Info("robô do Telegram voltou a funcionar")
					last = ""
				}
				wait = time.Second // o token mudou ou foi tirado: confere já
			default:
				holding = false // outro servidor está com o robô
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		}
	}
}

const telegramUsage = `uso: patchd-server telegram <comando>

O Telegram (docs/telegram.md). O token fica em PATCHD_TELEGRAM_TOKEN_FILE (no deploy,
deploy/secrets/telegram_token); o canal e os avisos, em Configuração › Preferências (por cima
do .env). Rode de dentro do contêiner, para testar a rede que o servidor usa:
  podman exec patchd-server /patchd-server telegram test

comandos:
  status   confere o token com o Telegram (mostra o nome do robô) e o canal, sem mandar nada
  test     o mesmo e uma mensagem de teste no canal dos avisos
`

// telegramCLIOptions: o Telegram do comando (os testes trocam pelo de mentira).
var telegramCLIOptions telegram.Options

// runTelegram: patchd-server telegram status|test.
func runTelegram(args []string, look config.Lookup, stdout, stderr io.Writer) int {
	if len(args) != 1 || (args[0] != "status" && args[0] != "test") {
		fmt.Fprint(stderr, telegramUsage)
		return exitConfig
	}
	look, done := screenFromDB(look)
	defer done()
	token, chat, kinds, on, err := telegramConfig(look)
	switch {
	case err != nil:
		fmt.Fprintf(stderr, "patchd-server: Telegram: %v\n", err)
		return exitConfig
	case !on:
		fmt.Fprintln(stdout, "Telegram desligado: o arquivo do token (deploy/secrets/telegram_token) está vazio ou PATCHD_TELEGRAM_TOKEN_FILE não chega ao servidor")
		if args[0] == "test" {
			return exitConfig
		}
		return exitOK
	}
	c, err := telegram.New(token, telegramCLIOptions)
	if err != nil {
		fmt.Fprintf(stderr, "patchd-server: Telegram: %v\n", err)
		return exitConfig
	}
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	me, err := c.GetMe(ctx)
	if err != nil {
		fmt.Fprintf(stderr, "patchd-server: o Telegram não respondeu: %v\n%s", err, telegramHint(err))
		return exitRuntime
	}
	fmt.Fprintf(stdout, "robô: @%s (%s): o token vale e o Telegram responde\n", me.Username, me.FirstName)
	if chat == "" {
		fmt.Fprintln(stdout, "canal dos avisos: nenhum (Configuração › Preferências › Telegram › Canal dos avisos)")
		if args[0] == "test" {
			fmt.Fprintln(stderr, "patchd-server: sem canal, não há onde mandar a mensagem de teste")
			return exitConfig
		}
		return exitOK
	}
	fmt.Fprintf(stdout, "canal dos avisos: %s · avisos: %s\n", chat, strings.Join(kinds, ", "))
	if args[0] == "status" {
		return exitOK
	}
	text := telegram.Fmt("🔔 <b>patchd: mensagem de teste</b>\n\nPedida por %s (%s) em %s. Se chegou, os avisos do patchd chegam a este canal.",
		operator(look), cliSource, time.Now().UTC().Format("02/01/2006 15:04")+" UTC")
	if _, err := c.SendMessage(ctx, chat, text, nil); err != nil {
		fmt.Fprintf(stderr, "patchd-server: o canal recusou a mensagem: %v\n%s", err, telegramHint(err))
		return exitRuntime
	}
	fmt.Fprintln(stdout, "mensagem de teste publicada no canal")
	return exitOK
}

// telegramHint: o que fazer com os erros mais comuns.
func telegramHint(err error) string {
	ae, ok := errors.AsType[*telegram.APIError](err)
	switch {
	case !ok:
		return "  a conexão com api.telegram.org:443 falhou a partir daqui: confira a saída do contêiner (firewall, proxy em HTTPS_PROXY no deploy/.env)\n"
	case ae.Code == 401 || ae.Code == 404 && ae.Method == "getMe":
		return "  o token não vale: gere outro no @BotFather (/token) e grave em deploy/secrets/telegram_token\n"
	case ae.Code == 400 && strings.Contains(strings.ToLower(ae.Description), "chat not found"):
		return "  o canal não existe ou o robô não está nele: confira o ID (-100…, do endereço do web.telegram.org) e adicione o robô ao canal\n"
	case ae.Code == 403:
		return "  o robô não pode publicar: torne-o administrador do canal, com permissão de publicar mensagens\n"
	case ae.Code == 409:
		return "  outro programa está lendo este robô (getUpdates ou webhook): cada robô atende um sistema só\n"
	}
	return ""
}
