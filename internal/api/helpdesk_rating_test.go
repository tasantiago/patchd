package api_test

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/tasantiago/patchd/internal/api"
	"github.com/tasantiago/patchd/internal/helpdesk"
	"github.com/tasantiago/patchd/internal/protocol"
)

// Resolvido, a pessoa diz o que achou, uma vez; aparece no pedido, na fila e nos números. O de outra pessoa,
// não.
func TestAvaliarOAtendimento(t *testing.T) {
	par := parametrosFixos{api.HelpKey: api.HelpNoDiag}
	h, st, _ := ambientePaginas(t, append(comLoja(t), api.WithSettings(par))...)
	cred := credencialDe(t, st, maqWin)
	pedeAjuda(t, h, cred, contaAna, "impressora", "não imprime")
	avalia := func(conta, nota, texto string) string {
		b, _ := json.Marshal(protocol.SelfServiceHelpClose{SelfServiceUser: protocol.SelfServiceUser{Account: conta}, ID: 1, Rating: nota, Text: texto})
		return envia(h, "POST", protocol.SelfServiceHelpClosePath, cred, b).Body.String()
	}
	ver := func(u string) string {
		t.Helper()
		r := pagina(h, "GET", u, sessaoTeste, nil)
		if r.Code != http.StatusOK {
			t.Fatalf("%s: %d", u, r.Code)
		}
		return r.Body.String()
	}
	if s := avalia(contaAna, "bom", ""); !strings.Contains(s, protocol.SelfServiceRefused) || ajudaNaCentral(t, h, cred, contaAna).Tickets[0].CanRate {
		t.Error("aberto ainda não se avalia:", s)
	}
	if b := ver("/painel/atendimento/numeros"); !strings.Contains(b, "ninguém avaliou ainda") {
		t.Error("números sem avaliação")
	}
	x, _, _, _ := st.HelpTicket(t.Context(), 1)
	n, ev, err := helpdesk.Apply(x, helpdesk.Resolve, "bia", "troquei o cabo", x.CreatedAt)
	if err != nil || st.SaveHelpTicket(t.Context(), n, ev) != nil {
		t.Fatal(err)
	}
	if !ajudaNaCentral(t, h, cred, contaAna).Tickets[0].CanRate {
		t.Error("a Central não oferece")
	}
	if s := avalia(`EXEMPLO\bia`, "ruim", ""); !strings.Contains(s, "não existe") {
		t.Error("a de outra pessoa:", s)
	}
	if s := avalia(contaAna, "nota 10", ""); !strings.Contains(s, protocol.SelfServiceRefused) {
		t.Error("nota inventada:", s)
	}
	if s := avalia(contaAna, "ruim", "demorou <muito>"); !strings.Contains(s, protocol.SelfServiceHelpRated) || !strings.Contains(s, "Não resolveu?") {
		t.Error(s)
	}
	if s := avalia(contaAna, "bom", ""); !strings.Contains(s, "Você já avaliou") {
		t.Error("duas vezes:", s)
	}
	if ajudaNaCentral(t, h, cred, contaAna).Tickets[0].CanRate {
		t.Error("a Central ainda oferece")
	}
	if b := ver("/painel/atendimento/1"); !strings.Contains(b, "a pessoa avaliou: 👎") || !strings.Contains(b, "demorou &lt;muito&gt;") {
		t.Error("no pedido")
	}
	if b := ver("/painel/atendimento?ver=encerrados"); !strings.Contains(b, ">👎</span>") {
		t.Error("na fila")
	}
	if b := ver("/painel/atendimento/numeros"); !strings.Contains(b, `<span class="kpi-val">0%</span><span class="kpi-sub">0 de 1 que responderam</span>`) {
		t.Error("nos números")
	}
}
