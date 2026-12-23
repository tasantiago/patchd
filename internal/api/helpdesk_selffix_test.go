package api_test

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/api"
	"github.com/tasantiago/patchd/internal/jobs"
	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/store"
)

func tentaResolver(t *testing.T, h http.Handler, cred, conta, fix string) protocol.SelfServiceResponse {
	t.Helper()
	b, _ := json.Marshal(protocol.SelfServiceHelpFix{SelfServiceUser: protocol.SelfServiceUser{Account: conta}, Fix: fix})
	r := envia(h, "POST", protocol.SelfServiceHelpFixPath, cred, b)
	var out protocol.SelfServiceResponse
	if err := json.Unmarshal(r.Body.Bytes(), &out); err != nil || r.Code != http.StatusOK {
		t.Fatalf("%d %s", r.Code, r.Body)
	}
	return out
}

// A pessoa só vê e só consegue o que o admin liberou e o agente faz; o resultado volta em palavras;
// a mesma não se repete à toa; há um teto; o pedido de ajuda e os números contam o que foi tentado.
func TestTenteResolverAgora(t *testing.T) {
	ctx := context.Background()
	_, priv, _ := jobs.GenerateKey()
	par := parametrosFixos{api.HelpKey: api.HelpNoDiag}
	h, st, _ := ambientePaginas(t, append(comLoja(t), api.WithJobKey(priv), api.WithSettings(par))...)
	cred := credencialDe(t, st, maqWin)
	ehWindows(t, st, maqWin)
	ofertas := func() string {
		s := ajudaNaCentral(t, h, cred, contaAna)
		var ids []string
		for _, f := range s.Fixes {
			ids = append(ids, f.ID)
		}
		return strings.Join(ids, ",")
	}
	_ = st.SetMachineCapabilities(ctx, maqWin, []string{protocol.CapabilityQuickFix, protocol.CapabilitySecurityFix, protocol.CapabilityLockScreen})
	if s := ofertas(); s != "" {
		t.Errorf("nasce sem nenhuma: %s", s)
	}
	if r := tentaResolver(t, h, cred, contaAna, jobs.QuickFixPrint); r.Status != protocol.SelfServiceRefused {
		t.Errorf("sem liberar: %+v", r)
	}
	par[api.HelpFixesKey] = "dns,impressao"
	_ = st.SetMachineCapabilities(ctx, maqWin, nil)
	if s := ofertas(); s != "" {
		t.Errorf("agente anterior: %s", s)
	}
	_ = st.SetMachineCapabilities(ctx, maqWin, []string{protocol.CapabilityQuickFix, protocol.CapabilitySecurityFix})
	if s := ofertas(); s != "impressao,dns" {
		t.Errorf("liberadas: %s", s)
	}
	for _, x := range []string{jobs.QuickFixClock, jobs.QuickFixWinUpdate, jobs.SecurityFixFirewall, "formatar"} {
		if r := tentaResolver(t, h, cred, contaAna, x); r.Status != protocol.SelfServiceRefused || !strings.Contains(r.Message, "não está disponível") {
			t.Errorf("%s: %+v", x, r)
		}
	}
	for _, x := range []string{"", "Impressao", "a b", strings.Repeat("x", 41)} {
		b, _ := json.Marshal(protocol.SelfServiceHelpFix{SelfServiceUser: protocol.SelfServiceUser{Account: contaAna}, Fix: x})
		if r := envia(h, "POST", protocol.SelfServiceHelpFixPath, cred, b); r.Code != http.StatusBadRequest {
			t.Errorf("%q: %d", x, r.Code)
		}
	}
	if l, _ := st.Jobs(ctx, maqWin, 10); len(l) != 0 {
		t.Fatalf("nada devia ter saído: %+v", l)
	}

	r := tentaResolver(t, h, cred, contaAna, jobs.QuickFixPrint)
	if r.Status != protocol.SelfServiceFixAsked || r.JobID == 0 {
		t.Fatalf("%+v", r)
	}
	l, _ := st.Jobs(ctx, maqWin, 10)
	j, _, _ := st.JobForMachine(ctx, maqWin, l[0].ID)
	if len(l) != 1 || j.CreatedBy != "autoatendimento: "+contaAna || !strings.Contains(j.Payload, `"params":{"fix":"impressao"}`) {
		t.Fatalf("%+v", j)
	}
	if ev, _ := st.AuditEvents(ctx, store.AuditFilter{Action: "ajuda.corrigir"}); len(ev) != 1 || ev[0].Username != contaAna || !strings.Contains(ev[0].Detail, "Destravar a impressão") {
		t.Errorf("trilha: %+v", ev)
	}
	if r := tentaResolver(t, h, cred, contaAna, jobs.QuickFixDNS); r.Status != protocol.SelfServiceRefused || !strings.Contains(r.Message, "já está trabalhando") {
		t.Errorf("duas ao mesmo tempo: %+v", r)
	}
	if f := ajudaNaCentral(t, h, cred, contaAna).Fixing; f == nil || f.State != protocol.SelfFixRunning || f.JobID != r.JobID || f.Text != "" {
		t.Errorf("andamento: %+v", f)
	}
	if f := ajudaNaCentral(t, h, cred, `EXEMPLO\outra`).Fixing; f != nil {
		t.Errorf("a de outra pessoa não aparece: %+v", f)
	}
	mandaResultado(t, h, cred, j.ID, protocol.JobResult{Status: protocol.JobResultOK, Detail: "fila esvaziada", FinishedAt: time.Now()})
	if f := ajudaNaCentral(t, h, cred, contaAna).Fixing; f == nil || f.State != protocol.SelfFixDone || !strings.Contains(f.Text, "Mande imprimir de novo") {
		t.Errorf("feito: %+v", f)
	}
	if r := tentaResolver(t, h, cred, contaAna, jobs.QuickFixPrint); r.Status != protocol.SelfServiceRefused || !strings.Contains(r.Message, "acabou de ser feito") {
		t.Errorf("de novo: %+v", r)
	}
	falhou := func(texto string) {
		t.Helper()
		r := tentaResolver(t, h, cred, contaAna, jobs.QuickFixDNS)
		if r.Status != protocol.SelfServiceFixAsked {
			t.Fatalf("%+v", r)
		}
		mandaResultado(t, h, cred, r.JobID, protocol.JobResult{Status: protocol.JobResultFailed, Detail: texto, FinishedAt: time.Now()})
	}
	falhou("ipconfig: código 1 em C:\\Windows")
	if f := ajudaNaCentral(t, h, cred, contaAna).Fixing; f == nil || f.State != protocol.SelfFixFailed || strings.Contains(f.Text, "ipconfig") || !strings.Contains(f.Text, "Peça ajuda") {
		t.Errorf("falhou: %+v", f)
	}
	falhou("x")
	falhou("x")
	if r := tentaResolver(t, h, cred, `EXEMPLO\outra`, jobs.QuickFixDNS); r.Status != protocol.SelfServiceRefused || !strings.Contains(r.Message, "já tentou bastante") {
		t.Errorf("teto por computador: %+v", r)
	}

	// Quem atende vê o que foi tentado; e os números dizem quantas não viraram pedido.
	numeros := func() string { return pagina(h, "GET", "/painel/atendimento/numeros", sessaoTeste, nil).Body.String() }
	if b := numeros(); !strings.Contains(b, "4 vez(es); em 1, não precisaram") {
		t.Error("números sem pedido")
	}
	if b := pagina(h, "GET", "/painel/autoatendimento", sessaoAdmin, nil).Body.String(); !strings.Contains(b, "Pedidos atendidos") || strings.Contains(b, contaAna) {
		t.Error("a correção não é um pedido de programa")
	}
	if r := pedeAjuda(t, h, cred, contaAna, "impressora", "continua sem imprimir"); r.HelpID != 1 {
		t.Fatalf("%+v", r)
	}
	if b := pagina(h, "GET", "/painel/atendimento/1", sessaoAdmin, nil).Body.String(); !strings.Contains(b, "A pessoa já tentou") || !strings.Contains(b, "Destravar a impressão: concluído") {
		t.Error("o pedido não diz o que ela tentou")
	}
	if b := numeros(); !strings.Contains(b, "4 vez(es); em 0, não precisaram") {
		t.Error("números com pedido")
	}
}

