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

	// Estado inválido do agente (ID com espaço): o servidor descarta o estado inteiro.
	checkin([]string{protocol.CapabilityRemoteAccess}, &protocol.RemoteAccessState{Installed: true, Configured: true, ID: "12 34",
		Server: "rd.exemplo.local", CheckedAt: agora})
	if !strings.Contains(resumo(sessaoAdmin, ""), "<code>123 456 789</code>") {
		t.Error("o estado inválido trocou o anterior")
	}
}
