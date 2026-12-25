package api_test

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/alerts"
	"github.com/tasantiago/patchd/internal/api"
	"github.com/tasantiago/patchd/internal/identity"
	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/store"
)

// registro manda um pedido de registro como um atacante mandaria: comprimido, pelo relé ou de dentro.
func registro(h http.Handler, token, ip string, rele bool, req protocol.EnrollRequest) *httptest.ResponseRecorder {
	var b bytes.Buffer
	z := gzip.NewWriter(&b)
	_ = json.NewEncoder(z).Encode(req)
	_ = z.Close()
	r := httptest.NewRequest("POST", "/api/v1/enroll", &b)
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("Content-Encoding", "gzip")
	r.Header.Set("Authorization", "Bearer "+token)
	r.RemoteAddr = ip + ":40000"
	if rele {
		r = r.WithContext(api.ViaRelay(r.Context()))
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

func maquinaFalsa(i int) protocol.EnrollRequest {
	return protocol.EnrollRequest{AgentVersion: "0.91.0", Evidence: protocol.IdentityEvidence{OSFamily: "windows", Hostname: fmt.Sprintf("falso-%d", i),
		InstallID: fmt.Sprintf("%08d-1111-4222-8333-444444444444", i), HardwareUUID: fmt.Sprintf("%08d-5555-4666-8777-888888888888", i)}}
}

// O registro atende a internet, pelo relé. Quem não tem token nenhum não pode encher o log nem a memória do servidor com um pedido pequeno, que a
// compressão transforma em dezenas de MB.
func TestRegistroSemTokenNaoEncheOLog(t *testing.T) {
	h, st, log := ambientePaginas(t)
	falso, _ := identity.NewSecret(identity.EnrollmentPrefix)
	grande := strings.Repeat("A", 20<<20)
	for nome, e := range map[string]protocol.IdentityEvidence{
		"hardware": {OSFamily: "windows", InstallID: "4c4c4544-0001-4222-8333-444444444444", HardwareUUID: grande},
		"nome":     {OSFamily: "windows", InstallID: "4c4c4544-0001-4222-8333-444444444444", Hostname: grande},
		"sistema":  {OSFamily: grande, InstallID: "4c4c4544-0001-4222-8333-444444444444"},
	} {
		antes := len(log.String())
		w := registro(h, falso, "203.0.113.9", true, protocol.EnrollRequest{AgentVersion: "1", Evidence: e})
		if n := len(log.String()) - antes; n > 8<<10 || w.Code == http.StatusCreated {
			t.Errorf("%s: %d, e %d bytes no log", nome, w.Code, n)
		}
	}
	// Com token, o que o computador diz de si é cortado, e não guardado inteiro.
	tok := novoToken(t, st)
	if w := registro(h, tok, "203.0.113.9", true, protocol.EnrollRequest{AgentVersion: "1", Evidence: protocol.IdentityEvidence{OSFamily: "windows",
		InstallID: "4c4c4544-0002-4222-8333-444444444444", Hostname: grande}}); w.Code != http.StatusRequestEntityTooLarge {
		t.Errorf("um registro de 20 MB: %d", w.Code)
	}
}

// Um token sem limite de máquinas é o da GPO. Quem copia o instalador não pode registrar milhares de computadores que não existem.
func TestRegistroEmMassaComOMesmoToken(t *testing.T) {
	h, st, _ := ambientePaginas(t)
	tok := novoToken(t, st)
	entrou := 0
	for i := range 2000 {
		w := registro(h, tok, "203.0.113.9", true, maquinaFalsa(i))
		switch w.Code {
		case http.StatusCreated:
			entrou++
		case http.StatusTooManyRequests:
			if w.Header().Get("Retry-After") == "" {
				t.Fatal("429 sem dizer quanto esperar")
			}
		default:
			t.Fatalf("%d: %d %s", i, w.Code, w.Body)
		}
	}
	if entrou > 300 {
		t.Errorf("pela internet, %d computadores de uma vez", entrou)
	}
	// Por dentro, a GPO põe um andar inteiro de uma vez, cada um do seu endereço.
	for i := range 1500 {
		if w := registro(h, tok, fmt.Sprintf("192.0.%d.%d", 2+i/250, i%250+1), false, maquinaFalsa(10000+i)); w.Code != http.StatusCreated {
			t.Fatalf("a GPO parou no %d: %d %s", i, w.Code, w.Body)
		}
	}
	// E um endereço só, por dentro, não registra sem fim.
	entrou = 0
	for i := range 1000 {
		if registro(h, tok, "192.0.2.250", false, maquinaFalsa(20000+i)).Code == http.StatusCreated {
			entrou++
		}
	}
	if entrou > 300 {
		t.Errorf("de um endereço só, %d computadores", entrou)
	}
	// Cada um dos dois ataques vira um aviso de segurança, e um só.
	ev, err := st.AuditEvents(t.Context(), store.AuditFilter{Action: "registro.ataque"})
	if err != nil || len(ev) != 2 {
		t.Fatalf("%d avisos (%v)", len(ev), err)
	}
	if ev[0].Target != "192.0.2.250" || ev[1].Target != "relé" {
		t.Errorf("de onde: %q e %q", ev[0].Target, ev[1].Target)
	}
	if alerts.SecurityActions["registro.ataque"] == "" {
		t.Error("o registro em massa não entra no aviso de segurança")
	}
}

// novoToken cria no banco do teste um token sem limite de máquinas, como o da GPO.
func novoToken(t *testing.T, st *store.Memory) string {
	t.Helper()
	tok, hash := identity.NewSecret(identity.EnrollmentPrefix)
	if _, err := st.CreateEnrollmentToken(context.Background(), hash, "GPO", time.Now().Add(time.Hour), 0); err != nil {
		t.Fatal(err)
	}
	return tok
}
