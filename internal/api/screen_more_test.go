package api_test

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/api"
	"github.com/tasantiago/patchd/internal/identity"
	"github.com/tasantiago/patchd/internal/jobs"
	"github.com/tasantiago/patchd/internal/panel"
	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/settings"
	"github.com/tasantiago/patchd/internal/store"
)

// ambienteTela: o painel com a Tela remota ligada e n máquinas Windows com o agente novo.
func ambienteTela(t *testing.T, n int, opts ...api.Option) (http.Handler, *store.Memory, []protocol.EnrollResponse) {
	t.Helper()
	ctx := context.Background()
	pass := func(v string) (string, error) { return v, nil }
	params := settings.New([]settings.Def{{Key: api.ScreenKey, Group: "Acesso remoto", Label: "Tela", Check: pass}},
		func(string) (string, bool) { return "", false }, store.NewMemory(), slog.New(slog.NewTextHandler(io.Discard, nil)))
	_, _ = params.Apply(ctx, map[string]string{api.ScreenKey: "1"}, "admin")
	src := &complianceFalso{}
	h, st, _ := ambientePaginas(t, append([]api.Option{api.WithCompliance(src), api.WithSettings(params)}, opts...)...)
	tok, hash := identity.NewSecret(identity.EnrollmentPrefix)
	_, _ = st.CreateEnrollmentToken(ctx, hash, "teste", time.Now().Add(time.Hour), n)
	agora := time.Now().UTC()
	var maqs []protocol.EnrollResponse
	for i := range n {
		m := registra(t, h, tok)
		maqs = append(maqs, m)
		src.fleet.Machines = append(src.fleet.Machines, protocol.ComplianceStatus{MachineID: m.MachineID, Hostname: "pc-sala-" + string(rune('a'+i)),
			OS: "Windows 11 Pro", State: "em_dia", LastSeenAt: agora, EvaluatedAt: agora})
		corpo, _ := json.Marshal(protocol.CheckinRequest{AgentVersion: "v-teste", SentAt: agora, Capabilities: []string{protocol.CapabilityJobs, protocol.CapabilityScreen}})
		envia(h, "POST", "/api/v1/agent/checkin", m.Credential, corpo)
	}
	src.fleet.EvaluatedAt = agora
	return h, st, maqs
}

func pedeTela(h http.Handler, sessao, id string) string {
	r := pagina(h, "POST", "/painel/maquinas/"+id+"/tela", sessao,
		url.Values{"motivo": {"chamado 1234, conferir a impressora"}, "modo": {"ver"}, "minutos": {"15"}, "largura": {"1024"}})
	return r.Result().Header.Get("Location")
}

// Os erros do pedido, com a mensagem no cartão da máquina.
func TestTelaRemotaErrosDoPedido(t *testing.T) {
	ctx := context.Background()
	_, priv, _ := jobs.GenerateKey()
	h, st, maqs := ambienteTela(t, 5, api.WithJobKey(priv))
	// Três por admin; a quarta volta com "limite".
	for _, m := range maqs[:3] {
		if l := pedeTela(h, sessaoAdmin, m.MachineID); !strings.HasPrefix(l, "/painel/tela/") {
			t.Fatalf("pedido: %s", l)
		}
	}
	if l := pedeTela(h, sessaoAdmin, maqs[3].MachineID); !strings.Contains(l, "tela-erro=limite") {
		t.Fatalf("quarta: %s", l)
	}
	if b := pagina(h, "GET", "/painel/maquinas/"+maqs[3].MachineID+"?tela-erro=limite", sessaoAdmin, nil).Body.String(); !strings.Contains(b, "Você já tem 3 sessões da Tela remota abertas") {
		t.Error("a mensagem do limite não aparece no cartão")
	}
	// A máquina ocupada, para outro admin.
	const outro = panel.SessionPrefix + "sessao-outro-admin-tela"
	agora := time.Now().UTC()
	_ = st.CreatePanelSession(ctx, identity.Hash(outro), panel.Session{Username: "EXEMPLO\\bia", Role: panel.RoleAdmin, Source: panel.SourceAD,
		CreatedAt: agora, ExpiresAt: agora.Add(time.Hour), LastSeenAt: agora})
	if l := pedeTela(h, outro, maqs[0].MachineID); !strings.Contains(l, "tela-erro=ocupada") {
		t.Fatalf("ocupada: %s", l)
	}
	// A máquina aposentada: o job não sai, e a sessão não fica aberta.
	if _, err := st.RetireMachine(ctx, maqs[4].MachineID, "teste", "thyago"); err != nil {
		t.Fatal(err)
	}
	if l := pedeTela(h, outro, maqs[4].MachineID); !strings.Contains(l, "tela-erro=indisponivel") && !strings.Contains(l, "tela-erro=agente") && l != "" {
		t.Fatalf("aposentada: %s", l)
	}
	if b := pagina(h, "GET", "/painel/inventario/acesso-remoto", outro, nil).Body.String(); strings.Count(b, `action="/painel/inventario/acesso-remoto/tela/`) != 3 {
		t.Errorf("a aposentada deixou sessão aberta, ou faltou sessão na supervisão")
	}
	for codigo, quer := range map[string]string{"desligada": "está desligada", "motivo": "Informe o motivo", "opcoes": "fora das opções",
		"agente": "ainda não tem a Tela remota", "sem-chave": "sem a chave de jobs", "ocupada": "já tem uma sessão", "auditoria": "auditoria não gravou",
		"indisponivel": "não está disponível", "qualquer": "Não foi possível abrir"} {
		b := pagina(h, "GET", "/painel/maquinas/"+maqs[3].MachineID+"?tela-erro="+codigo, sessaoAdmin, nil).Body.String()
		if !strings.Contains(b, quer) {
			t.Errorf("tela-erro=%s: faltou %q", codigo, quer)
		}
	}
}

