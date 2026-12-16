package store

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/protocol"
)

type contratoTGTerminal interface {
	SaveInventory(ctx context.Context, id string, rep protocol.InventoryReport) (bool, error)
	NextJobID(ctx context.Context) (int64, error)
	CreateJob(ctx context.Context, j NewJob) error
	CreateTelegramTerminal(ctx context.Context, t TelegramTerminal) error
	TelegramTerminalByJob(ctx context.Context, jobID int64) (TelegramTerminal, bool, error)
	DecideTelegramTerminal(ctx context.Context, jobID int64, state, answer string, sessionID int64, at time.Time) error
	ActiveTelegramTerminal(ctx context.Context, telegramID int64, now time.Time) (TelegramTerminal, bool, error)
	EndTelegramTerminal(ctx context.Context, jobID int64, at time.Time) (bool, error)
}

// O terminal pelo Telegram: aguardando até a resposta (uma só), o ativo é o permitido mais
// novo dentro do prazo, e encerrar tira do ativo.
func testarTGTerminal(t *testing.T, st contratoTGTerminal) {
	ctx := context.Background()
	agora := time.Now().UTC().Truncate(time.Microsecond)
	if _, err := st.SaveInventory(ctx, "maq-term", protocol.InventoryReport{SchemaVersion: 1, Hash: "maq-term"}); err != nil {
		t.Fatal(err)
	}
	novo := func(c string, criado time.Time) int64 {
		t.Helper()
		id, _ := st.NextJobID(ctx)
		if err := st.CreateJob(ctx, NewJob{ID: id, MachineID: "maq-term", Type: "terminal-pergunta", CreatedBy: "thyago", NotAfter: agora.Add(time.Hour),
			Signed: protocol.SignedJob{Payload: `{"id":` + itoa(id) + `}`, Signature: "sig"}}); err != nil {
			t.Fatal(err)
		}
		if err := st.CreateTelegramTerminal(ctx, TelegramTerminal{JobID: id, Consent: strings.Repeat(c, 32), MachineID: "maq-term", Username: "thyago",
			Source: "ad", TelegramID: 81, Reason: "chamado 1234", Until: agora.Add(15 * time.Minute), CreatedAt: criado}); err != nil {
			t.Fatal(err)
		}
		return id
	}
	a := novo("a", agora.Add(-2*time.Minute))
	b := novo("b", agora.Add(-time.Minute))
	if x, ok, err := st.TelegramTerminalByJob(ctx, a); err != nil || !ok || x.State != TGTerminalWaiting || x.Consent != strings.Repeat("a", 32) ||
		x.TelegramID != 81 || !x.Until.Equal(agora.Add(15*time.Minute)) {
		t.Fatalf("lido: %+v %v", x, err)
	}
	if _, ok, _ := st.ActiveTelegramTerminal(ctx, 81, agora); ok {
		t.Error("ativo antes de permitir")
	}
	if err := st.DecideTelegramTerminal(ctx, a, TGTerminalAllowed, `permitido por EXEMPLO\ana.souza`, 7, agora); err != nil {
		t.Fatal(err)
	}
	if err := st.DecideTelegramTerminal(ctx, a, TGTerminalDenied, "de novo", 0, agora); !errors.Is(err, ErrTGTerminalDecided) {
		t.Errorf("segunda resposta: %v", err)
	}
	if err := st.DecideTelegramTerminal(ctx, b, TGTerminalAllowed, "permitido", 8, agora); err != nil {
		t.Fatal(err)
	}
	// O ativo é o mais novo (b); outro Telegram não vê; depois do prazo, nenhum.
	if x, ok, err := st.ActiveTelegramTerminal(ctx, 81, agora); err != nil || !ok || x.JobID != b || x.SessionID != 8 || x.DecidedAt == nil {
		t.Fatalf("ativo: %+v %v %v", x, ok, err)
	}
	if _, ok, _ := st.ActiveTelegramTerminal(ctx, 82, agora); ok {
		t.Error("ativo de outro Telegram")
	}
	if _, ok, _ := st.ActiveTelegramTerminal(ctx, 81, agora.Add(15*time.Minute)); ok {
		t.Error("ativo depois do prazo")
	}
	// Encerrar o b: o ativo volta a ser o a.
	if ok, err := st.EndTelegramTerminal(ctx, b, agora); err != nil || !ok {
		t.Fatal(ok, err)
	}
	if ok, _ := st.EndTelegramTerminal(ctx, b, agora); ok {
		t.Error("encerrado duas vezes")
	}
	if x, ok, _ := st.ActiveTelegramTerminal(ctx, 81, agora); !ok || x.JobID != a || x.Answer != `permitido por EXEMPLO\ana.souza` {
		t.Errorf("depois de encerrar: %+v %v", x, ok)
	}
	if x, _, _ := st.TelegramTerminalByJob(ctx, b); x.State != TGTerminalEnded || x.Until.After(agora) {
		t.Errorf("encerrado: %+v", x)
	}
}

func TestTGTerminalMemoria(t *testing.T) { testarTGTerminal(t, NewMemory()) }

func TestTGTerminalPostgres(t *testing.T) {
	pool := bancoDeTeste(t)
	if err := Migrate(context.Background(), pool, silencioso()); err != nil {
		t.Fatal(err)
	}
	testarTGTerminal(t, NewPostgres(pool))
}
