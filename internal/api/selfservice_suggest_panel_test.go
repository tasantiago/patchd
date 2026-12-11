package api_test

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"testing"

	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/store"
)

// As sugestões no painel: o cartão e o contador do menu, a resposta do admin (a recusa exige a
// nota; a resposta final não muda), a trilha e quem não é admin só vê.
func TestSugestoesDeProgramaNoPainel(t *testing.T) {
	h, st, _ := ambientePaginas(t)
	ctx := context.Background()
	_, _ = st.SaveInventory(ctx, "maq-1", protocol.InventoryReport{SchemaVersion: 1, Hash: "a", OS: protocol.OSInfo{ID: "windows", Hostname: "pc-lab-01"}})
	ana, _ := st.CreateSelfServiceSuggestion(ctx, store.SelfServiceSuggestion{MachineID: "maq-1", Account: `EXEMPLO\ana.souza`,
		Name: "Editor de <Diagramas>", Detail: "Para desenhar\nos fluxos"})
	bia, _ := st.CreateSelfServiceSuggestion(ctx, store.SelfServiceSuggestion{MachineID: "maq-1", Account: `EXEMPLO\bia`, Name: "Leitor 3D"})

	pg := pagina(h, "GET", "/painel/autoatendimento", sessaoAdmin, nil).Body.String()
	for _, quer := range []string{`id="sugestoes"`, "Editor de &lt;Diagramas&gt;", "Para desenhar\nos fluxos", "pc-lab-01", "Esperando a TI",
		`action="/painel/autoatendimento/sugestoes/1/responder"`, `<option value="recusado">Recusado</option>`, `href="#sugestoes"`,
		`title="pedidos e sugestões aguardando a TI">2</span>`} {
		if !strings.Contains(pg, quer) {
			t.Errorf("página sem %q", quer)
		}
	}
	// Quem não é admin vê, mas não responde.
	pg = pagina(h, "GET", "/painel/autoatendimento", sessaoTeste, nil).Body.String()
	if !strings.Contains(pg, "Leitor 3D") || strings.Contains(pg, "/responder") {
		t.Errorf("sem admin: a lista sem o formulário")
	}
	responde := func(cookie string, id int64, resposta, nota string, extra ...string) *http.Response {
		return pagina(h, "POST", "/painel/autoatendimento/sugestoes/"+strconv.FormatInt(id, 10)+"/responder", cookie,
			url.Values{"resposta": {resposta}, "nota": {nota}}, extra...).Result()
	}
	if r := responde(sessaoTeste, ana, protocol.SuggestionAdded, ""); r.StatusCode != http.StatusForbidden {
		t.Errorf("sem admin: %d", r.StatusCode)
	}
	if r := responde(sessaoAdmin, ana, protocol.SuggestionAdded, "", "Origin", "https://evil.example"); r.StatusCode != http.StatusForbidden {
		t.Errorf("de outra origem: %d", r.StatusCode)
	}
	// A recusa sem a nota, a resposta fora da lista e a nota longa voltam com o motivo.
	for nome, c := range map[string][2]string{
		"recusa sem nota": {protocol.SuggestionRefused, "  "},
		"fora da lista":   {"talvez", "x"},
		"de volta a nova": {protocol.SuggestionNew, ""},
		"nota longa":      {protocol.SuggestionReviewing, strings.Repeat("é", protocol.MaxSuggestionNote+1)},
	} {
		if r := responde(sessaoAdmin, ana, c[0], c[1]); r.StatusCode != http.StatusUnprocessableEntity {
			t.Errorf("%s: %d", nome, r.StatusCode)
		}
	}
	if s, _, _ := st.SelfServiceSuggestionByID(ctx, ana); s.State != protocol.SuggestionNew {
		t.Fatalf("mudou com resposta ruim: %+v", s)
	}
	// Vamos avaliar, depois incluído (400 caracteres acentuados passam); a resposta final não muda.
	if r := responde(sessaoAdmin, ana, protocol.SuggestionReviewing, "Vamos testar a licença.\r\nVolto em breve."); r.StatusCode != http.StatusSeeOther ||
		!strings.HasSuffix(r.Header.Get("Location"), "msg=sugestao#sugestoes") {
		t.Fatalf("avaliando: %d %q", r.StatusCode, r.Header.Get("Location"))
	}
	if s, _, _ := st.SelfServiceSuggestionByID(ctx, ana); s.State != protocol.SuggestionReviewing || s.Note != "Vamos testar a licença.\nVolto em breve." || s.AnsweredBy == "" {
		t.Errorf("avaliando gravado: %+v", s)
	}
	if r := responde(sessaoAdmin, ana, protocol.SuggestionAdded, strings.Repeat("é", protocol.MaxSuggestionNote)); r.StatusCode != http.StatusSeeOther {
		t.Fatalf("incluído: %d", r.StatusCode)
	}
	if r := responde(sessaoAdmin, ana, protocol.SuggestionRefused, "mudei de ideia"); r.StatusCode != http.StatusUnprocessableEntity {
		t.Errorf("depois da resposta final: %d", r.StatusCode)
	}
	if r := responde(sessaoAdmin, 999, protocol.SuggestionRefused, "x"); r.StatusCode != http.StatusNotFound {
		t.Errorf("que não existe: %d", r.StatusCode)
	}
	if r := responde(sessaoAdmin, bia, protocol.SuggestionRefused, "Fora do escopo do setor."); r.StatusCode != http.StatusSeeOther {
		t.Fatalf("recusa: %d", r.StatusCode)
	}
	ev, _ := st.AuditEvents(ctx, store.AuditFilter{Action: "autoatendimento.sugestao_resposta"})
	if len(ev) != 3 || ev[0].Target != "maq-1" || !strings.Contains(ev[0].Detail, "Leitor 3D") || !strings.Contains(ev[0].Detail, "Recusado") ||
		!strings.Contains(ev[0].Detail, `EXEMPLO\bia`) {
		t.Errorf("trilha: %+v", ev)
	}
	// Respondidas: sem formulário, com quem respondeu; o contador do menu zera.
	pg = pagina(h, "GET", "/painel/autoatendimento?msg=sugestao", sessaoAdmin, nil).Body.String()
	if strings.Contains(pg, "/responder") || !strings.Contains(pg, "Fora do escopo do setor.") || !strings.Contains(pg, "Incluído") ||
		!strings.Contains(pg, "Resposta enviada") || strings.Contains(pg, `title="pedidos e sugestões aguardando a TI"`) {
		t.Errorf("depois das respostas:\n%s", pg)
	}
}
