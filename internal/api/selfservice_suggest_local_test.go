package api_test

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/api"
	"github.com/tasantiago/patchd/internal/identity"
	"github.com/tasantiago/patchd/internal/jobs"
	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/thirdparty"
)

// No Mac e no Linux a conta vem sem domínio ("ana"): duas pessoas com a mesma conta local em
// máquinas diferentes são pessoas diferentes. As sugestões eram filtradas só pela conta, e a
// "ana" de um Mac via as sugestões (com o texto) da "ana" de outro, dividia o limite de
// sugestões abertas com ela e ouvia "Você já sugeriu" pelo que a outra sugeriu. A conta com
// domínio (EXEMPLO\ana) é a mesma pessoa em qualquer máquina e continua valendo em todas.
func TestSugestoesDeContaLocalFicamNaMaquina(t *testing.T) {
	m, _ := thirdparty.Default()
	_, priv, _ := jobs.GenerateKey()
	h, st, _ := ambientePaginas(t, api.WithJobKey(priv), api.WithContent(t.TempDir(), nil), api.WithThirdPartyManifest(thirdparty.NewLive(m)))
	ctx := context.Background()
	tok, hash := identity.NewSecret(identity.EnrollmentPrefix)
	_, _ = st.CreateEnrollmentToken(ctx, hash, "teste", time.Now().Add(time.Hour), 2)
	macA, macB := registra(t, h, tok), registra(t, h, tok)
	for _, mq := range []string{macA.MachineID, macB.MachineID} {
		_, _ = st.SaveInventory(ctx, mq, protocol.InventoryReport{SchemaVersion: 1, Hash: "m",
			OS: protocol.OSInfo{Family: "darwin", ID: "macos", Name: "macOS 26", Arch: "arm64"}})
	}
	sugere := func(cred, conta, nome string) protocol.SelfServiceResponse {
		t.Helper()
		body, _ := json.Marshal(protocol.SelfServiceSuggestion{SelfServiceUser: protocol.SelfServiceUser{Account: conta, Groups: []string{}}, Name: nome})
		r := envia(h, "POST", protocol.SelfServiceSuggestPath, cred, body)
		var resp protocol.SelfServiceResponse
		_ = json.Unmarshal(r.Body.Bytes(), &resp)
		return resp
	}
	loja := func(cred, conta string) []protocol.SelfServiceSuggestionView {
		t.Helper()
		body, _ := json.Marshal(protocol.SelfServiceUser{Account: conta, Groups: []string{}})
		r := envia(h, "POST", protocol.SelfServiceCatalogPath, cred, body)
		if r.Code != http.StatusOK {
			t.Fatalf("loja: %d %s", r.Code, r.Body)
		}
		var c protocol.SelfServiceCatalog
		_ = json.Unmarshal(r.Body.Bytes(), &c)
		return c.Suggestions
	}

	if r := sugere(macA.Credential, "ana", "Editor de Diagramas"); r.Status != protocol.SelfServiceSuggested {
		t.Fatalf("sugestão no Mac A: %+v", r)
	}
	if l := loja(macB.Credential, "ana"); len(l) != 0 {
		t.Errorf("a ana do Mac B vê a sugestão da ana do Mac A: %+v", l)
	}
	if r := sugere(macB.Credential, "ana", "Editor de Diagramas"); r.Status != protocol.SelfServiceSuggested {
		t.Errorf("a ana do Mac B não pôde sugerir o que a outra sugeriu: %+v", r)
	}
	for i := 0; i < protocol.MaxOpenSuggestions-1; i++ {
		if r := sugere(macA.Credential, "ana", "Programa "+string(rune('A'+i))); r.Status != protocol.SelfServiceSuggested {
			t.Fatalf("sugestão %d no Mac A: %+v", i, r)
		}
	}
	if r := sugere(macB.Credential, "ana", "Outro"); r.Status != protocol.SelfServiceSuggested {
		t.Errorf("o limite da ana do Mac A valeu para a do Mac B: %+v", r)
	}
	if l := loja(macA.Credential, "ana"); len(l) != protocol.MaxOpenSuggestions {
		t.Errorf("a ana do Mac A tem %d sugestões, queria %d", len(l), protocol.MaxOpenSuggestions)
	}

	// Conta de domínio: a mesma pessoa nas duas máquinas.
	if r := sugere(macA.Credential, `EXEMPLO\bia`, "Leitor de PDF"); r.Status != protocol.SelfServiceSuggested {
		t.Fatalf("sugestão da bia: %+v", r)
	}
	if l := loja(macB.Credential, `exemplo\BIA`); len(l) != 1 {
		t.Errorf("a bia não vê a própria sugestão na outra máquina: %+v", l)
	}
	if r := sugere(macB.Credential, `EXEMPLO\bia`, "leitor de pdf"); r.Status != protocol.SelfServiceRefused {
		t.Errorf("a bia repetiu a sugestão de outra máquina: %+v", r)
	}
}
