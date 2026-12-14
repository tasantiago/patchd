package api_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/identity"
	"github.com/tasantiago/patchd/internal/protocol"
)

// Toda página do painel (GET, sessão de leitura ou de admin), aberta pelo admin, com cada
// tipo de máquina no {id}: com inventário e sem estado, avaliada mas sem registro no banco,
// sem nome, recém-registrada com o nome no limite e um estado mínimo, e um ID que não existe.
// Nenhuma pode responder 500: dado vazio ou extremo vira mensagem, não erro interno.
func TestPaginasComDadosVaziosOuExtremos(t *testing.T) {
	h, st, _ := ambientePaginas(t)
	ctx := context.Background()
	tok, hash := identity.NewSecret(identity.EnrollmentPrefix)
	_, _ = st.CreateEnrollmentToken(ctx, hash, "teste", time.Now().Add(time.Hour), 1)
	nova := registra(t, h, tok)
	longo := strings.Repeat("PREDIO-TESTE-", 19) + "ÇÃO" // perto do limite, com acento
	agora := time.Now().UTC().Truncate(time.Second)
	corpo, _ := json.Marshal(protocol.CheckinRequest{AgentVersion: "v-teste", SentAt: agora, State: &protocol.MachineState{CollectedAt: agora,
		Interfaces: []protocol.NetInterface{}, Disks: []protocol.Disk{}, Users: []protocol.LoggedUser{{Account: longo, Session: protocol.SessionConsole}}}})
	if r := envia(h, "POST", "/api/v1/agent/checkin", nova.Credential, corpo); r.Code != http.StatusOK {
		t.Fatalf("check-in: %d", r.Code)
	}

	ids := []string{"60ef97e4-0001", "92fc3b93-0003", "aaaa0000-0004", nova.MachineID, "ffffffff-9999"}
	vistas := 0
	semRotuloVisto := map[string]bool{}
	// As rotas POST, como expressão: o action de todo formulário tem de cair numa delas.
	var posts []*regexp.Regexp
	for _, r := range lerRotas(t) {
		if r.Metodo == "POST" {
			p := regexp.QuoteMeta(strings.ReplaceAll(r.Caminho, "{$}", ""))
			p = regexp.MustCompile(`\\\{[a-z0-9]+\\\}`).ReplaceAllString(p, `[^/]+`)
			posts = append(posts, regexp.MustCompile("^"+p+"$"))
		}
	}
	acaoVista := map[string]bool{}
	for _, r := range lerRotas(t) {
		if r.Metodo != "GET" || (r.Classe != clSessao && r.Classe != clAdmin) {
			continue
		}
		caminhos := []string{caminhoDeTeste(r.Caminho)}
		if r.Caminho == "/painel/descoberta" {
			caminhos = append(caminhos, "/painel/descoberta?aba=agentes", "/painel/descoberta?aba=servidor", "/painel/descoberta?aba=instalacao")
		}
		if strings.Contains(r.Caminho, "{id}") {
			caminhos = caminhos[:0]
			for _, id := range ids {
				caminhos = append(caminhos, caminhoDeTeste(strings.ReplaceAll(r.Caminho, "{id}", id)))
			}
		}
		for _, c := range caminhos {
			req := httptest.NewRequest("GET", "http://patchd.exemplo"+c, nil)
			req.Host = "patchd.exemplo"
			req.AddCookie(&http.Cookie{Name: "patchd_sessao", Value: sessaoAdmin})
			w := httptest.NewRecorder()
			h.ServeHTTP(w, req)
			vistas++
			// O Shield sem o banco dele (este ambiente) responde 503 "shield_off", de propósito.
			if w.Code == http.StatusServiceUnavailable && strings.Contains(w.Body.String(), "shield_off") {
				continue
			}
			if w.Code >= 500 {
				t.Errorf("GET %s: %d", c, w.Code)
			}
			if strings.HasPrefix(w.Header().Get("Content-Type"), "text/html") {
				for _, a := range acoesPost(w.Body.String()) {
					if acaoVista[a] {
						continue
					}
					acaoVista[a] = true
					if !slices.ContainsFunc(posts, func(re *regexp.Regexp) bool { return re.MatchString(a) }) {
						t.Errorf("GET %s: formulário POST para %q, que não é rota POST do painel", c, a)
					}
				}
				for _, f := range semRotulo(w.Body.String()) {
					if !semRotuloVisto[f+" "+r.Caminho] {
						semRotuloVisto[f+" "+r.Caminho] = true
						t.Errorf("GET %s: campo sem rótulo (acessibilidade): %s", c, f)
					}
				}
			}
		}
	}
	casa := func(a string) bool {
		return slices.ContainsFunc(posts, func(re *regexp.Regexp) bool { return re.MatchString(a) })
	}
	if casa("/painel/nao-existe") || casa("/painel/maquinas/x/aposentar/mais") || !casa("/painel/maquinas/60ef97e4-0001/aposentar") {
		t.Error("o casamento dos destinos com as rotas POST não confere")
	}
	if len(acaoVista) < 10 {
		t.Errorf("poucos formulários POST vistos (%d): a checagem dos destinos não está achando os formulários", len(acaoVista))
	}
	t.Logf("%d páginas, %d destinos de formulário POST conferidos", vistas, len(acaoVista))
	if vistas < 50 {
		t.Fatalf("poucas páginas vistas (%d): o teste não está achando as rotas", vistas)
	}
}
