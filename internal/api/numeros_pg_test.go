package api_test

import (
	"context"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/api"
	"github.com/tasantiago/patchd/internal/identity"
	"github.com/tasantiago/patchd/internal/jobs"
	"github.com/tasantiago/patchd/internal/panel"
)

// TestRotasComNumerosExtremos: toda rota GET do api.go, com os parâmetros numéricos da URL no
// extremo (o maior inteiro, negativo, zero), contra o PostgreSQL de verdade: nenhuma resposta
// 5xx nem "falha interna" no log. Achou a página da aba Pessoas do Shield, que estourava o
// deslocamento para negativo e o banco recusava.
func TestRotasComNumerosExtremos(t *testing.T) {
	st := postgresDeTeste(t)
	ctx := context.Background()
	agora := time.Now().UTC()
	for cookie, role := range map[string]string{sessaoAdmin: panel.RoleAdmin, sessaoTeste: panel.RoleRead} {
		if err := st.CreatePanelSession(ctx, identity.Hash(cookie), panel.Session{Username: "u-" + role, Role: role, Source: panel.SourceLocal,
			CreatedAt: agora, ExpiresAt: agora.Add(time.Hour), LastSeenAt: agora}); err != nil {
			t.Fatal(err)
		}
	}
	log := &syncBuffer{}
	_, priv, _ := jobs.GenerateKey()
	h := api.New(st, slog.New(slog.NewTextHandler(log, nil)), api.WithJobKey(priv), api.WithCompliance(&complianceFalso{}))
	params := []string{"pagina", "page", "por", "dias", "limite", "n", "id", "job", "linhas", "periodo", "tempo", "medida", "k", "lote", "de", "antes", "janela"}
	abas := []string{"", "pessoas", "equipamentos", "missoes", "geral", "historico", "programas"}
	n := 0
	for _, r := range lerRotas(t) {
		if r.Metodo != "GET" || r.Caminho == "/painel/sair" {
			continue
		}
		base := caminhoDeTeste(r.Caminho)
		for _, v := range []string{"9223372036854775807", "-9223372036854775808", "-1", "0", "99999999999999999999"} {
			for _, aba := range abas {
				var qs []string
				for _, p := range params {
					qs = append(qs, p+"="+v)
				}
				if aba != "" {
					qs = append(qs, "aba="+aba, "tab="+aba)
				}
				req := httptest.NewRequest("GET", "http://patchd.exemplo"+base+"?"+strings.Join(qs, "&"), nil)
				req.AddCookie(&http.Cookie{Name: "patchd_sessao", Value: sessaoAdmin})
				w := httptest.NewRecorder()
				h.ServeHTTP(w, req)
				n++
				if w.Code >= 500 {
					t.Errorf("GET %s ?…=%s (aba %q): %d %s", base, v, aba, w.Code, strings.TrimSpace(w.Body.String()))
				}
			}
		}
	}
	for _, ruim := range regexp.MustCompile(`(?m)^.*(falha interna|panic).*$`).FindAllString(log.String(), 10) {
		t.Errorf("log: %s", ruim)
	}
	if n < 500 {
		t.Errorf("só %d pedidos: a leitura do api.go quebrou?", n)
	}
}
