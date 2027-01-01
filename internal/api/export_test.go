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

// FleetCounts: os números do /resumo do Telegram e os da página Resumo e planilhas, com as chaves dela.
func FleetCounts(ctx context.Context, st Store, opts ...Option) (robo, pagina map[string]int, err error) {
	a := &api{store: st, logger: slog.New(slog.DiscardHandler), now: func() time.Time { return time.Now().UTC() }}
	for _, o := range opts {
		o(a)
	}
	s, err := a.fleetSummary(ctx)
	if err != nil {
		return nil, nil, err
	}
	groups, _, err := a.summary(ctx, true)
	pagina = map[string]int{}
	for _, g := range groups {
		for _, l := range g.Lists {
			pagina[l.Key] = l.N
		}
	}
	robo = map[string]int{"todos": s.Total, "com-contato": s.Online, "em-dia": s.Compliance["em_dia"], "com-pendencias": s.Compliance["faltando"], "aguardando-reinicio": s.Compliance["reboot_pendente"],
		"sem-dados-recentes": s.Compliance["sem_dado_recente"], "sem-avaliacao": s.Compliance["desconhecido"], "sem-contato": s.Stalled, "risco-grave": s.SecBad, "desaparecidos": s.Missing,
		"nao-autorizados": s.Forbidden, "desempenho": s.PerfOpen, "sem-antivirus": s.NoAntivirus, "erro-na-busca": s.Sources, "agente-parou": s.Recovery, "sem-central": s.NoCentral, "registro-recusado": s.Refused,
		"sem-agente": s.Agentless, "tarefas-com-falha": s.JobsFailed}
	for k, n := range s.BySignal {
		robo["sem-contato-"+k] = n
	}
	return robo, pagina, err
}

// SetTelegramStrangersAll troca o limite de respostas a todos os estranhos juntos.
func SetTelegramStrangersAll(n int) (volta func()) {
	antes := tgStrangersAll
	tgStrangersAll = n
	return func() { tgStrangersAll = antes }
}

// NewTelegramStrangers: o limite de respostas a quem não tem vínculo.
func NewTelegramStrangers() func(id int64, linking bool, now time.Time) bool {
	var s tgStrangers
	return func(id int64, linking bool, now time.Time) bool { ok, _ := s.allow(id, linking, now); return ok }
}
