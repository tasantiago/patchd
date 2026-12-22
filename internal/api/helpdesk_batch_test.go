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
	"github.com/tasantiago/patchd/internal/store"
)

// A pane que gerou vários pedidos: marcar, responder e resolver de uma vez, com o nome de cada pessoa; o que
// não dá volta com o motivo; o leitor não faz.
func TestVariosPedidosDeUmaVez(t *testing.T) {
	ctx := t.Context()
	h, st, _ := ambientePaginas(t)
	abreSessaoDe(t, st, sessaoN1, "bia.lima", panel.RoleSupport)
	for i, nome := range []string{"Ana Souza", "Caio Reis", "Dora Alves", "Eva Lins"} {
		if _, err := st.CreateHelpTicket(ctx, helpdesk.Ticket{Account: fmt.Sprintf(`EXEMPLO\p%d`, i), Person: nome, MachineID: maqWin, Category: "impressora", Text: "não <imprime>", CreatedAt: time.Now()}); err != nil {
			t.Fatal(err)
		}
	}
	const fila, lote = "/painel/atendimento", "/painel/atendimento/lote"
	ver := func(u, sessao string) string {
		t.Helper()
		r := pagina(h, "GET", u, sessao, nil)
		if r.Code != http.StatusOK {
			t.Fatalf("%s: %d", u, r.Code)
		}
		return r.Body.String()
	}
	b := ver(fila, sessaoN1)
	if strings.Contains(b, `name="id"`) || !strings.Contains(b, `href="/painel/atendimento?marcar=1`) || !strings.Contains(b, `http-equiv="refresh"`) {
		t.Error("a fila normal: sem caixas, com o botão, e se atualiza")
	}
	if b := ver(fila+"?marcar=1", sessaoN1); strings.Count(b, `name="id"`) != 4 || strings.Contains(b, `http-equiv="refresh"`) {
		t.Error("marcando: quatro caixas, e a página não se atualiza sozinha")
	}
	if b := ver(fila+"?marcar=1", sessaoTeste); strings.Contains(b, `name="id"`) || strings.Contains(b, "Responder a vários") {
		t.Error("o leitor não marca")
	}
	if b := ver(lote+"?id=1&id=2&id=2&id=x&id=99&resposta=-2", sessaoN1); strings.Count(b, `name="id"`) != 2 || !strings.Contains(b, "não &lt;imprime&gt;") || !strings.Contains(b, "Olá, {nome}. Fizemos um ajuste") || !strings.Contains(b, "1 dos escolhidos") {
		t.Errorf("a página do lote:\n%s", b)
	}
	if b := ver(lote, sessaoN1); !strings.Contains(b, "Nenhum pedido aberto entre os escolhidos") {
		t.Error("sem escolhidos")
	}
	manda := func(sessao, acao, texto string, ids ...string) (int, string, string) {
		r := pagina(h, "POST", lote, sessao, url.Values{"id": ids, "acao": {acao}, "texto": {texto}})
		return r.Code, r.Header().Get("Location"), r.Body.String()
	}
	for nome, c := range map[string][]string{"sem texto": {"responder", " ", "1"}, "ação de fora": {"encaminhar", "texto", "1"}, "ninguém": {"responder", "texto"}} {
		if n, _, b := manda(sessaoN1, c[0], c[1], c[2:]...); n != http.StatusUnprocessableEntity || !strings.Contains(b, "Nada foi feito") {
			t.Errorf("%s: %d", nome, n)
		}
	}
	if n, _, _ := manda(sessaoTeste, helpdesk.Reply, "oi", "1"); n != http.StatusForbidden {
		t.Errorf("o leitor respondeu: %d", n)
	}
	if n, loc, _ := manda(sessaoN1, helpdesk.Reply, "Olá, {nome}. Estamos vendo.", "1", "2", "3"); n != http.StatusSeeOther || loc != fila+"?lote=3" {
		t.Fatalf("%d %s", n, loc)
	}
	if b := ver(fila+"?lote=3", sessaoN1); !strings.Contains(b, "Feito em 3 pedido(s).") {
		t.Error("sem dizer que deu certo")
	}
	for id, nome := range map[int64]string{1: "Ana", 2: "Caio", 3: "Dora"} {
		x, evs, _, _ := st.HelpTicket(ctx, id)
		if e := evs[len(evs)-1]; x.Assigned != "bia.lima" || e.Text != "Olá, "+nome+". Estamos vendo." || !e.Public {
			t.Errorf("%d: %+v %+v", id, x, e)
		}
	}
	// Alguém encerrou um no meio: os outros se resolvem, e ele volta com o motivo.
	x, _, _, _ := st.HelpTicket(ctx, 2)
	x, ev, _ := helpdesk.CancelByUser(x, time.Now())
	_ = st.SaveHelpTicket(ctx, x, ev)
	n, _, b := manda(sessaoN1, helpdesk.Resolve, "O servidor voltou", "1", "2", "3")
	if n != http.StatusUnprocessableEntity || !strings.Contains(b, "Feito em 2.") || !strings.Contains(b, "nº 2</a> (já estava encerrado)") {
		t.Errorf("%d\n%s", n, b)
	}
	for id, quer := range map[int64]string{1: protocol.HelpDone, 2: protocol.HelpCancelled, 3: protocol.HelpDone, 4: protocol.HelpNew} {
		if x, _, _, _ := st.HelpTicket(ctx, id); x.State != quer {
			t.Errorf("%d: %s", id, x.State)
		}
	}
	if l, _ := st.AuditEvents(ctx, store.AuditFilter{Action: "ajuda.atender"}); len(l) != 5 {
		t.Errorf("trilha: %d", len(l))
	}
}
