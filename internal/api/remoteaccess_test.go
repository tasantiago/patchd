package api_test

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/api"
	"github.com/tasantiago/patchd/internal/identity"
	"github.com/tasantiago/patchd/internal/jobs"
	"github.com/tasantiago/patchd/internal/machinebox"
	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/settings"
	"github.com/tasantiago/patchd/internal/store"
)

// Acesso remoto pelo RustDesk: os parâmetros vão no check-in, o estado que o agente manda
// aparece no Resumo da máquina, e o "Acessar remotamente" do admin fica na auditoria antes de
// mostrar o link que abre o RustDesk do técnico (com o servidor e a chave na própria URL).
func TestAcessoRemotoPeloRustDesk(t *testing.T) {
	const chave = "bsid/WMCdF6DTRkubDnogxmV2Fix7Hoq8NNdEEOAoJA="
	ctx := context.Background()
	pass := func(v string) (string, error) { return v, nil }
	params := settings.New([]settings.Def{
		{Key: api.RustDeskServerKey, Group: "Acesso remoto", Label: "Servidor", Check: pass},
		{Key: api.RustDeskKeyKey, Group: "Acesso remoto", Label: "Chave", Check: pass},
	}, func(string) (string, bool) { return "", false }, store.NewMemory(), slog.New(slog.NewTextHandler(io.Discard, nil)))
	src := &complianceFalso{}
	h, st, _ := ambientePaginas(t, api.WithCompliance(src), api.WithSettings(params))
	tok, hash := identity.NewSecret(identity.EnrollmentPrefix)
	_, _ = st.CreateEnrollmentToken(ctx, hash, "teste", time.Now().Add(time.Hour), 1)
	maq := registra(t, h, tok)
	id := maq.MachineID
	agora := time.Now().UTC()
	src.fleet = protocol.ComplianceFleet{EvaluatedAt: agora, Machines: []protocol.ComplianceStatus{{MachineID: id, Hostname: "pc-sala-101",
		OS: "Windows 11 Pro", State: "em_dia", LastSeenAt: agora, EvaluatedAt: agora}}}
	checkin := func(caps []string, ra *protocol.RemoteAccessState) protocol.CheckinResponse {
		t.Helper()
		req := protocol.CheckinRequest{AgentVersion: "v-teste", SentAt: time.Now().UTC(), Capabilities: caps}
		if ra != nil {
			req.State = &protocol.MachineState{CollectedAt: time.Now().UTC(), Interfaces: []protocol.NetInterface{}, Disks: []protocol.Disk{}, RemoteAccess: ra}
		}
		corpo, _ := json.Marshal(req)
		r := envia(h, "POST", "/api/v1/agent/checkin", maq.Credential, corpo)
		var resp protocol.CheckinResponse
		if r.Code != http.StatusOK || json.Unmarshal(r.Body.Bytes(), &resp) != nil {
			t.Fatalf("check-in: %d %s", r.Code, r.Body)
		}
		return resp
	}
	resumo := func(sessao, extra string) string {
		t.Helper()
		return pagina(h, "GET", "/painel/maquinas/"+id+extra, sessao, nil).Body.String()
	}
	acessar := func(sessao string) *http.Response {
		t.Helper()
		return pagina(h, "POST", "/painel/maquinas/"+id+"/acesso-remoto", sessao, url.Values{}).Result()
	}

	// Desligado (sem servidor e chave): nada no check-in, nenhum cartão, o botão recusa.
	if resp := checkin(nil, nil); resp.RemoteAccess != nil {
		t.Fatalf("desligado no check-in: %+v", resp.RemoteAccess)
	}
	if strings.Contains(resumo(sessaoAdmin, ""), "acesso-remoto") {
		t.Error("cartão com o acesso remoto desligado")
	}
	if r := acessar(sessaoAdmin); !strings.Contains(r.Header.Get("Location"), "erro=acesso-desligado") {
		t.Errorf("desligado: %s", r.Header.Get("Location"))
	}

	// Ligado: o check-in leva servidor e chave.
	if _, err := params.Apply(ctx, map[string]string{api.RustDeskServerKey: "rd.exemplo.local", api.RustDeskKeyKey: chave}, "admin"); err != nil {
		t.Fatal(err)
	}
	if resp := checkin(nil, nil); resp.RemoteAccess == nil || resp.RemoteAccess.Server != "rd.exemplo.local" || resp.RemoteAccess.Key != chave {
		t.Fatalf("check-in: %+v", resp.RemoteAccess)
	}
	// Agente anterior (sem a capacidade, Windows): pede para atualizar.
	if b := resumo(sessaoAdmin, ""); !strings.Contains(b, `id="acesso-remoto"`) || !strings.Contains(b, "atualize o agente") {
		t.Error("agente anterior: sem o aviso")
	}
	// Agente novo, ainda sem conferir; depois, sem o RustDesk instalado.
	checkin([]string{protocol.CapabilityRemoteAccess}, nil)
	if !strings.Contains(resumo(sessaoAdmin, ""), "Aguardando o agente conferir") {
		t.Error("aguardando")
	}
	checkin([]string{protocol.CapabilityRemoteAccess}, &protocol.RemoteAccessState{CheckedAt: agora})
	if !strings.Contains(resumo(sessaoAdmin, ""), "O RustDesk não está instalado nesta máquina") {
		t.Error("não instalado")
	}
	// Ainda apontando para outro servidor: não pronto, e o botão recusa.
	checkin([]string{protocol.CapabilityRemoteAccess}, &protocol.RemoteAccessState{Installed: true, ID: "123456789", Server: "rs-antigo",
		Error: "o RustDesk não aplicou a opção custom-rendezvous-server (o serviço do RustDesk está rodando?)", CheckedAt: agora})
	if b := resumo(sessaoAdmin, ""); !strings.Contains(b, "não está pronto: o RustDesk não aplicou a opção") || strings.Contains(b, "Acessar remotamente") {
		t.Error("não pronto")
	}
	if r := acessar(sessaoAdmin); !strings.Contains(r.Header.Get("Location"), "erro=acesso-indisponivel") {
		t.Errorf("não pronto: %s", r.Header.Get("Location"))
	}

	// Pronto: ID em grupos de três, servidor e aprovação na tela; botão só para o admin.
	checkin([]string{protocol.CapabilityRemoteAccess}, &protocol.RemoteAccessState{Installed: true, Configured: true, ID: "123456789",
		Server: "rd.exemplo.local", CheckedAt: agora})
	b := resumo(sessaoAdmin, "")
	for _, quer := range []string{"<code>123 456 789</code>", "rd.exemplo.local", "quem está na máquina aceita cada conexão", "Acessar remotamente"} {
		if !strings.Contains(b, quer) {
			t.Errorf("pronto: faltou %q", quer)
		}
	}
	if strings.Contains(b, "rustdesk://") {
		t.Error("o link apareceu sem passar pela auditoria")
	}
	if b := resumo(sessaoTeste, "?acesso=1"); strings.Contains(b, "Acessar remotamente") || strings.Contains(b, "rustdesk://") {
		t.Error("leitura vê o botão ou o link")
	}
	if r := acessar(sessaoTeste); r.StatusCode != http.StatusForbidden {
		t.Errorf("leitura acessou: %d", r.StatusCode)
	}
	r := acessar(sessaoAdmin)
	if l := r.Header.Get("Location"); r.StatusCode != http.StatusSeeOther || l != "/painel/maquinas/"+id+"?acesso=1#acesso-remoto" {
		t.Fatalf("acessar: %d %s", r.StatusCode, l)
	}
	ev, _ := st.AuditEvents(ctx, store.AuditFilter{Action: "maquina.acesso_remoto"})
	if len(ev) != 1 || ev[0].Target != id || !strings.Contains(ev[0].Detail, "RustDesk ID 123456789, servidor rd.exemplo.local") {
		t.Fatalf("auditoria: %+v", ev)
	}
	b = resumo(sessaoAdmin, "?acesso=1")
	link := `href="rustdesk://connection/new/123456789@rd.exemplo.local?key=` + url.QueryEscape(chave) + `"`
	if !strings.Contains(b, link) || !strings.Contains(b, "Abrir no RustDesk") {
		t.Errorf("link: esperava %s", link)
	}

	// Estado inválido do agente (ID com espaço): o servidor fica com o RustDesk anterior (e
	// grava o resto do estado novo).
	checkin([]string{protocol.CapabilityRemoteAccess}, &protocol.RemoteAccessState{Installed: true, Configured: true, ID: "12 34",
		Server: "rd.exemplo.local", CheckedAt: agora})
	if !strings.Contains(resumo(sessaoAdmin, ""), "<code>123 456 789</code>") {
		t.Error("o estado inválido trocou o anterior")
	}
}

