package api_test

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/helpdesk"
	"github.com/tasantiago/patchd/internal/panel"
)

// Os números do atendimento: o período escolhido, a comparação com o anterior, quem resolveu só para o
// admin, e o CSV sem o texto nem quem pediu.
func TestNumerosDoAtendimento(t *testing.T) {
	h, st, _ := ambientePaginas(t)
	abreSessaoDe(t, st, sessaoN1, "bia.lima", panel.RoleSupport)
	ctx := t.Context()
	agora := time.Now()
	abre := func(assunto string, ha time.Duration, faz func(helpdesk.Ticket)) {
		t.Helper()
		id, err := st.CreateHelpTicket(ctx, helpdesk.Ticket{MachineID: maqDiag, Account: `EXEMPLO\ana.souza`, Person: "Ana Souza", Category: assunto, Text: "segredo <x>", CreatedAt: agora.Add(-ha)})
		if err != nil {
			t.Fatal(err)
		}
		x, _, _, _ := st.HelpTicket(ctx, id)
		if faz != nil {
			faz(x)
		}
	}
	aplica := func(x helpdesk.Ticket, acao, quem, texto string, quando time.Time) helpdesk.Ticket {
		t.Helper()
		x, _, _, _ = st.HelpTicket(ctx, x.ID)
		n, ev, err := helpdesk.Apply(x, acao, quem, texto, quando)
		if err != nil || st.SaveHelpTicket(ctx, n, ev) != nil {
			t.Fatal(acao, err)
		}
		return n
	}
	const pag = "/painel/atendimento/numeros"
	ver := func(u, sessao string) string {
		t.Helper()
		r := pagina(h, "GET", u, sessao, nil)
		if r.Code != http.StatusOK {
			t.Fatalf("%s: %d", u, r.Code)
		}
		return r.Body.String()
	}
	if b := ver(pag, sessaoN1); !strings.Contains(b, "Nenhum pedido no período") {
		t.Error("vazio")
	}
	abre("impressora", 2*time.Hour, func(x helpdesk.Ticket) {
		aplica(x, helpdesk.Take, "bia", "", agora.Add(-110*time.Minute))
		aplica(x, helpdesk.Escalate, "bia", "sem toner", agora.Add(-100*time.Minute))
		aplica(x, helpdesk.Resolve, "caio", "Troquei o toner", agora.Add(-time.Hour))
	})
	abre("internet", 10*24*time.Hour, nil)
	abre("internet", 40*24*time.Hour, nil)

	b := ver(pag, sessaoAdmin) // 30 dias
	for _, quer := range []string{`<span class="kpi-val">2</span><span class="kpi-sub">1 a mais que no período anterior</span>`, `<span class="kpi-val">10 min</span><span class="kpi-sub">50% dos pedidos em até uma hora</span>`,
		`<span class="kpi-val">1 h 0 min</span>`, `<span class="kpi-rot">Ficaram no N1</span><span class="kpi-val">50%</span>`, "Quem resolveu", "<td>caio</td>", `class="ativa" aria-current="page">30 dias`} {
		if !strings.Contains(b, quer) {
			t.Errorf("sem %q", quer)
		}
	}
	if strings.Contains(b, "segredo") || strings.Contains(b, "Ana Souza") {
		t.Error("o texto e a pessoa não entram")
	}
	if b := ver(pag+"?dias=7", sessaoN1); !strings.Contains(b, `<span class="kpi-rot">Pedidos</span><span class="kpi-val">1</span>`) || strings.Contains(b, "caio") {
		t.Error("7 dias, sem os nomes para o N1")
	}
	if b := ver(pag+"?dias=9999", sessaoTeste); !strings.Contains(b, `aria-current="page">30 dias`) {
		t.Error("período fora da lista: 30 dias")
	}
	csv := func(sessao string) *httptest.ResponseRecorder {
		return pagina(h, "GET", pag+".csv?dias=90", sessao, nil)
	}
	c := csv(sessaoAdmin).Body.String()
	if strings.Count(strings.TrimSpace(c), "\n") != 3 || !strings.Contains(c, ";encerrado_por") || !strings.Contains(c, ";sim;não;10;60;vm;") || !strings.Contains(c, ";caio") {
		t.Errorf("CSV:\n%s", c)
	}
	if c := csv(sessaoN1).Body.String(); strings.Contains(c, "caio") || strings.Contains(c, "segredo") || strings.Contains(c, "ana.souza") {
		t.Errorf("CSV do N1:\n%s", c)
	}
	if b := ver("/painel/atendimento", sessaoTeste); !strings.Contains(b, `href="/painel/atendimento/numeros"`) {
		t.Error("sem o link na fila")
	}
}
