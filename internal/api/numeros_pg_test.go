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
		// O número no próprio caminho (/painel/desaparecidos/{id}), também acima do int4.
		if strings.Contains(r.Caminho, "{") {
			for _, v := range []string{"2147483648", "9223372036854775807", "-1", "0"} {
				req := httptest.NewRequest("GET", "http://patchd.exemplo"+parametro.ReplaceAllString(strings.ReplaceAll(r.Caminho, "{$}", ""), v), nil)
				req.AddCookie(&http.Cookie{Name: "patchd_sessao", Value: sessaoAdmin})
				w := httptest.NewRecorder()
				h.ServeHTTP(w, req)
				n++
				if w.Code >= 500 {
					t.Errorf("GET %s com %s: %d %s", r.Caminho, v, w.Code, strings.TrimSpace(w.Body.String()))
				}
			}
		}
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
	// Os formulários: os campos numéricos lidos com strconv, no extremo, em toda rota POST.
	campos := []string{"atencao", "aviso", "avisos_horas", "batch_size", "campaign_id", "concurrent", "criticas_prazo", "dias", "duracao",
		"exp_fim", "exp_inicio", "fechar", "inv_dias", "inv_limite", "largura", "max_age_hours", "minutos", "n", "observacao",
		"observe_hours", "percentual", "pontos", "prazo", "predio", "quase", "rank_min", "rank_min_sala", "reenvios", "revisao",
		"revision", "rolar", "sync_minutes", "tempo", "timeout_seconds", "usos", "validade", "xp", "xp_atualizacao", "xp_dia",
		"xp_reinicio", "xp_teto", "id", "pagina"}
	for _, r := range lerRotas(t) {
		if r.Metodo != "POST" || r.Caminho == "/painel/sair" || !strings.HasPrefix(r.Caminho, "/painel/") {
			continue
		}
		base := caminhoDeTeste(r.Caminho)
		if strings.Contains(r.Caminho, "{") {
			for _, v := range []string{"2147483648", "9223372036854775807"} {
				req := httptest.NewRequest("POST", "http://patchd.exemplo"+parametro.ReplaceAllString(r.Caminho, v), strings.NewReader("motivo=motivo+de+teste+longo&texto=texto+longo&resultado=achado"))
				req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
				req.AddCookie(&http.Cookie{Name: "patchd_sessao", Value: sessaoAdmin})
				w := httptest.NewRecorder()
				h.ServeHTTP(w, req)
				n++
				if w.Code >= 500 && w.Code != http.StatusServiceUnavailable {
					t.Errorf("POST %s com %s: %d %s", r.Caminho, v, w.Code, strings.TrimSpace(w.Body.String()))
				}
			}
		}
		for _, v := range []string{"9223372036854775807", "-9223372036854775808", "-1", "99999999999999999999"} {
			var kv []string
			for _, c := range campos {
				kv = append(kv, c+"="+v)
			}
			req := httptest.NewRequest("POST", "http://patchd.exemplo"+base, strings.NewReader(strings.Join(kv, "&")))
			req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
			req.AddCookie(&http.Cookie{Name: "patchd_sessao", Value: sessaoAdmin})
			w := httptest.NewRecorder()
			h.ServeHTTP(w, req)
			n++
			// 503 é "o servidor não tem o que esta ação precisa" (a chave da descoberta, aqui):
			// resposta de propósito, não falha.
			if w.Code >= 500 && w.Code != http.StatusServiceUnavailable {
				t.Errorf("POST %s campos=%s: %d %s", base, v, w.Code, strings.TrimSpace(w.Body.String()))
			}
		}
	}
	// As datas dos formulários no extremo (ano 1, ano 9999, dia que não existe), em toda rota POST.
	datas := []string{"deadline", "starts_at", "until", "inicio", "fim", "quando", "validade", "exp_inicio", "exp_fim"}
	for _, r := range lerRotas(t) {
		if r.Metodo != "POST" || r.Caminho == "/painel/sair" || !strings.HasPrefix(r.Caminho, "/painel/") {
			continue
		}
		base := caminhoDeTeste(r.Caminho)
		for _, v := range []string{"0001-01-01T00:00", "9999-12-31T23:59", "0001-01-01", "9999-12-31", "2026-02-30T10:00", "00:00", "23:59"} {
			var kv []string
			for _, c := range datas {
				kv = append(kv, c+"="+v)
			}
			kv = append(kv, "estado=agendar", "acao=agendar", "fuso=America/Manaus")
			req := httptest.NewRequest("POST", "http://patchd.exemplo"+base, strings.NewReader(strings.Join(kv, "&")))
			req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
			req.AddCookie(&http.Cookie{Name: "patchd_sessao", Value: sessaoAdmin})
			w := httptest.NewRecorder()
			h.ServeHTTP(w, req)
			n++
			if w.Code >= 500 && w.Code != http.StatusServiceUnavailable {
				t.Errorf("POST %s datas=%s: %d %s", base, v, w.Code, strings.TrimSpace(w.Body.String()))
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
