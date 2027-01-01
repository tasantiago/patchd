package store

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"
)

type contratoTelegram interface {
	TelegramLinks(ctx context.Context) ([]TelegramLink, error)
	TelegramLinkByID(ctx context.Context, id int64) (TelegramLink, bool, error)
	SetTelegramTOTP(ctx context.Context, source, username string, sealed []byte, step int64, now time.Time) error
	SetTelegramRole(ctx context.Context, source, username, role string) error
	SetTelegramBlocked(ctx context.Context, source, username, reason string, at time.Time) (bool, error)
	NewTelegramCode(ctx context.Context, source, username, codeHash string, expires, now time.Time) error
	ConsumeTelegramCode(ctx context.Context, codeHash string, id int64, name string, now time.Time) (TelegramLink, error)
	TelegramAuthFailed(ctx context.Context, id int64, maxFailures int, lockUntil, now time.Time) (bool, error)
	TelegramTOTPOK(ctx context.Context, id, step int64, now time.Time) (bool, error)
	DeleteTelegramLink(ctx context.Context, source, username string) (bool, error)
}

func testarTelegram(t *testing.T, st contratoTelegram) {
	ctx := context.Background()
	agora := time.Date(2026, 12, 14, 12, 0, 0, 0, time.UTC)
	if err := st.SetTelegramTOTP(ctx, "local", "admin", []byte("selado-1"), 100, agora); err != nil {
		t.Fatal(err)
	}
	if err := st.NewTelegramCode(ctx, "local", "admin", "c1", agora.Add(10*time.Minute), agora); err != nil {
		t.Fatal(err)
	}
	// Vencido não vale; outro código não vale.
	if _, err := st.ConsumeTelegramCode(ctx, "c1", 777, "Ana", agora.Add(11*time.Minute)); !errors.Is(err, ErrTelegramCode) {
		t.Fatalf("código vencido: %v", err)
	}
	if _, err := st.ConsumeTelegramCode(ctx, "outro", 777, "Ana", agora); !errors.Is(err, ErrTelegramCode) {
		t.Fatalf("código desconhecido: %v", err)
	}
	l, err := st.ConsumeTelegramCode(ctx, "c1", 777, "Ana", agora.Add(time.Minute))
	if err != nil || l.Username != "admin" || l.TelegramID != 777 || !l.HasTOTP || l.TOTPStep != 100 || l.LinkedAt == nil {
		t.Fatalf("vínculo: %+v %v", l, err)
	}
	// Uso único.
	if _, err := st.ConsumeTelegramCode(ctx, "c1", 777, "Ana", agora.Add(time.Minute)); !errors.Is(err, ErrTelegramCode) {
		t.Fatalf("código reusado: %v", err)
	}
	// O mesmo Telegram não liga a outra conta.
	_ = st.NewTelegramCode(ctx, "ad", "EXEMPLO\\outro", "c2", agora.Add(10*time.Minute), agora)
	if _, err := st.ConsumeTelegramCode(ctx, "c2", 777, "Ana", agora.Add(time.Minute)); !errors.Is(err, ErrTelegramTaken) {
		t.Fatalf("Telegram em duas contas: %v", err)
	}
	if got, ok, _ := st.TelegramLinkByID(ctx, 777); !ok || got.Username != "admin" || string(got.TOTPSecret) != "selado-1" {
		t.Fatalf("pelo ID: %+v %v", got, ok)
	}
	// Quatro erros não travam; o quinto trava e zera a conta; o acerto zera.
	for i := 1; i <= 4; i++ {
		if trava, _ := st.TelegramAuthFailed(ctx, 777, 5, agora.Add(15*time.Minute), agora); trava {
			t.Fatalf("travou no erro %d", i)
		}
	}
	if trava, _ := st.TelegramAuthFailed(ctx, 777, 5, agora.Add(15*time.Minute), agora); !trava {
		t.Fatal("o quinto erro não travou")
	}
	got, _, _ := st.TelegramLinkByID(ctx, 777)
	if got.LockedUntil == nil || !got.LockedUntil.Equal(agora.Add(15*time.Minute)) || got.Failures != 0 {
		t.Fatalf("trava: %+v", got)
	}
	_, _ = st.TelegramAuthFailed(ctx, 777, 5, agora.Add(time.Hour), agora.Add(20*time.Minute))
	// O passo já usado (o do cadastro) e um anterior não valem; o seguinte vale uma vez e zera os erros.
	for _, passo := range []int64{100, 99} {
		if ok, err := st.TelegramTOTPOK(ctx, 777, passo, agora); ok || err != nil {
			t.Fatalf("passo %d reusado: %v %v", passo, ok, err)
		}
	}
	if ok, err := st.TelegramTOTPOK(ctx, 777, 101, agora.Add(20*time.Minute)); !ok || err != nil {
		t.Fatalf("passo novo: %v %v", ok, err)
	}
	if ok, _ := st.TelegramTOTPOK(ctx, 777, 101, agora.Add(20*time.Minute)); ok {
		t.Fatal("mesmo passo duas vezes")
	}
	if got, _, _ := st.TelegramLinkByID(ctx, 777); got.Failures != 0 || got.TOTPStep != 101 {
		t.Errorf("acerto: %+v", got)
	}
	// Um autenticador novo destrava e recomeça os passos.
	// O perfil: quem já tinha linha é admin; muda só a conta certa e não cria linha.
	if got, _, _ := st.TelegramLinkByID(ctx, 777); got.Role != "admin" {
		t.Errorf("perfil inicial: %q", got.Role)
	}
	for _, u := range []string{"admin", "ninguem"} {
		if err := st.SetTelegramRole(ctx, "local", u, "atendimento"); err != nil {
			t.Fatal(err)
		}
	}
	if got, _, _ := st.TelegramLinkByID(ctx, 777); got.Role != "atendimento" {
		t.Errorf("perfil: %q", got.Role)
	}
	if l, _ := st.TelegramLinks(ctx); slices.ContainsFunc(l, func(x TelegramLink) bool { return x.Username == "ninguem" }) {
		t.Error("anotar o perfil não cria vínculo")
	}
	// O bloqueio (a conta desativada no AD): o começo não muda com o motivo, o vínculo fica, e entrar no painel o tira.
	bloqueia := func(motivo string, at time.Time, quer bool) TelegramLink {
		t.Helper()
		if mudou, err := st.SetTelegramBlocked(ctx, "local", "admin", motivo, at); err != nil || mudou != quer {
			t.Errorf("bloqueio %q: mudou %v, %v", motivo, mudou, err)
		}
		l, _, _ := st.TelegramLinkByID(ctx, 777)
		return l
	}
	if l := bloqueia("", agora, false); !l.ADSeen || l.Blocked != "" || l.BlockedAt != nil {
		t.Errorf("ativa: %+v", l)
	}
	bloqueia("desativada", agora, true)
	bloqueia("desativada", agora.Add(time.Hour), false)
	if l := bloqueia("vencida", agora.Add(2*time.Hour), true); l.Blocked != "vencida" || l.BlockedAt == nil || !l.BlockedAt.Equal(agora) || !l.HasTOTP {
		t.Errorf("bloqueada: %+v", l)
	}
	if l := bloqueia("", agora, true); l.Blocked != "" || l.BlockedAt != nil {
		t.Errorf("liberada: %+v", l)
	}
	bloqueia("desativada", agora, true)
	_ = st.SetTelegramRole(ctx, "local", "admin", "atendimento")
	if l, _, _ := st.TelegramLinkByID(ctx, 777); l.Blocked != "" || l.BlockedAt != nil || l.ADSeen {
		t.Errorf("entrou no painel: %+v", l)
	}
	if mudou, err := st.SetTelegramBlocked(ctx, "local", "ninguem", "desativada", agora); mudou || err != nil {
		t.Errorf("sem linha: %v %v", mudou, err)
	}
	_ = st.SetTelegramTOTP(ctx, "local", "admin", []byte("selado-2"), 50, agora)
	if got, _, _ := st.TelegramLinkByID(ctx, 777); got.LockedUntil != nil || string(got.TOTPSecret) != "selado-2" || got.TOTPStep != 50 || got.TOTPAt == nil {
		t.Errorf("autenticador novo: %+v", got)
	}
	ls, _ := st.TelegramLinks(ctx)
	if len(ls) != 2 {
		t.Fatalf("linhas: %+v", ls)
	}
	if ok, _ := st.DeleteTelegramLink(ctx, "local", "admin"); !ok {
		t.Fatal("desvincular")
	}
	if _, ok, _ := st.TelegramLinkByID(ctx, 777); ok {
		t.Error("vínculo ficou depois de apagar")
	}
	if trava, err := st.TelegramAuthFailed(ctx, 777, 5, agora, agora); trava || err != nil {
		t.Errorf("erro sem vínculo: %v %v", trava, err)
	}
}

func TestTelegramMemoria(t *testing.T) { testarTelegram(t, NewMemory()) }

func TestTelegramPostgres(t *testing.T) {
	pool := bancoDeTeste(t)
	if err := Migrate(context.Background(), pool, silencioso()); err != nil {
		t.Fatal(err)
	}
	testarTelegram(t, NewPostgres(pool))
}
