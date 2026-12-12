package store

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/protocol"
)

type contratoSugestoes interface {
	SaveInventory(ctx context.Context, id string, rep protocol.InventoryReport) (bool, error)
	CreateSelfServiceSuggestion(ctx context.Context, s SelfServiceSuggestion) (int64, error)
	SelfServiceSuggestions(ctx context.Context, f SuggestionFilter) ([]SelfServiceSuggestion, error)
	SelfServiceSuggestionByID(ctx context.Context, id int64) (SelfServiceSuggestion, bool, error)
	AnswerSelfServiceSuggestion(ctx context.Context, id int64, state, by, note string, at time.Time) error
}

// As sugestões de programa: da conta (de qualquer máquina), as que esperam a TI, e a resposta
// final que vale uma vez só.
func testarSugestoes(t *testing.T, st contratoSugestoes) {
	ctx := context.Background()
	for _, id := range []string{"maq-a", "maq-b"} {
		_, _ = st.SaveInventory(ctx, id, protocol.InventoryReport{SchemaVersion: 1, Hash: id})
	}
	sugere := func(maq, conta, nome string) int64 {
		t.Helper()
		id, err := st.CreateSelfServiceSuggestion(ctx, SelfServiceSuggestion{MachineID: maq, Account: conta, Name: nome,
			Detail: "Para abrir os projetos\ndo setor."})
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	a1, b1, a2 := sugere("maq-a", `EXEMPLO\ana`, "Editor de Diagramas"), sugere("maq-a", `EXEMPLO\bia`, "Visualizador 3D"),
		sugere("maq-b", `EXEMPLO\ana`, "Leitor de ÁUDIO ção")
	l, _ := st.SelfServiceSuggestions(ctx, SuggestionFilter{Account: `exemplo\ANA`})
	if len(l) != 2 || l[0].ID != a2 || l[1].ID != a1 || l[0].MachineID != "maq-b" || l[0].State != protocol.SuggestionNew ||
		l[0].Name != "Leitor de ÁUDIO ção" || !strings.Contains(l[0].Detail, "\n") || l[0].AnsweredAt != nil {
		t.Fatalf("da ana: %+v", l)
	}
	if l, _ := st.SelfServiceSuggestions(ctx, SuggestionFilter{Open: true}); len(l) != 3 || l[0].ID != a2 {
		t.Errorf("abertas: %+v", l)
	}
	agora := time.Now().UTC()
	// Avaliando ainda espera a resposta final; a resposta final vale uma vez.
	if err := st.AnswerSelfServiceSuggestion(ctx, a1, protocol.SuggestionReviewing, "thyago", "Vamos testar a licença.", agora); err != nil {
		t.Fatal(err)
	}
	if err := st.AnswerSelfServiceSuggestion(ctx, a1, protocol.SuggestionAdded, "thyago", "Já está na loja.", agora); err != nil {
		t.Fatal(err)
	}
	if err := st.AnswerSelfServiceSuggestion(ctx, a1, protocol.SuggestionRefused, "outro", "não", agora); !errors.Is(err, ErrSuggestionAnswered) {
		t.Errorf("depois da resposta final: %v", err)
	}
	if err := st.AnswerSelfServiceSuggestion(ctx, 9999, protocol.SuggestionRefused, "outro", "não", agora); !errors.Is(err, ErrSuggestionAnswered) {
		t.Errorf("sugestão que não existe: %v", err)
	}
	s, ok, err := st.SelfServiceSuggestionByID(ctx, a1)
	if err != nil || !ok || s.State != protocol.SuggestionAdded || s.Note != "Já está na loja." || s.AnsweredBy != "thyago" ||
		s.AnsweredAt == nil || s.AnsweredAt.Location() != time.UTC {
		t.Errorf("respondida: %+v %v %v", s, ok, err)
	}
	if _, ok, _ := st.SelfServiceSuggestionByID(ctx, 9999); ok {
		t.Error("achou a que não existe")
	}
	if l, _ := st.SelfServiceSuggestions(ctx, SuggestionFilter{Open: true}); len(l) != 2 || l[0].ID != a2 || l[1].ID != b1 {
		t.Errorf("abertas depois da resposta: %+v", l)
	}
	if l, _ := st.SelfServiceSuggestions(ctx, SuggestionFilter{Limit: 1}); len(l) != 1 || l[0].ID != a2 {
		t.Errorf("todas, uma: %+v", l)
	}
	// Os campos valem juntos (a conta sem domínio fica na máquina; o limite por máquina).
	if l, _ := st.SelfServiceSuggestions(ctx, SuggestionFilter{Account: `EXEMPLO\ana`, MachineID: "maq-a"}); len(l) != 1 || l[0].ID != a1 {
		t.Errorf("da ana na maq-a: %+v", l)
	}
	if l, _ := st.SelfServiceSuggestions(ctx, SuggestionFilter{Open: true, MachineID: "maq-a"}); len(l) != 1 || l[0].ID != b1 {
		t.Errorf("abertas da maq-a: %+v", l)
	}
	if l, _ := st.SelfServiceSuggestions(ctx, SuggestionFilter{Open: true, Account: `exemplo\ana`}); len(l) != 1 || l[0].ID != a2 {
		t.Errorf("abertas da ana: %+v", l)
	}
	if l, _ := st.SelfServiceSuggestions(ctx, SuggestionFilter{Open: true, Account: `EXEMPLO\bia`, MachineID: "maq-b"}); len(l) != 0 {
		t.Errorf("abertas da bia na maq-b: %+v", l)
	}
}

func TestSugestoesMemoria(t *testing.T) { testarSugestoes(t, NewMemory()) }

func TestSugestoesPostgres(t *testing.T) {
	pool := bancoDeTeste(t)
	ctx := context.Background()
	if err := Migrate(ctx, pool, silencioso()); err != nil {
		t.Fatal(err)
	}
	st := NewPostgres(pool)
	testarSugestoes(t, st)
	// O banco também segura os limites (em caracteres) e o estado.
	if _, err := st.CreateSelfServiceSuggestion(ctx, SelfServiceSuggestion{Account: `EXEMPLO\ana`, Name: strings.Repeat("ç", 100)}); err != nil {
		t.Errorf("100 caracteres acentuados: %v", err)
	}
	if _, err := st.CreateSelfServiceSuggestion(ctx, SelfServiceSuggestion{Account: `EXEMPLO\ana`, Name: strings.Repeat("ç", 101)}); err == nil {
		t.Error("101 caracteres passou")
	}
	if err := st.AnswerSelfServiceSuggestion(ctx, 2, "talvez", "thyago", "", time.Now()); err == nil {
		t.Error("estado fora da lista passou")
	}
	// O registro da máquina apagado: a sugestão fica, sem a máquina.
	if _, err := pool.Exec(ctx, `DELETE FROM machines WHERE id = 'maq-b'`); err != nil {
		t.Fatal(err)
	}
	if s, ok, err := st.SelfServiceSuggestionByID(ctx, 3); err != nil || !ok || s.MachineID != "" {
		t.Errorf("sem a máquina: %+v %v %v", s, ok, err)
	}
}
