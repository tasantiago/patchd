package api_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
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
	for _, r := range lerRotas(t) {
		if r.Metodo != "GET" || (r.Classe != clSessao && r.Classe != clAdmin) {
			continue
		}
		caminhos := []string{caminhoDeTeste(r.Caminho)}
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
				for _, f := range semRotulo(w.Body.String()) {
					if !semRotuloVisto[f+" "+r.Caminho] {
						semRotuloVisto[f+" "+r.Caminho] = true
						t.Errorf("GET %s: campo sem rótulo (acessibilidade): %s", c, f)
					}
				}
			}
		}
	}
	if vistas < 50 {
		t.Fatalf("poucas páginas vistas (%d): o teste não está achando as rotas", vistas)
	}
}
