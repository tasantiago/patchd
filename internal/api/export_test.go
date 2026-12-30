package api

import (
	"context"
	"log/slog"
	"time"
)

// TelegramCodeHash: o hash do código de vínculo, para os testes de fora do pacote.
var TelegramCodeHash = telegramCodeHash

// SealTOTP sela o segredo do autenticador como o painel grava (para os testes do robô).
func SealTOTP(key []byte, source, username string, secret []byte) ([]byte, error) {
	return (&api{tgKey: key}).sealTOTP(source, username, secret)
}

// SetTelegramResultsEvery muda o intervalo das passadas dos resultados (0: a cada novidade).
// Chame antes de ligar o robô e desfaça depois de pará-lo.
func SetTelegramResultsEvery(d time.Duration) (restore func()) {
	old := tgResultsEvery
	tgResultsEvery = d
	return func() { tgResultsEvery = old }
}

// ReserveHash: o hash de um código de reserva, para os testes de fora do pacote.
func ReserveHash(s string) string { h, _ := reserveHash(s); return h }

// WithClock troca o relógio do servidor, para os testes de fora do pacote.
func WithClock(now func() time.Time) Option { return func(a *api) { a.now = now } }

// SetTelegramCampaignsEvery: o mesmo, para o aviso a quem criou a campanha.
func SetTelegramCampaignsEvery(d time.Duration) (restore func()) {
	old := tgCampEvery
	tgCampEvery = d
	return func() { tgCampEvery = old }
}

// PassaReveladas roda uma passada das senhas de administrador reveladas (docs/admin-local.md) sobre o banco, na hora agora.
func PassaReveladas(ctx context.Context, st Store, agora time.Time, opts ...Option) (int, error) {
	a := &api{store: st, logger: slog.New(slog.DiscardHandler), now: func() time.Time { return agora }}
	for _, o := range opts {
		o(a)
	}
	return a.localAdminRevealedPass(ctx)
}