// Quem tem um ITSM não liga os pedidos do patchd, e as correções liberadas valem do mesmo jeito: vão na loja
// da Central (Resolver um problema), e nenhum texto manda pedir ajuda onde não há pedido.
func TestCorrecaoSemAFilaDePedidos(t *testing.T) {
	ctx := t.Context()
	_, priv, _ := jobs.GenerateKey()
	par := parametrosFixos{api.HelpKey: api.HelpOff, api.HelpFixesKey: "dns"}
	h, st, _ := ambientePaginas(t, append(comLoja(t), api.WithJobKey(priv), api.WithSettings(par))...)
	cred := credencialDe(t, st, maqWin)
	ehWindows(t, st, maqWin)
	_ = st.SetMachineCapabilities(ctx, maqWin, []string{protocol.CapabilityQuickFix, protocol.CapabilitySecurityFix})
	loja := func() (c protocol.SelfServiceCatalog) {
		t.Helper()
		b, _ := json.Marshal(protocol.SelfServiceUser{Account: contaAna})
		if r := envia(h, "POST", protocol.SelfServiceCatalogPath, cred, b); r.Code != http.StatusOK || json.Unmarshal(r.Body.Bytes(), &c) != nil {
			t.Fatalf("%d %s", r.Code, r.Body)
		}
		return c
	}
	if c := loja(); c.Help != nil || len(c.Fixes) != 1 || c.Fixes[0].ID != jobs.QuickFixDNS || c.Fixing != nil {
		t.Fatalf("%+v %+v", c.Help, c.Fixes)
	}
	if r := tentaResolver(t, h, cred, contaAna, jobs.QuickFixPrint); r.Status != protocol.SelfServiceRefused || strings.Contains(r.Message, "aqui embaixo") || !strings.Contains(r.Message, "Fale com a equipe de TI") {
		t.Errorf("não liberada: %+v", r)
	}
	r := tentaResolver(t, h, cred, contaAna, jobs.QuickFixDNS)
	if r.Status != protocol.SelfServiceFixAsked {
		t.Fatalf("%+v", r)
	}
	mandaResultado(t, h, cred, r.JobID, protocol.JobResult{Status: protocol.JobResultFailed, Detail: "x", FinishedAt: time.Now()})
	if f := loja().Fixing; f == nil || f.JobID != r.JobID || f.State != protocol.SelfFixFailed || !strings.Contains(f.Text, "Fale com a equipe de TI") {
		t.Errorf("%+v", f)
	}
	par[api.HelpFixesKey] = ""
	if c := loja(); c.Fixes != nil || c.Fixing != nil {
		t.Error("nenhuma liberada, nada aparece")
	}
}
