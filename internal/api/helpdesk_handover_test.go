package api_test

import (
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/helpdesk"
	"github.com/tasantiago/patchd/internal/panel"
	"github.com/tasantiago/patchd/internal/protocol"
)

func TestPassarPedidoAoColega(t *testing.T) {
	ctx := t.Context()
	h, st, _ := ambientePaginas(t)
	abreSessaoDe(t, st, sessaoN1, "bia.lima", panel.RoleSupport)
	for n, perfil := range map[string]string{"bia.lima": panel.RoleSupport, "caio.reis": panel.RoleSupport, "dora": panel.RoleRead} {
		if err := st.CreatePanelUser(ctx, panel.User{Name: n, Role: perfil, PasswordHash: "x"}); err != nil {
			t.Fatal(err)
		}
	}
	cria := func(com string) int64 {
		t.Helper()
		id, err := st.CreateHelpTicket(ctx, helpdesk.Ticket{Account: `EXEMPLO\ana`, Person: "Ana Souza", MachineID: maqWin, Category: "impressora", Text: "não imprime", CreatedAt: time.Now()})
		if err != nil {
			t.Fatal(err)
		}
		if com != "" {
			x, _, _, _ := st.HelpTicket(ctx, id)
			n, ev, err := helpdesk.Apply(x, helpdesk.Take, com, "", time.Now())
			if err != nil || st.SaveHelpTicket(ctx, n, ev) != nil {
				t.Fatal(err)
			}
		}
		return id
	}
	const fila = "/painel/atendimento"
	ver := func(u string) string {
		t.Helper()
		r := pagina(h, "GET", u, sessaoN1, nil)
		if r.Code != http.StatusOK {
			t.Fatalf("%s: %d", u, r.Code)
		}
		return r.Body.String()
	}
	um := cria("bia.lima")
	cria("eva.ad")         // do AD, sem conta local: aparece porque atendeu
	doDora := cria("dora") // a conta local virou só leitura: não aparece
	b := ver(fmt.Sprintf("%s/%d", fila, um))
	for _, quer := range []string{"<option>caio.reis</option>", "<option>eva.ad</option>"} {
		if !strings.Contains(b, quer) {
			t.Errorf("sem %s", quer)
		}
	}
	if strings.Contains(b, "<option>dora</option>") || strings.Contains(b, "<option>bia.lima</option>") {
		t.Error("quem não atende, e eu mesma, ficam de fora")
	}
	passa := func(sessao string, id int64, para, texto string) (int, string) {
		r := pagina(h, "POST", fmt.Sprintf("%s/%d/passar", fila, id), sessao, url.Values{"para": {para}, "texto": {texto}})
		loc, _ := url.QueryUnescape(r.Header().Get("Location"))
		return r.Code, loc
	}
	if n, _ := passa(sessaoTeste, um, "caio.reis", ""); n != http.StatusForbidden {
		t.Errorf("o leitor passou: %d", n)
	}
	for para, quer := range map[string]string{"": "escolha para quem", "dora": "não está entre", "ninguem": "não está entre"} {
		if _, loc := passa(sessaoN1, um, para, ""); !strings.Contains(loc, quer) {
			t.Errorf("%q: %s", para, loc)
		}
	}
	if n, _ := passa(sessaoN1, 999, "caio.reis", ""); n != http.StatusSeeOther {
		t.Errorf("inexistente: %d", n)
	}
	if n, loc := passa(sessaoN1, um, "CAIO.reis", "falta o <toner>"); n != http.StatusSeeOther || !strings.HasSuffix(loc, "feito=1") {
		t.Fatalf("%d %s", n, loc)
	}
	x, evs, _, _ := st.HelpTicket(ctx, um)
	if e := evs[len(evs)-1]; x.Assigned != "caio.reis" || x.State != protocol.HelpAttending || e.Kind != helpdesk.Handover || e.Public || e.By != "bia.lima" {
		t.Errorf("%+v %+v", x, e)
	}
	if b := ver(fmt.Sprintf("%s/%d", fila, um)); !strings.Contains(b, "passou o pedido") || !strings.Contains(b, "falta o &lt;toner&gt;") || strings.Contains(b, "<option>caio.reis</option>") {
		t.Error("a página depois de passar")
	}

	// O fim do turno: todos os meus, de uma vez.
	if b := ver(fila + "?ver=meus"); strings.Contains(b, "Passar os meus") {
		t.Error("sem pedidos meus, sem o botão")
	}
	dois, tres := cria("bia.lima"), cria("bia.lima")
	todos := fmt.Sprintf("%s/lote?id=%d&id=%d&acao=passar", fila, dois, tres)
	if b := ver(fila + "?ver=meus"); !strings.Contains(strings.ReplaceAll(b, "&amp;", "&"), `href="`+todos+`"`) && !strings.Contains(strings.ReplaceAll(b, "&amp;", "&"), fmt.Sprintf(`lote?id=%d&id=%d&acao=passar"`, tres, dois)) {
		t.Errorf("sem o botão:\n%s", b)
	}
	if b := ver(todos); strings.Count(b, `name="id"`) != 2 || !strings.Contains(b, `value="passar" required checked`) || !strings.Contains(b, `<option>caio.reis</option>`) {
		t.Errorf("o lote:\n%s", b)
	}
	lote := func(para string) (int, string) {
		r := pagina(h, "POST", fila+"/lote", sessaoN1, url.Values{"id": {fmt.Sprint(dois), fmt.Sprint(tres), fmt.Sprint(um)}, "acao": {helpdesk.Handover}, "texto": {"volto dia 2, {nome}"}, "para": {para}})
		return r.Code, r.Body.String()
	}
	if n, b := lote(""); n != http.StatusUnprocessableEntity || !strings.Contains(b, "escolha para quem passar") {
		t.Errorf("sem dizer a quem: %d", n)
	}
	// O que já era dele fica de fora, com o motivo; os outros vão.
	if n, b := lote("caio.reis"); n != http.StatusUnprocessableEntity || !strings.Contains(b, "Feito em 2.") || !strings.Contains(b, "já está com caio.reis") || !strings.Contains(b, "<option selected>caio.reis</option>") {
		t.Errorf("%d\n%s", n, b)
	}
	for _, id := range []int64{dois, tres} {
		x, evs, _, _ := st.HelpTicket(ctx, id)
		if e := evs[len(evs)-1]; x.Assigned != "caio.reis" || e.Text != "Para caio.reis.\nvolto dia 2, {nome}" {
			t.Errorf("%d: %+v %+v", id, x, e)
		}
	}
	if x, _, _, _ := st.HelpTicket(ctx, doDora); x.Assigned != "dora" {
		t.Error("o dos outros não muda")
	}
}