// A senha temporária (seção 6) e o caminho pelo relé (seção 7): o relé vai no check-in, a
// máquina fora da rede aparece pronta pelo relé, e a senha sai fechada para a caixa da máquina,
// aparece uma vez (sem cache) e nunca vai para a auditoria nem para o job em claro.
func TestSenhaTemporariaEPeloRele(t *testing.T) {
	const chave = "bsid/WMCdF6DTRkubDnogxmV2Fix7Hoq8NNdEEOAoJA="
	ctx := context.Background()
	pass := func(v string) (string, error) { return v, nil }
	params := settings.New([]settings.Def{
		{Key: api.RustDeskServerKey, Group: "Acesso remoto", Label: "Servidor", Check: pass},
		{Key: api.RustDeskKeyKey, Group: "Acesso remoto", Label: "Chave", Check: pass},
		{Key: api.RustDeskRelayKey, Group: "Acesso remoto", Label: "Relé", Check: pass},
	}, func(string) (string, bool) { return "", false }, store.NewMemory(), slog.New(slog.NewTextHandler(io.Discard, nil)))
	if _, err := params.Apply(ctx, map[string]string{api.RustDeskServerKey: "rd.exemplo.local", api.RustDeskKeyKey: chave,
		api.RustDeskRelayKey: "203.0.113.10"}, "admin"); err != nil {
		t.Fatal(err)
	}
	pub, priv, _ := jobs.GenerateKey()
	src := &complianceFalso{}
	h, st, _ := ambientePaginas(t, api.WithCompliance(src), api.WithSettings(params), api.WithJobKey(priv))
	tok, hash := identity.NewSecret(identity.EnrollmentPrefix)
	_, _ = st.CreateEnrollmentToken(ctx, hash, "teste", time.Now().Add(time.Hour), 1)
	maq := registra(t, h, tok)
	id := maq.MachineID
	agora := time.Now().UTC()
	src.fleet = protocol.ComplianceFleet{EvaluatedAt: agora, Machines: []protocol.ComplianceStatus{{MachineID: id, Hostname: "pc-sala-101",
		OS: "Windows 11 Pro", State: "em_dia", LastSeenAt: agora, EvaluatedAt: agora}}}
	caixa, _ := machinebox.Generate()
	caixaPub, _ := machinebox.Public(caixa)
	pronto := protocol.RemoteAccessState{Installed: true, Configured: true, ID: "123456789", Server: "203.0.113.10", ViaRelay: true, CheckedAt: agora}
	checkin := func(caps []string, ra protocol.RemoteAccessState) protocol.CheckinResponse {
		t.Helper()
		req := protocol.CheckinRequest{AgentVersion: "v-teste", SentAt: time.Now().UTC(), Capabilities: caps,
			State: &protocol.MachineState{CollectedAt: time.Now().UTC(), Interfaces: []protocol.NetInterface{}, Disks: []protocol.Disk{},
				BoxKey: machinebox.EncodePublic(caixaPub), RemoteAccess: &ra}}
		corpo, _ := json.Marshal(req)
		r := envia(h, "POST", "/api/v1/agent/checkin", maq.Credential, corpo)
		var resp protocol.CheckinResponse
		if r.Code != http.StatusOK || json.Unmarshal(r.Body.Bytes(), &resp) != nil {
			t.Fatalf("check-in: %d %s", r.Code, r.Body)
		}
		return resp
	}
	resumo := func() string { return pagina(h, "GET", "/painel/maquinas/"+id, sessaoAdmin, nil).Body.String() }
	senha := func(sessao string, f url.Values) *http.Response {
		t.Helper()
		return pagina(h, "POST", "/painel/maquinas/"+id+"/acesso-remoto/senha", sessao, f).Result()
	}
	valido := url.Values{"motivo": {"chamado 1234, ajuste fora do expediente"}, "minutos": {"30"}, "confirmo": {"1"}}

	// O relé vai no check-in; o agente anterior (sem a senha temporária) não ganha o formulário.
	if resp := checkin([]string{protocol.CapabilityRemoteAccess}, pronto); resp.RemoteAccess == nil || resp.RemoteAccess.Relay != "203.0.113.10" {
		t.Fatalf("relé no check-in: %+v", resp.RemoteAccess)
	}
	b := resumo()
	for _, quer := range []string{"<code>123 456 789</code>", "fora da rede, pelo relé", "Acessar remotamente",
		"Senha temporária indisponível: o agente desta máquina ainda não aplica a senha temporária"} {
		if !strings.Contains(b, quer) {
			t.Errorf("agente anterior: faltou %q", quer)
		}
	}
	if l := senha(sessaoAdmin, valido).Header.Get("Location"); !strings.Contains(l, "motivo=agente") {
		t.Errorf("agente anterior: %s", l)
	}

	// Agente novo: o formulário; as validações.
	caps := []string{protocol.CapabilityRemoteAccess, protocol.CapabilityRemoteAccessUnattended}
	checkin(caps, pronto)
	if b := resumo(); !strings.Contains(b, "Gerar senha temporária") || !strings.Contains(b, "<option value=\"30\" selected>") {
		t.Error("sem o formulário")
	}
	for codigo, f := range map[string]url.Values{
		"motivo":      {"motivo": {"x"}, "minutos": {"30"}, "confirmo": {"1"}},
		"duracao":     {"motivo": valido["motivo"], "minutos": {"999"}, "confirmo": {"1"}},
		"confirmacao": {"motivo": valido["motivo"], "minutos": {"30"}},
	} {
		if l := senha(sessaoAdmin, f).Header.Get("Location"); !strings.Contains(l, "erro=acesso-senha&motivo="+codigo) {
			t.Errorf("%s: %s", codigo, l)
		}
	}
	if r := senha(sessaoTeste, valido); r.StatusCode != http.StatusForbidden {
		t.Errorf("leitura gerou senha: %d", r.StatusCode)
	}

	// Gerada: a página mostra uma vez, sem cache; o job leva só a senha fechada.
	r := senha(sessaoAdmin, valido)
	corpo, _ := io.ReadAll(r.Body)
	html := string(corpo)
	m := regexp.MustCompile(`<code class="senha">([A-Za-z0-9]{12})</code>`).FindStringSubmatch(html)
	if r.StatusCode != http.StatusOK || m == nil || r.Header.Get("Cache-Control") != "no-store" || !strings.Contains(html, "Abrir no RustDesk") ||
		!strings.Contains(html, "(30 minutos)") || !strings.Contains(html, "fora da rede, pelo relé") {
		t.Fatalf("página da senha: %d %q", r.StatusCode, r.Header.Get("Cache-Control"))
	}
	pw := m[1]
	env, _ := st.DeliverJobs(ctx, id, time.Now().UTC())
	if len(env) != 1 {
		t.Fatalf("jobs entregues: %d", len(env))
	}
	if strings.Contains(string(env[0].Payload), pw) {
		t.Fatal("a senha foi em claro no job")
	}
	j, err := jobs.Verify(pub, env[0], id, time.Now().UTC(), 0)
	if err != nil || j.Type != jobs.TypeRemoteAccess {
		t.Fatalf("job: %+v %v", j, err)
	}
	p, err := jobs.ParseRemoteAccessParams(j.Params)
	if err != nil || p.Action != jobs.RemoteAccessGrant || p.BoxKey != machinebox.KeyID(caixaPub) || p.CheckWindow(time.Now()) != nil ||
		time.Until(p.Until) < 29*time.Minute {
		t.Fatalf("parâmetros: %+v %v", p, err)
	}
	fechada, _ := base64.StdEncoding.DecodeString(p.Sealed)
	if aberta, err := machinebox.Open(caixa, machinebox.PurposeRemoteAccess, fechada); err != nil || string(aberta) != pw {
		t.Fatalf("a caixa não abre a senha mostrada: %v", err)
	}
	ev, _ := st.AuditEvents(ctx, store.AuditFilter{Action: "maquina.acesso_remoto_senha"})
	if len(ev) != 1 || !strings.Contains(ev[0].Detail, "por 30 min") || !strings.Contains(ev[0].Detail, "chamado 1234") {
		t.Fatalf("auditoria: %+v", ev)
	}
	todos, _ := st.AuditEvents(ctx, store.AuditFilter{})
	for _, e := range todos {
		if strings.Contains(e.Detail, pw) {
			t.Fatalf("a senha foi para a auditoria: %+v", e)
		}
	}

	// Pedido em aberto: o cartão mostra, e outro pedido espera.
	if b := resumo(); !strings.Contains(b, "Pedido de acesso sem aprovação em andamento (job") {
		t.Error("pedido em aberto no cartão")
	}
	if l := senha(sessaoAdmin, valido).Header.Get("Location"); !strings.Contains(l, "erro=acesso-aberto&job=") {
		t.Errorf("segundo pedido: %s", l)
	}

	// O agente aplicou: o cartão mostra a janela e o Encerrar; o encerrar vira job e auditoria.
	fim := time.Now().Add(30 * time.Minute).UTC()
	aberta := pronto
	aberta.UnattendedUntil = &fim
	checkin(caps, aberta)
	if b := resumo(); !strings.Contains(b, "senha temporária valendo até") || !strings.Contains(b, "Encerrar agora") {
		t.Error("janela aberta no cartão")
	}
	enc := pagina(h, "POST", "/painel/maquinas/"+id+"/acesso-remoto/encerrar", sessaoAdmin, url.Values{}).Result()
	if l := enc.Header.Get("Location"); !strings.Contains(l, "acesso=encerrar&job=") {
		t.Fatalf("encerrar: %s", l)
	}
	if ev, _ := st.AuditEvents(ctx, store.AuditFilter{Action: "maquina.acesso_remoto_encerrar"}); len(ev) != 1 {
		t.Fatalf("auditoria do encerrar: %+v", ev)
	}
	if r := pagina(h, "POST", "/painel/maquinas/"+id+"/acesso-remoto/encerrar", sessaoTeste, url.Values{}).Result(); r.StatusCode != http.StatusForbidden {
		t.Errorf("leitura encerrou: %d", r.StatusCode)
	}

	// O limite por admin: com 5 senhas na última hora, a sexta é recusada (antes de tudo).
	for range 4 {
		_ = st.RecordAudit(ctx, store.AuditEvent{Username: "thyago", Action: "maquina.acesso_remoto_senha", Target: "outra"})
	}
	if l := senha(sessaoAdmin, valido).Header.Get("Location"); !strings.Contains(l, "erro=acesso-senha&motivo=limite") {
		t.Fatalf("limite: %s", l)
	}
	if b := pagina(h, "GET", "/painel/maquinas/"+id+"?erro=acesso-senha&motivo=limite", sessaoAdmin, nil).Body.String(); !strings.Contains(b, "senhas temporárias na última hora") {
		t.Error("mensagem do limite")
	}
}