func TestTelaRemotaSemChaveDeJobs(t *testing.T) {
	h, _, maqs := ambienteTela(t, 1)
	if b := pagina(h, "GET", "/painel/maquinas/"+maqs[0].MachineID, sessaoAdmin, nil).Body.String(); !strings.Contains(b, "o servidor está sem a chave de jobs") {
		t.Error("cartão sem o aviso da chave")
	}
	if l := pedeTela(h, sessaoAdmin, maqs[0].MachineID); !strings.Contains(l, "tela-erro=sem-chave") {
		t.Fatalf("sem chave: %s", l)
	}
}

// Supervisão: as sessões abertas na página do acesso remoto; outro admin encerra, fica na
// auditoria e a página da sessão diz quem encerrou. Leitura não vê nem encerra.
func TestTelaRemotaSupervisao(t *testing.T) {
	ctx := context.Background()
	_, priv, _ := jobs.GenerateKey()
	h, st, maqs := ambienteTela(t, 1, api.WithJobKey(priv))
	const outro = panel.SessionPrefix + "sessao-supervisora"
	agora := time.Now().UTC()
	_ = st.CreatePanelSession(ctx, identity.Hash(outro), panel.Session{Username: "EXEMPLO\\bia", Role: panel.RoleAdmin, Source: panel.SourceAD,
		CreatedAt: agora, ExpiresAt: agora.Add(time.Hour), LastSeenAt: agora})
	if b := pagina(h, "GET", "/painel/inventario/acesso-remoto", outro, nil).Body.String(); !strings.Contains(b, "Nenhuma sessão da Tela remota aberta agora") {
		t.Error("supervisão vazia")
	}
	loc := pedeTela(h, sessaoAdmin, maqs[0].MachineID)
	sessao := strings.TrimPrefix(loc, "/painel/tela/")
	b := pagina(h, "GET", "/painel/inventario/acesso-remoto", outro, nil).Body.String()
	for _, quer := range []string{maqs[0].MachineID, "thyago", "só ver", "esperando a máquina", "chamado 1234, conferir a impressora", "/tela/" + sessao + "/encerrar"} {
		if !strings.Contains(b, quer) {
			t.Errorf("supervisão: faltou %q", quer)
		}
	}
	if b := pagina(h, "GET", "/painel/inventario/acesso-remoto", sessaoTeste, nil).Body.String(); strings.Contains(b, "tela-sessoes") {
		t.Error("leitura vê a supervisão")
	}
	if r := pagina(h, "POST", "/painel/inventario/acesso-remoto/tela/"+sessao+"/encerrar", sessaoTeste, url.Values{}); r.Code != http.StatusForbidden {
		t.Errorf("leitura encerrou: %d", r.Code)
	}
	if r := pagina(h, "POST", "/painel/inventario/acesso-remoto/tela/"+strings.Repeat("0", 32)+"/encerrar", outro, url.Values{}); r.Code != http.StatusNotFound {
		t.Errorf("sessão inexistente: %d", r.Code)
	}
	if r := pagina(h, "POST", "/painel/inventario/acesso-remoto/tela/"+sessao+"/encerrar", outro, url.Values{}); r.Code != http.StatusSeeOther {
		t.Fatalf("encerrar: %d", r.Code)
	}
	ev, _ := st.AuditEvents(ctx, store.AuditFilter{Action: "tela.supervisao_encerrar"})
	if len(ev) != 1 || ev[0].Username != "EXEMPLO\\bia" || !strings.Contains(ev[0].Detail, "sessão de thyago") {
		t.Fatalf("auditoria: %+v", ev)
	}
	if b := pagina(h, "GET", loc, sessaoAdmin, nil).Body.String(); !strings.Contains(b, "por outro admin, na supervisão") || !strings.Contains(b, "encerrada por EXEMPLO\\bia") {
		t.Error("a página da sessão não diz quem encerrou")
	}
	fim, _ := st.AuditEvents(ctx, store.AuditFilter{Action: "tela.encerrar"})
	if len(fim) != 1 || !strings.Contains(fim[0].Detail, "por outro admin, na supervisão") {
		t.Fatalf("fim: %+v", fim)
	}
}

// Dez pedidos por admin por hora (cada um é uma pergunta na tela de alguém).
func TestTelaRemotaLimitePorHora(t *testing.T) {
	_, priv, _ := jobs.GenerateKey()
	h, _, maqs := ambienteTela(t, 1, api.WithJobKey(priv))
	id := maqs[0].MachineID
	for i := range 10 {
		loc := pedeTela(h, sessaoAdmin, id)
		if !strings.HasPrefix(loc, "/painel/tela/") {
			t.Fatalf("pedido %d: %s", i+1, loc)
		}
		pagina(h, "POST", loc+"/encerrar", sessaoAdmin, url.Values{}) // a pessoa não aceitou; o admin pede de novo
	}
	if l := pedeTela(h, sessaoAdmin, id); !strings.Contains(l, "tela-erro=por-hora") {
		t.Fatalf("décimo primeiro: %s", l)
	}
	if b := pagina(h, "GET", "/painel/maquinas/"+id+"?tela-erro=por-hora", sessaoAdmin, nil).Body.String(); !strings.Contains(b, "10 pedidos da Tela remota na última hora") {
		t.Error("mensagem do limite por hora")
	}
}
