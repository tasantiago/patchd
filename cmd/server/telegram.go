package main

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"time"

	"github.com/tasantiago/patchd/internal/alerts"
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
	if kinds, err = alerts.ParseKinds(v); err != nil {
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

// channelSender manda os avisos para o canal: o assunto na primeira linha, depois o corpo
// (com os detalhes, como o e-mail: a escolha do dono em 14/12).
type channelSender struct {
	c    *telegram.Client
	chat string
}

func (s channelSender) Send(ctx context.Context, subject, body string) error {
	_, err := s.c.SendMessage(ctx, s.chat, "patchd: "+subject+"\n\n"+body, nil)
	return err
}

// channel: o canal dos avisos para o alertLoop (nil sem token ou sem canal).
func (l *liveTelegram) channel() (alerts.Sender, string, []string, error) {
	c, chat, kinds, err := l.current()
	if err != nil || c == nil || chat == "" {
		return nil, "", kinds, err
	}
	return channelSender{c: c, chat: chat}, "canal " + chat, kinds, nil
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
