package api_test

import (
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/tasantiago/patchd/internal/api"
	"github.com/tasantiago/patchd/internal/helpdesk"
	"github.com/tasantiago/patchd/internal/panel"
	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/store"
)

// A pessoa liga: acha pelo nome, abre com o computador dela e o diagnóstico, já com quem atendeu; resolvido na
// ligação; sem computador; conta de outro computador não entra; o leitor não abre.
func TestPedidoPorTelefone(t *testing.T) {
	ctx := t.Context()
	h, st, _ := ambientePaginas(t, append(comLoja(t), api.WithSettings(parametrosFixos{api.HelpKey: api.HelpNoDiag}))...)
	abreSessaoDe(t, st, sessaoN1, "bia.lima", panel.RoleSupport)
	ehWindows(t, st, maqWin)
	_ = st.SetMachineCapabilities(ctx, maqWin, []string{protocol.CapabilityDiagnose})
	if err := st.SaveHostState(ctx, maqWin, &protocol.MachineState{Users: []protocol.LoggedUser{
		{Account: contaAna, DisplayName: "Ana <Conceição> Souza", Session: protocol.SessionConsole, Active: true}}}, "192.0.2.1"); err != nil {
		t.Fatal(err)
	}
	const novo = "/painel/atendimento/novo"
	ver := func(u string) string {
		t.Helper()
		r := pagina(h, "GET", u, sessaoN1, nil)
		if r.Code != http.StatusOK {
			t.Fatalf("%s: %d", u, r.Code)
		}
		return r.Body.String()
	}
	if b := ver("/painel/atendimento"); !strings.Contains(b, `href="`+novo+`"`) {
		t.Error("sem o botão na fila")
	}
	if b := ver("/painel/maquinas/" + maqWin); !strings.Contains(b, novo+"?maquina="+maqWin) || strings.Contains(b, "/mesclar") {
		t.Error("a ficha: o N1 abre pedido e continua sem os botões do admin")
	}
	b := ver(novo + "?q=" + url.QueryEscape("souza conceicao"))
	este := novo + "?" + strings.ReplaceAll(url.Values{"maquina": {maqWin}, "conta": {contaAna}}.Encode(), "&", "&amp;")
	if !strings.Contains(b, "Ana &lt;Conceição&gt; Souza") || !strings.Contains(b, este) {
		t.Fatalf("busca pela pessoa:\n%s", b)
	}
	if b := ver(novo + "?q=192.0.2.1"); !strings.Contains(b, este) {
		t.Error("busca pelo IP")
	}
	if b := ver(novo + "?q=ninguem+assim"); !strings.Contains(b, "Ninguém com") || !strings.Contains(b, "sem=1&amp;q=ninguem%20assim") {
		t.Errorf("não achou:\n%s", b)
	}
	b = ver(novo + "?" + url.Values{"maquina": {maqWin}, "conta": {contaAna}}.Encode())
	if !strings.Contains(b, `name="diagnostico"`) || !strings.Contains(b, `name="conta" value="EXEMPLO\ana.souza"`) || strings.Contains(b, "já tem pedido aberto") {
		t.Errorf("formulário:\n%s", b)
	}
	if !strings.Contains(b, `<div class="perg perg-impressora"><p class="muted perguntar">Pergunte: <span>Qual impressora, e onde ela fica?</span>`) || strings.Contains(b, "perg-outro") {
		t.Errorf("o que perguntar:\n%s", b)
	}
	abre := func(sessao string, v url.Values) (int, string, string) {
		r := pagina(h, "POST", novo, sessao, v)
		loc, _ := url.QueryUnescape(r.Header().Get("Location"))
		return r.Code, loc, r.Body.String()
	}
	form := func(mais ...string) url.Values {
		v := url.Values{"maquina": {maqWin}, "conta": {contaAna}, "pessoa": {"Ana Souza"}, "assunto": {"impressora"}, "texto": {"não imprime"}, "contato": {"ramal 12"}}
		for i := 0; i+1 < len(mais); i += 2 {
			v.Set(mais[i], mais[i+1])
		}
		return v
	}
	// O que não serve volta com o que já foi escrito, e nada é gravado.
	for nome, v := range map[string]url.Values{"assunto": form("assunto", "apagar"), "texto": form("texto", "x"), "contato": form("contato", strings.Repeat("9", protocol.MaxHelpContact+1)),
		"feito": form("feito", "x"), "sem nome": form("maquina", "", "pessoa", " ")} {
		if c, _, b := abre(sessaoN1, v); c != http.StatusUnprocessableEntity || !strings.Contains(b, "Nada foi gravado") {
			t.Errorf("%s: %d", nome, c)
		}
	}
	if _, _, b := abre(sessaoN1, form("assunto", "")); !strings.Contains(b, "não imprime</textarea>") || !strings.Contains(b, `value="ramal 12"`) {
		t.Error("perdeu o que estava escrito")
	}
	if c, _, _ := abre(sessaoN1, form("maquina", "nao-existe")); c != http.StatusNotFound {
		t.Errorf("computador que não existe: %d", c)
	}
	if c, _, _ := abre(sessaoTeste, form()); c != http.StatusForbidden {
		t.Errorf("o leitor abriu: %d", c)
	}
	if l, _ := st.HelpTickets(ctx, store.HelpFilter{}); len(l) != 0 {
		t.Fatalf("gravou o recusado: %+v", l)
	}

	// Aberto: com o computador, a conta e o diagnóstico, já com quem atendeu.
	if c, loc, _ := abre(sessaoN1, form("diagnostico", "1")); c != http.StatusSeeOther || loc != "/painel/atendimento/1?feito=1" {
		t.Fatalf("%d %s", c, loc)
	}
	x, evs, _, _ := st.HelpTicket(ctx, 1)
	if x.MachineID != maqWin || x.Account != contaAna || x.OpenedBy != "bia.lima" || x.Assigned != "bia.lima" || x.State != protocol.HelpAttending || len(evs) != 2 || evs[0].Kind != helpdesk.Phoned {
		t.Errorf("%+v %+v", x, evs)
	}
	if l, _ := st.Jobs(ctx, maqWin, 10); len(l) != 1 || l[0].CreatedBy != "pedido de ajuda nº 1" {
		t.Errorf("diagnóstico: %+v", l)
	}
	if b := ver("/painel/atendimento/1"); !strings.Contains(b, "por telefone, com bia.lima") || !strings.Contains(b, "abriu o pedido por telefone") {
		t.Error("a página do pedido não diz que foi por telefone")
	}
	if b := ver(novo + "?maquina=" + maqWin); !strings.Contains(b, "já tem pedido aberto") {
		t.Error("não avisou do pedido aberto")
	}
	// Resolvido na ligação; e na fila, sem ninguém.
	abre(sessaoN1, form("feito", "Reiniciei a fila", "diagnostico", "1"))
	if x, evs, _, _ := st.HelpTicket(ctx, 2); x.State != protocol.HelpDone || x.ClosedBy != "bia.lima" || evs[len(evs)-1].Text != "Reiniciei a fila" {
		t.Errorf("resolvido na ligação: %+v", x)
	}
	abre(sessaoN1, form("fila", "1"))
	if x, _, _, _ := st.HelpTicket(ctx, 3); x.State != protocol.HelpNew || x.Assigned != "" {
		t.Errorf("na fila: %+v", x)
	}
	// A conta de quem não usa aquele computador não entra no pedido: ela o veria na Central.
	abre(sessaoN1, form("conta", `EXEMPLO\outra`, "pessoa", "Outra Pessoa"))
	if x, _, _, _ := st.HelpTicket(ctx, 4); x.Account != "" || x.Person != "Outra Pessoa" {
		t.Errorf("conta inventada: %+v", x)
	}
	// Sem computador.
	if c, loc, _ := abre(sessaoN1, form("maquina", "", "pessoa", "Rui do Almoxarifado", "diagnostico", "1")); c != http.StatusSeeOther {
		t.Fatalf("%d %s", c, loc)
	}
	if x, _, _, _ := st.HelpTicket(ctx, 5); x.MachineID != "" || x.Account != "" || x.Person != "Rui do Almoxarifado" {
		t.Errorf("sem computador: %+v", x)
	}
	if l, _ := st.Jobs(ctx, maqWin, 10); len(l) != 1 {
		t.Errorf("só o primeiro pediu diagnóstico: %d", len(l))
	}
	if b := ver("/painel/atendimento/numeros"); !strings.Contains(b, "5 por telefone") {
		t.Error("os números")
	}
	if c := pagina(h, "GET", "/painel/atendimento/numeros.csv", sessaoN1, nil).Body.String(); !strings.Contains(c, ";por_telefone") {
		t.Error("CSV")
	}
}
