package api_test

import (
	"context"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/api"
	"github.com/tasantiago/patchd/internal/identity"
	"github.com/tasantiago/patchd/internal/jobs"
	"github.com/tasantiago/patchd/internal/panel"
)

// TestRotasComTextosLongos: toda rota POST do painel, com todos os campos de texto dos
// formulários longos e acentuados (o limite em caracteres, não em bytes, e o CHECK das colunas
// do banco), contra o PostgreSQL de verdade: nenhum 5xx nem "falha interna" no log. Um campo
// sem conferência de tamanho chegaria ao banco e voltaria como 500.
func TestRotasComTextosLongos(t *testing.T) {
	st := postgresDeTeste(t)
	ctx := context.Background()
	agora := time.Now().UTC()
	if err := st.CreatePanelSession(ctx, identity.Hash(sessaoAdmin), panel.Session{Username: "u-admin", Role: panel.RoleAdmin,
		Source: panel.SourceLocal, CreatedAt: agora, ExpiresAt: agora.Add(time.Hour), LastSeenAt: agora}); err != nil {
		t.Fatal(err)
	}
	log := &syncBuffer{}
	_, priv, _ := jobs.GenerateKey()
	h := api.New(st, slog.New(slog.NewTextHandler(log, nil)), api.WithJobKey(priv), api.WithCompliance(&complianceFalso{}))

	// Os nomes dos campos, lidos dos formulários do próprio pacote.
	files, _ := filepath.Glob("*.go")
	nomes := map[string]bool{}
	re := regexp.MustCompile(`\bname="([a-z_0-9]+)"`)
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		b, err := os.ReadFile(f) // #nosec G304 -- arquivos do próprio pacote
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range re.FindAllStringSubmatch(string(b), -1) {
			nomes[m[1]] = true
		}
	}
	if len(nomes) < 100 {
		t.Fatalf("só %d campos: a leitura dos formulários quebrou?", len(nomes))
	}
	numericos := []string{"id", "pagina", "dias", "n", "predio", "andar", "sala", "revisao", "revision", "campaign_id", "xp", "pontos",
		"percentual", "minutos", "prazo", "validade", "usos", "tempo", "largura", "batch_size", "concurrent", "timeout_seconds"}
	n := 0
	codigos := map[int]int{}
	var lista []string
	for k := range nomes {
		if !slices.Contains(numericos, k) {
			lista = append(lista, k)
		}
	}
	slices.Sort(lista)
	rotas := lerRotas(t)
	for _, texto := range []string{strings.Repeat("ç", 3000), strings.Repeat("Ação ", 61), strings.Repeat("ã", 101)} {
		// Um formulário com valores curtos em tudo, e o texto longo em 40 campos por vez (o
		// formulário inteiro com 3.000 "ç" em cada campo passa do limite de 1 MB do painel).
		for i := 0; i < len(lista); i += 40 {
			form := url.Values{}
			for k := range nomes {
				form.Set(k, "teste")
			}
			for _, k := range numericos {
				form.Set(k, "1")
			}
			for _, k := range lista[i:min(i+40, len(lista))] {
				form.Set(k, texto)
			}
			corpo := form.Encode()
			for _, r := range rotas {
				if r.Metodo != "POST" || r.Caminho == "/painel/sair" || !strings.HasPrefix(r.Caminho, "/painel/") {
					continue
				}
				base := caminhoDeTeste(r.Caminho)
				req := httptest.NewRequest("POST", "http://patchd.exemplo"+base, strings.NewReader(corpo))
				req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
				req.AddCookie(&http.Cookie{Name: "patchd_sessao", Value: sessaoAdmin})
				w := httptest.NewRecorder()
				h.ServeHTTP(w, req)
				n++
				codigos[w.Code]++
				if w.Code >= 500 && w.Code != http.StatusServiceUnavailable {
					t.Errorf("POST %s texto de %d caracteres em %v: %d %s", base, len([]rune(texto)), lista[i:min(i+40, len(lista))],
						w.Code, strings.TrimSpace(w.Body.String()))
				}
			}
		}
	}
	t.Logf("respostas: %v", codigos)
	for _, ruim := range regexp.MustCompile(`(?m)^.*(falha interna|panic).*$`).FindAllString(log.String(), 10) {
		t.Errorf("log: %s", ruim)
	}
	if n < 300 {
		t.Errorf("só %d pedidos: a leitura do api.go quebrou?", n)
	}
}
