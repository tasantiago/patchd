package api_test

import (
	"context"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/tasantiago/patchd/internal/store"
)

// "Conferir a integridade" na aba Auditoria: só o admin; o resultado volta à aba e fica na
// própria trilha; um resultado de quebra aparece em destaque; valores inventados na URL não.
func TestConferirIntegridadeDaAuditoria(t *testing.T) {
	h, st, _ := ambientePaginas(t)
	ctx := context.Background()
	_ = st.RecordAudit(ctx, store.AuditEvent{Username: "thyago", Action: "patch.aprovar"})
	if r := pagina(h, "POST", "/painel/configuracao/auditoria/conferir", sessaoTeste, url.Values{}); r.Code != http.StatusForbidden {
		t.Fatalf("leitura conferiu: %d", r.Code)
	}
	r := pagina(h, "POST", "/painel/configuracao/auditoria/conferir", sessaoAdmin, url.Values{})
	l := local(r)
	if r.Code != http.StatusSeeOther || !strings.Contains(l, "integridade=ok") || !strings.Contains(l, "aba=auditoria") {
		t.Fatalf("conferir: %d %s", r.Code, l)
	}
	l, _, _ = strings.Cut(l, "#") // o navegador não manda o fragmento
	b := pagina(h, "GET", l, sessaoAdmin, nil).Body.String()
	u, _ := url.Parse(l)
	quer := "Trilha íntegra: " + u.Query().Get("corrente") + " evento(s) encadeado(s), do 1 ao " + u.Query().Get("ultimo")
	if u.Query().Get("ultimo") == "0" || !strings.Contains(b, quer) || !strings.Contains(b, "Conferir a integridade") {
		t.Fatal("resultado da conferência não aparece")
	}
	ev, _ := st.AuditEvents(ctx, store.AuditFilter{Action: "auditoria.conferir"})
	if len(ev) != 1 || !strings.Contains(ev[0].Detail, "íntegra") {
		t.Fatalf("auditoria da conferência: %+v", ev)
	}
	if b := pagina(h, "GET", "/painel/configuracao?aba=auditoria&integridade=alterado&quebra=7&corrente=6", sessaoAdmin, nil).Body.String(); !strings.Contains(b, "Trilha QUEBRADA no evento 7") {
		t.Error("quebra sem destaque")
	}
	b = pagina(h, "GET", "/painel/configuracao?aba=auditoria&integridade=%3Cscript%3E&hash=%3Cb%3E", sessaoAdmin, nil).Body.String()
	if strings.Contains(b, "Trilha íntegra") || strings.Contains(b, "QUEBRADA") || strings.Contains(b, "<b>") {
		t.Error("valor inventado na URL apareceu")
	}
	if b := pagina(h, "GET", "/painel/configuracao?aba=auditoria", sessaoTeste, nil).Body.String(); strings.Contains(b, "auditoria/conferir") {
		t.Error("leitura vê o botão")
	}
}
