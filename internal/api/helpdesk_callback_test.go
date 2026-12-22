package api_test

import (
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/api"
	"github.com/tasantiago/patchd/internal/helpdesk"
	"github.com/tasantiago/patchd/internal/panel"
	"github.com/tasantiago/patchd/internal/protocol"
)

// O retorno combinado: o pedido vai para o fim da fila, a pessoa vê a data, e na hora ele volta para a frente.
func TestRetornoCombinadoNoPainel(t *testing.T) {
	ctx := t.Context()
	par := parametrosFixos{api.HelpKey: api.HelpNoDiag}
	h, st, _ := ambientePaginas(t, append(comLoja(t), api.WithSettings(par))...)
	cred := credencialDe(t, st, maqWin)
	abreSessaoDe(t, st, sessaoN1, "bia.lima", panel.RoleSupport)
	const fila = "/painel/atendimento"
	pedeAjuda(t, h, cred, contaAna, "impressora", "primeiro pedido")
	pedeAjuda(t, h, cred, contaAna, "internet", "segundo pedido")
	ver := func(u string) string {
		t.Helper()
		r := pagina(h, "GET", u, sessaoN1, nil)
		if r.Code != http.StatusOK {
			t.Fatalf("%s: %d", u, r.Code)
		}
		return r.Body.String()
	}
	marca := func(sessao string, v url.Values) (int, string) {
		r := pagina(h, "POST", fila+"/1/retorno", sessao, v)
		loc, _ := url.QueryUnescape(r.Header().Get("Location"))
		return r.Code, loc
	}
	if n, _ := marca(sessaoTeste, url.Values{"em": {"1h"}}); n != http.StatusForbidden {
		t.Errorf("o leitor marcou: %d", n)
	}
	for _, v := range []url.Values{{}, {"em": {"hora"}, "hora": {"ontem"}}, {"em": {"hora"}, "hora": {"2020-01-01T10:00"}}, {"em": {"tirar"}}} {
		if _, loc := marca(sessaoN1, v); !strings.Contains(loc, "erro=") {
			t.Errorf("%v: %s", v, loc)
		}
	}
	if n, loc := marca(sessaoN1, url.Values{"em": {"amanha"}, "texto": {"Passo aí <cedo>"}}); n != http.StatusSeeOther || !strings.HasSuffix(loc, "feito=1") {
		t.Fatalf("%d %s", n, loc)
	}
	b := ver(fila)
	if i, j := strings.Index(b, "primeiro pedido"), strings.Index(b, "segundo pedido"); i < 0 || j < 0 || i < j || !strings.Contains(b, "retorno amanhã às 09:00") {
		t.Errorf("o combinado vai para o fim: %d %d", i, j)
	}
	if b := ver(fila + "?ver=retornos"); !strings.Contains(b, "primeiro pedido") || strings.Contains(b, "segundo pedido") {
		t.Error("a aba dos retornos")
	}
	if b := ver(fila + "/1"); !strings.Contains(b, "Retorno combinado para <b>amanhã às 09:00</b>") || !strings.Contains(b, "Passo aí &lt;cedo&gt;") || !strings.Contains(b, `value="tirar"`) {
		t.Error("a página do pedido")
	}
	c := ajudaNaCentral(t, h, cred, contaAna)
	i := 0
	for i < len(c.Tickets) && c.Tickets[i].ID != 1 {
		i++
	}
	if tk := c.Tickets[i]; tk.State != protocol.HelpAttending || tk.By != "bia.lima" || !strings.HasPrefix(tk.Reply, "Retorno combinado para ") || !strings.Contains(tk.Reply, "às 09:00.\nPasso aí <cedo>") {
		t.Errorf("na Central: %+v", tk)
	}
	// Chegou a hora: volta para a frente, e conta no menu.
	x, _, _, _ := st.HelpTicket(ctx, 1)
	passou := time.Now().Add(-time.Minute)
	x.ReturnAt = &passou
	if err := st.SaveHelpTicket(ctx, x, helpdesk.Event{TicketID: 1, At: passou, By: "bia.lima", Kind: helpdesk.Note, Text: "teste"}); err != nil {
		t.Fatal(err)
	}
	b = ver(fila)
	if strings.Index(b, "primeiro pedido") > strings.Index(b, "segundo pedido") || !strings.Contains(b, "retornar agora") {
		t.Error("na hora, vem antes de quem espera")
	}
	if b := ver(fila + "/1"); !strings.Contains(b, "Hora do retorno combinado") {
		t.Error("a página não diz que chegou a hora")
	}
	pagina(h, "POST", fila+"/1/acao", sessaoN1, url.Values{"acao": {helpdesk.Reply}, "texto": {"Falei com a Ana"}})
	if x, _, _, _ := st.HelpTicket(ctx, 1); x.ReturnAt != nil {
		t.Error("respondido depois da hora: o retorno foi feito")
	}
}
