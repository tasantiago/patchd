package store

import (
	"strings"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/shield"
)

// O motivo da mesclagem conta em caracteres, como o formulário (minlength 10, maxlength 500):
// 500 com acento passam; 501 e 9 não.
func TestMotivoDaMesclagemEmCaracteres(t *testing.T) {
	e := AuditEvent{Username: "thyago", At: time.Now()}
	if !validMerge("a", "b", strings.Repeat("ç", 500), e) {
		t.Error("500 caracteres com acento: recusado")
	}
	if validMerge("a", "b", strings.Repeat("ç", 501), e) || validMerge("a", "b", strings.Repeat("ç", 9), e) {
		t.Error("fora de 10 a 500 caracteres: aceito")
	}
}

// A nota da política do Shield conta em caracteres, como o maxlength="200" do formulário.
func TestNotaDaPoliticaDoShieldEmCaracteres(t *testing.T) {
	st, ctx := shieldDeTeste(t)
	p := shield.Default()
	if _, err := st.SaveShieldPolicy(ctx, p, strings.Repeat("ç", 200), "admin"); err != nil {
		t.Fatalf("nota de 200 caracteres com acento: %v", err)
	}
	if _, err := st.SaveShieldPolicy(ctx, p, strings.Repeat("ç", 201), "admin"); err == nil {
		t.Error("nota de 201 caracteres: aceita")
	}
}
