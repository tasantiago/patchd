package api_test

import (
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/api"
	"github.com/tasantiago/patchd/internal/helpdesk"
	"github.com/tasantiago/patchd/internal/jobs"
	"github.com/tasantiago/patchd/internal/panel"
	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/store"
)

// Do pedido de ajuda ao fim do prazo: o admin dá, a pessoa é avisada, o computador responde, diz até quando, e
// diz quando ela saiu. O N1 e o leitor não dão. A conta é a do pedido, e não a do formulário.
func TestAdministradorPorTempoLimitado(t *testing.T) {
	ctx := t.Context()
	par := parametrosFixos{api.HelpKey: api.HelpNoDiag}
	h, st, _ := ambientePaginas(t, append(comLoja(t), api.WithSettings(par))...)
	cred := credencialDe(t, st, maqWin)
	ehWindows(t, st, maqWin)
	abreSessaoDe(t, st, sessaoN1, "bia.lima", panel.RoleSupport)
	caps := []string{protocol.CapabilityJobs, protocol.CapabilityTempAdmin}
	contata := func(l ...protocol.TempAdmin) {
		t.Helper()
		b, _ := json.Marshal(protocol.CheckinRequest{AgentVersion: "v1", SentAt: time.Now(), Capabilities: caps, State: &protocol.MachineState{CollectedAt: time.Now().UTC(), TempAdmins: l,
			Users: []protocol.LoggedUser{{Account: contaAna, DisplayName: "Ana Souza", Session: protocol.SessionConsole, Active: true}}}})
		if r := envia(h, "POST", "/api/v1/agent/checkin", cred, b); r.Code != http.StatusOK {
			t.Fatalf("check-in: %d %s", r.Code, r.Body)
		}
	}
	responde := func(id int64, status, detalhe string) {
		t.Helper()
		b, _ := json.Marshal(protocol.JobResult{Status: status, Detail: detalhe, FinishedAt: time.Now().UTC()})
		if r := envia(h, "POST", "/api/v1/agent/jobs/"+strconv.FormatInt(id, 10)+"/result", cred, b); r.Code >= 300 {
			t.Fatalf("resultado: %d %s", r.Code, r.Body)
		}
	}
	maq := "/painel/maquinas/" + maqWin
	aba := func(sessao string) string { return pagina(h, "GET", maq+"?aba=seguranca", sessao, nil).Body.String() }
	da := func(sessao string, v url.Values) (int, string) {
		r := pagina(h, "POST", maq+"/admin-tempo", sessao, v)
		loc, _ := url.QueryUnescape(r.Header().Get("Location"))
		return r.Code, loc
	}
	form := func(mais ...string) url.Values {
		v := url.Values{"conta": {contaAna}, "minutos": {"60"}, "motivo": {"instalar o driver do scanner"}}
		for i := 0; i+1 < len(mais); i += 2 {
			v.Set(mais[i], mais[i+1])
		}
		return v
	}
	ultimo := func() store.TempAdmin {
		t.Helper()
		l, err := st.TempAdmins(ctx, store.TempAdminFilter{MachineID: maqWin})
		if err != nil || len(l) == 0 {
			t.Fatal(l, err)
		}
		return l[0]
	}
	if _, loc := da(sessaoAdmin, form()); !strings.Contains(loc, "admin-tempo-erro") {
		t.Errorf("agente anterior: %s", loc)
	}
	contata()
	if b := aba(sessaoAdmin); !strings.Contains(b, `action="`+maq+`/admin-tempo"`) || !strings.Contains(b, "<option>EXEMPLO\\ana.souza</option>") {
		t.Error("sem o quadro na aba Segurança")
	}
	if strings.Contains(aba(sessaoN1), `action="`+maq+`/admin-tempo"`) {
		t.Error("o N1 vê o botão que não pode usar")
	}
	for _, s := range []string{sessaoN1, sessaoTeste} {
		if c, _ := da(s, form()); c != http.StatusForbidden {
			t.Errorf("sem ser admin: %d", c)
		}
	}
	for quer, v := range map[string]url.Values{"sessão aberta": form("conta", `EXEMPLO\outra`), "o motivo": form("motivo", "x"), "por quanto tempo": form("minutos", "9999")} {
		if _, loc := da(sessaoAdmin, v); !strings.Contains(loc, quer) {
			t.Errorf("queria %q: %s", quer, loc)
		}
	}
	if l, _ := st.Jobs(ctx, maqWin, 10); len(l) != 0 {
		t.Fatalf("pediu o recusado: %+v", l)
	}

	// Do pedido: a conta do formulário não conta.
	pedeAjuda(t, h, cred, contaAna, "programa", "preciso instalar o scanner")
	if b := pagina(h, "GET", "/painel/atendimento/1", sessaoAdmin, nil).Body.String(); !strings.Contains(b, "Dar administrador") || !strings.Contains(b, `value="pedido nº 1: Um programa não funciona"`) {
		t.Error("sem o quadro no pedido")
	}
	if b := pagina(h, "GET", "/painel/atendimento/1", sessaoN1, nil).Body.String(); strings.Contains(b, "Dar administrador") {
		t.Error("o N1 vê no pedido")
	}
	if _, loc := da(sessaoAdmin, form("pedido", "1", "conta", `EXEMPLO\intruso`, "minutos", "30")); !strings.HasPrefix(loc, "/painel/atendimento/1?feito=1") {
		t.Fatal(loc)
	}
	x := ultimo()
	if x.Account != contaAna || x.TicketID != 1 || x.State != store.TempAdminSent || x.GivenBy != "thyago" {
		t.Fatalf("%+v", x)
	}
	if _, evs, _, _ := st.HelpTicket(ctx, 1); evs[len(evs)-1].Kind != helpdesk.Reply || !strings.Contains(evs[len(evs)-1].Text, "por 30 minutos") || !strings.Contains(evs[len(evs)-1].Text, contaAna) {
		t.Errorf("a pessoa não foi avisada: %+v", evs)
	}
	if _, loc := da(sessaoAdmin, form()); !strings.Contains(loc, "já é administradora") {
		t.Errorf("duas vezes: %s", loc)
	}
	contata() // recebe o job
	responde(x.JobID, protocol.JobResultOK, "feito")
	if x = ultimo(); x.State != store.TempAdminActive || x.Until == nil || time.Until(*x.Until) > 31*time.Minute {
		t.Fatalf("%+v", x)
	}
	desde, ate := time.Now().UTC().Add(-10*time.Minute).Truncate(time.Second), time.Now().UTC().Add(20*time.Minute).Truncate(time.Second)
	contata(protocol.TempAdmin{Account: strings.ToUpper(contaAna), Since: desde, Until: ate})
	if x = ultimo(); !x.Until.Equal(ate) || !x.Since.Equal(desde) {
		t.Errorf("vale o prazo do computador: %+v", x)
	}
	if b := pagina(h, "GET", "/painel/seguranca", sessaoTeste, nil).Body.String(); !strings.Contains(b, "Administradores por tempo limitado, agora") {
		t.Error("o parque não mostra")
	}
	// Tirar antes: um job, e o computador confirma.
	if r := pagina(h, "POST", maq+"/admin-tempo/"+strconv.FormatInt(x.ID, 10)+"/tirar", sessaoN1, nil); r.Code != http.StatusForbidden {
		t.Errorf("o N1 tirou: %d", r.Code)
	}
	pagina(h, "POST", maq+"/admin-tempo/"+strconv.FormatInt(x.ID, 10)+"/tirar", sessaoAdmin, url.Values{})
	l, _ := st.Jobs(ctx, maqWin, 10)
	if len(l) != 2 || l[0].Type != jobs.TypeTempAdmin {
		t.Fatalf("%+v", l)
	}
	contata(protocol.TempAdmin{Account: contaAna, Since: desde, Until: ate})
	responde(l[0].ID, protocol.JobResultOK, "feito")
	if x = ultimo(); x.State != store.TempAdminEnded || !strings.Contains(x.Result, "thyago") {
		t.Errorf("%+v", x)
	}
	// O prazo acaba sozinho: o computador deixa de dizer o nome dela.
	if _, loc := da(sessaoAdmin, form("minutos", "15")); strings.Contains(loc, "erro") {
		t.Fatal(loc)
	}
	x = ultimo()
	contata()
	responde(x.JobID, protocol.JobResultOK, "feito")
	contata(protocol.TempAdmin{Account: contaAna, Since: time.Now().UTC().Add(-16 * time.Minute), Until: time.Now().UTC().Add(-time.Minute), Problem: "acesso negado"})
	if x = ultimo(); x.State != store.TempAdminActive || x.Result != "acesso negado" {
		t.Errorf("a falha ao tirar aparece: %+v", x)
	}
	contata()
	if x = ultimo(); x.State != store.TempAdminEnded || x.Result != "o prazo acabou" || x.EndedAt == nil {
		t.Errorf("%+v", x)
	}
	// O computador recusa: fica dito, e dá para tentar de novo.
	da(sessaoAdmin, form())
	x = ultimo()
	contata()
	responde(x.JobID, protocol.JobResultRejected, "já é administrador deste computador, sem prazo")
	if x = ultimo(); x.State != store.TempAdminFailed || !strings.Contains(x.Result, "sem prazo") {
		t.Errorf("%+v", x)
	}
	if b := aba(sessaoAdmin); !strings.Contains(b, "não foi dado") || !strings.Contains(b, "o prazo acabou") {
		t.Error("o histórico na aba")
	}
	if ev, _ := st.AuditEvents(ctx, store.AuditFilter{Action: "admin_tempo.dar"}); len(ev) != 3 || !strings.Contains(ev[2].Detail, "30 minutos") {
		t.Errorf("trilha: %+v", ev)
	}
}
