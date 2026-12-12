package api_test

import (
	"context"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/tasantiago/patchd/internal/api"
	"github.com/tasantiago/patchd/internal/identity"
	"github.com/tasantiago/patchd/internal/panel"
)

// A aba Pessoas do Shield com entradas válidas que viravam erro no banco: a busca cortada em
// 100 bytes partia um acento ao meio (UTF-8 inválido, que o PostgreSQL recusa) e a página
// enorme estourava o deslocamento para negativo (OFFSET negativo). As duas davam 500.
func TestShieldPessoasComBuscaEPaginaNoLimite(t *testing.T) {
	st := postgresDeTeste(t)
	ctx := context.Background()
	agora := time.Now().UTC()
	if err := st.CreatePanelSession(ctx, identity.Hash(sessaoAdmin), panel.Session{Username: "u-admin", Role: panel.RoleAdmin,
		Source: panel.SourceLocal, CreatedAt: agora, ExpiresAt: agora.Add(time.Hour), LastSeenAt: agora}); err != nil {
		t.Fatal(err)
	}
	log := &syncBuffer{}
	h := api.New(st, slog.New(slog.NewTextHandler(log, nil)))
	for nome, q := range map[string]url.Values{
		"acento na posição 100": {"aba": {"pessoas"}, "q": {strings.Repeat("a", 99) + "é"}},
		"página enorme":         {"aba": {"pessoas"}, "pagina": {"9223372036854775807"}},
		"página negativa":       {"aba": {"pessoas"}, "pagina": {"-5"}},
		"equipamentos, acento":  {"aba": {"equipamentos"}, "q": {strings.Repeat("a", 99) + "é"}},
	} {
		req := httptest.NewRequest("GET", "http://patchd.exemplo/painel/shield?"+q.Encode(), nil)
		req.AddCookie(&http.Cookie{Name: "patchd_sessao", Value: sessaoAdmin})
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		if w.Code >= 500 {
			t.Errorf("%s: %d", nome, w.Code)
		}
		if !utf8.Valid(w.Body.Bytes()) {
			t.Errorf("%s: a página saiu com UTF-8 inválido (a busca cortada no meio de um acento)", nome)
		}
	}
	if strings.Contains(log.String(), "falha interna") || strings.Contains(log.String(), "level=ERROR") {
		t.Errorf("erro no log:\n%s", log.String())
	}
}
