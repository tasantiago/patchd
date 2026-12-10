package api

import (
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/protocol"
)

func TestFuncoesDoAcessoRemoto(t *testing.T) {
	for id, quer := range map[string]string{"123456789": "123 456 789", "1234567890": "1 234 567 890", "123456": "123 456",
		"meu-pc_01": "meu-pc_01", "": ""} {
		if got := rustDeskIDText(id); got != quer {
			t.Errorf("rustDeskIDText(%q) = %q, esperado %q", id, got, quer)
		}
	}
	cfg := protocol.RemoteAccess{Server: "rd.exemplo.local:21116", Key: "bsid/WMCdF6DTRkubDnogxmV2Fix7Hoq8NNdEEOAoJA="}
	if l := string(rustDeskLink("123456789", cfg)); l != "rustdesk://connection/new/123456789@rd.exemplo.local:21116?key=bsid%2FWMCdF6DTRkubDnogxmV2Fix7Hoq8NNdEEOAoJA%3D" {
		t.Errorf("link: %s", l)
	}
	for _, ruim := range []string{"12 34", "x", `123"onclick`, "123456789@outro"} {
		if l := rustDeskLink(ruim, cfg); l != "" {
			t.Errorf("link com ID %q: %s", ruim, l)
		}
	}
	if l := rustDeskLink("123456789", protocol.RemoteAccess{Server: "rd x", Key: cfg.Key}); l != "" {
		t.Errorf("link com servidor inválido: %s", l)
	}

	// A senha temporária: 12 caracteres do alfabeto sem os que se confundem; sem repetir.
	vistas := map[string]bool{}
	for range 200 {
		pw, err := newUnattendedPassword()
		if err != nil || len(pw) != 12 || strings.Trim(pw, unattendedAlphabet) != "" || strings.ContainsAny(pw, "0O1lI") || vistas[pw] {
			t.Fatalf("senha %q: %v", pw, err)
		}
		vistas[pw] = true
	}

	// Pronto: configurado, com ID, no servidor esperado (o de dentro, ou o do relé fora da rede).
	rede := protocol.RemoteAccess{Server: "rd.exemplo.local", Key: cfg.Key, Relay: "203.0.113.10"}
	agora := time.Now()
	for nome, c := range map[string]struct {
		st *protocol.RemoteAccessState
		ok bool
	}{
		"dentro":          {&protocol.RemoteAccessState{Configured: true, ID: "123456789", Server: "rd.exemplo.local", CheckedAt: agora}, true},
		"pelo relé":       {&protocol.RemoteAccessState{Configured: true, ID: "123456789", Server: "203.0.113.10", ViaRelay: true, CheckedAt: agora}, true},
		"relé sem marcar": {&protocol.RemoteAccessState{Configured: true, ID: "123456789", Server: "203.0.113.10", CheckedAt: agora}, false},
		"outro servidor":  {&protocol.RemoteAccessState{Configured: true, ID: "123456789", Server: "rs-antigo", CheckedAt: agora}, false},
		"sem ID":          {&protocol.RemoteAccessState{Configured: true, Server: "rd.exemplo.local", CheckedAt: agora}, false},
		"não configurado": {&protocol.RemoteAccessState{ID: "123456789", Server: "rd.exemplo.local", CheckedAt: agora}, false},
		"sem estado":      {nil, false},
	} {
		if remoteReady(c.st, rede) != c.ok {
			t.Errorf("%s: esperado %v", nome, c.ok)
		}
	}
	semRele := rede
	semRele.Relay = ""
	if remoteReady(&protocol.RemoteAccessState{Configured: true, ID: "123456789", Server: "", ViaRelay: true}, semRele) {
		t.Error("pelo relé sem relé configurado")
	}
}

func TestResultadoDaConferenciaPelaURL(t *testing.T) {
	h := strings.Repeat("ab", 32)
	ok := auditIntegrityOf(url.Values{"integridade": {"ok"}, "corrente": {"10"}, "primeiro": {"3"}, "ultimo": {"12"}, "hash": {h}})
	if ok == nil || !ok.OK || ok.Chained != 10 || ok.FirstID != 3 || ok.LastID != 12 || ok.LastHash != h {
		t.Fatalf("ok: %+v", ok)
	}
	q := auditIntegrityOf(url.Values{"integridade": {"apagado"}, "quebra": {"7"}, "hash": {"<script>"}})
	if q == nil || q.OK || q.BrokenID != 7 || !strings.Contains(q.Problem, "apagado") || q.LastHash != "" {
		t.Fatalf("quebrada: %+v", q)
	}
	for _, k := range []string{"", "talvez", "<b>"} {
		if auditIntegrityOf(url.Values{"integridade": {k}}) != nil {
			t.Errorf("%q virou resultado", k)
		}
	}
}
