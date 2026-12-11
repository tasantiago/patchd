package api_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/api"
	"github.com/tasantiago/patchd/internal/identity"
	"github.com/tasantiago/patchd/internal/jobs"
	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/store"
	"github.com/tasantiago/patchd/internal/thirdparty"
)

// A sugestão de programa pela API do agente: gravada com quem sugeriu, na auditoria, de volta
// na loja do usuário (e só na dele); repetida e sugestões demais não gravam; texto fora do
// formato é recusado; sem o autoatendimento, 503.
func TestSugestaoDeProgramaPeloAgente(t *testing.T) {
	m, _ := thirdparty.Default()
	_, priv, _ := jobs.GenerateKey()
	h, st, _ := ambientePaginas(t, api.WithJobKey(priv), api.WithContent(t.TempDir(), nil), api.WithThirdPartyManifest(thirdparty.NewLive(m)))
	ctx := context.Background()
	tok, hash := identity.NewSecret(identity.EnrollmentPrefix)
	_, _ = st.CreateEnrollmentToken(ctx, hash, "teste", time.Now().Add(time.Hour), 1)
	maq := registra(t, h, tok)
	_, _ = st.SaveInventory(ctx, maq.MachineID, protocol.InventoryReport{SchemaVersion: 1, Hash: "w",
		OS: protocol.OSInfo{ID: "windows", Name: "Windows 11 Pro", Arch: "amd64"}})

	sugere := func(conta, nome, detalhe string) (int, protocol.SelfServiceResponse) {
		t.Helper()
		body, _ := json.Marshal(protocol.SelfServiceSuggestion{SelfServiceUser: protocol.SelfServiceUser{Account: conta, Groups: []string{}},
			Name: nome, Detail: detalhe})
		r := envia(h, "POST", protocol.SelfServiceSuggestPath, maq.Credential, body)
		var resp protocol.SelfServiceResponse
		_ = json.Unmarshal(r.Body.Bytes(), &resp)
		return r.Code, resp
	}
	loja := func(conta string) protocol.SelfServiceCatalog {
		t.Helper()
		body, _ := json.Marshal(protocol.SelfServiceUser{Account: conta, Groups: []string{}})
		r := envia(h, "POST", protocol.SelfServiceCatalogPath, maq.Credential, body)
		if r.Code != http.StatusOK {
			t.Fatalf("loja: %d %s", r.Code, r.Body)
		}
		var c protocol.SelfServiceCatalog
		_ = json.Unmarshal(r.Body.Bytes(), &c)
		return c
	}

	if r := envia(h, "POST", protocol.SelfServiceSuggestPath, "", []byte(`{"account":"x","groups":[],"name":"abc"}`)); r.Code != http.StatusUnauthorized {
		t.Errorf("sem credencial: %d", r.Code)
	}
	// Espaços das pontas e repetidos saem; o CRLF do formulário vira LF.
	code, resp := sugere(`EXEMPLO\ana`, "  Editor   de Diagramas ", "Para os fluxos\r\ndo setor.  ")
	if code != http.StatusOK || resp.Status != protocol.SelfServiceSuggested || resp.SuggestionID == 0 || !strings.Contains(resp.Message, "Editor de Diagramas") {
		t.Fatalf("sugestão: %d %+v", code, resp)
	}
	s, ok, _ := st.SelfServiceSuggestionByID(ctx, resp.SuggestionID)
	if !ok || s.Name != "Editor de Diagramas" || s.Detail != "Para os fluxos\ndo setor." || s.Account != `EXEMPLO\ana` || s.MachineID != maq.MachineID {
		t.Errorf("gravada: %+v", s)
	}
	if ev, _ := st.AuditEvents(ctx, store.AuditFilter{Action: "autoatendimento.sugestao"}); len(ev) != 1 || ev[0].Username != `EXEMPLO\ana` ||
		ev[0].Target != maq.MachineID || !strings.Contains(ev[0].Detail, "Editor de Diagramas") {
		t.Errorf("auditoria: %+v", ev)
	}
	// A loja traz as sugestões da conta, e só as dela.
	if c := loja(`exemplo\ANA`); len(c.Suggestions) != 1 || c.Suggestions[0].State != protocol.SuggestionNew || c.Suggestions[0].Name != "Editor de Diagramas" {
		t.Errorf("loja da ana: %+v", c.Suggestions)
	}
	if c := loja(`EXEMPLO\bia`); len(c.Suggestions) != 0 {
		t.Errorf("loja da bia: %+v", c.Suggestions)
	}
	// Repetida (sem diferenciar maiúsculas) não grava.
	if code, resp := sugere(`EXEMPLO\ana`, "EDITOR DE DIAGRAMAS", ""); code != http.StatusOK || resp.Status != protocol.SelfServiceRefused ||
		resp.SuggestionID != 0 || !strings.Contains(resp.Message, "já sugeriu") {
		t.Errorf("repetida: %d %+v", code, resp)
	}
	// Até MaxOpenSuggestions sem resposta final; respondida libera a vaga.
	for i := 2; i <= protocol.MaxOpenSuggestions; i++ {
		if _, resp := sugere(`EXEMPLO\ana`, fmt.Sprintf("Programa %d", i), ""); resp.Status != protocol.SelfServiceSuggested {
			t.Fatalf("sugestão %d: %+v", i, resp)
		}
	}
	if _, resp := sugere(`EXEMPLO\ana`, "Mais um", ""); resp.Status != protocol.SelfServiceRefused || !strings.Contains(resp.Message, "esperando") {
		t.Errorf("sugestões demais: %+v", resp)
	}
	if _, resp := sugere(`EXEMPLO\bia`, "Mais um", ""); resp.Status != protocol.SelfServiceSuggested {
		t.Errorf("a bia tem as vagas dela: %+v", resp)
	}
	_ = st.AnswerSelfServiceSuggestion(ctx, 1, protocol.SuggestionRefused, "thyago", "Já temos outro editor na loja.", time.Now())
	if _, resp := sugere(`EXEMPLO\ana`, "Mais um", ""); resp.Status != protocol.SelfServiceSuggested {
		t.Errorf("depois da resposta: %+v", resp)
	}
	if c := loja(`EXEMPLO\ana`); len(c.Suggestions) != protocol.MaxOpenSuggestions+1 ||
		c.Suggestions[len(c.Suggestions)-1].Note != "Já temos outro editor na loja." || c.Suggestions[len(c.Suggestions)-1].AnsweredAt == nil {
		t.Errorf("loja com a resposta: %+v", c.Suggestions)
	}
	// Fora do formato: 400, nada gravado.
	for nome, c := range map[string][2]string{
		"nome curto":       {"x", ""},
		"nome longo":       {strings.Repeat("ç", protocol.MaxSuggestionName+1), ""},
		"nome só espaços":  {"  \t  ", ""},
		"detalhe longo":    {"Editor novo", strings.Repeat("a", protocol.MaxSuggestionDetail+1)},
		"controle":         {"Editor\x07novo", ""},
		"invisível":        {"Editor\u200bnovo", ""},
		"detalhe controle": {"Editor novo", "linha\x00"},
	} {
		if code, _ := sugere(`EXEMPLO\caio`, c[0], c[1]); code != http.StatusBadRequest {
			t.Errorf("%s: %d", nome, code)
		}
	}
	// 100 caracteres acentuados passam (a conta é em caracteres, como o formulário).
	if code, resp := sugere(`EXEMPLO\caio`, strings.Repeat("ç", protocol.MaxSuggestionName), ""); code != http.StatusOK || resp.Status != protocol.SelfServiceSuggested {
		t.Errorf("100 caracteres: %d %+v", code, resp)
	}
	if l, _ := st.SelfServiceSuggestions(ctx, store.SuggestionFilter{Account: `EXEMPLO\caio`}); len(l) != 1 {
		t.Errorf("do caio: %+v", l)
	}

	// O teto por máquina: contas diferentes (a conta é a que o agente declara) não passam dele.
	abertas := 0
	l, _ := st.SelfServiceSuggestions(ctx, store.SuggestionFilter{Open: true, Limit: 500})
	for _, x := range l {
		if x.MachineID == maq.MachineID {
			abertas++
		}
	}
	for i := abertas; i < protocol.MaxOpenSuggestionsPerMachine; i++ {
		if _, resp := sugere(fmt.Sprintf(`EXEMPLO\conta%d`, i), "Programa X", ""); resp.Status != protocol.SelfServiceSuggested {
			t.Fatalf("sugestão %d da máquina: %+v", i, resp)
		}
	}
	if _, resp := sugere(`EXEMPLO\conta-nova`, "Programa X", ""); resp.Status != protocol.SelfServiceRefused || !strings.Contains(resp.Message, "Este computador") {
		t.Errorf("acima do teto da máquina: %+v", resp)
	}

	// Sem o autoatendimento (sem as regras de terceiros): 503.
	h2, st2, _ := ambientePaginas(t)
	tok2, hash2 := identity.NewSecret(identity.EnrollmentPrefix)
	_, _ = st2.CreateEnrollmentToken(ctx, hash2, "teste", time.Now().Add(time.Hour), 1)
	maq2 := registra(t, h2, tok2)
	body, _ := json.Marshal(protocol.SelfServiceSuggestion{SelfServiceUser: protocol.SelfServiceUser{Account: `EXEMPLO\ana`, Groups: []string{}}, Name: "Editor"})
	if r := envia(h2, "POST", protocol.SelfServiceSuggestPath, maq2.Credential, body); r.Code != http.StatusServiceUnavailable {
		t.Errorf("desligado: %d %s", r.Code, r.Body)
	}
}
