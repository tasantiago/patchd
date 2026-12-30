package api_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/api"
	"github.com/tasantiago/patchd/internal/jobs"
	"github.com/tasantiago/patchd/internal/panel"
	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/store"
)

// Da conversa para o acesso: a pessoa lê o motivo antes da pergunta, a recusa e o fim aparecem na conversa, e ela termina dizendo se houve acesso.
func TestDaConversaParaATelaRemota(t *testing.T) {
	ctx := context.Background()
	_, priv, _ := jobs.GenerateKey()
	h, st, maqs := ambienteTela(t, 2, api.WithJobKey(priv))
	id, cred := maqs[0].MachineID, maqs[0].Credential
	ehWindows(t, st, id)
	corpo, _ := json.Marshal(protocol.CheckinRequest{AgentVersion: "v-teste", SentAt: time.Now().UTC(), Capabilities: []string{protocol.CapabilityJobs, protocol.CapabilityScreen, protocol.CapabilityTalk}})
	envia(h, "POST", "/api/v1/agent/checkin", cred, corpo)
	abre := func() string {
		t.Helper()
		l := destino(pagina(h, "POST", "/painel/maquinas/"+id+"/conversa", sessaoAdmin, url.Values{"mensagem": {"Bom dia!"}}))
		if !strings.HasPrefix(l, "/painel/conversas/") {
			t.Fatal(l)
		}
		return l
	}
	conversa := abre()
	n := strings.TrimPrefix(conversa, "/painel/conversas/")
	pede := func(maq, conv, motivo string) string {
		t.Helper()
		return destino(pagina(h, "POST", "/painel/maquinas/"+maq+"/tela", sessaoAdmin, url.Values{"motivo": {motivo}, "modo": {"ver"}, "minutos": {"15"}, "largura": {"1024"}, "conversa": {conv}}))
	}
	mensagens := func() string { return pagina(h, "GET", conversa+"/mensagens", sessaoAdmin, nil).Body.String() }

	if b := pagina(h, "GET", conversa, sessaoAdmin, nil).Body.String(); !strings.Contains(b, `name="conversa" value="`+n+`"`) || !strings.Contains(b, "Resolvido sem acessar") {
		t.Error("a página da conversa não oferece a tela")
	}
	// O erro volta para a conversa, e nada é dito à pessoa.
	l := pede(id, n, "curto")
	if !strings.HasPrefix(l, conversa+"?tela-erro=motivo") || strings.Contains(mensagens(), "pediu para") {
		t.Errorf("erro: %s", l)
	}
	if b := pagina(h, "GET", strings.TrimSuffix(l, "#tela-remota"), sessaoAdmin, nil).Body.String(); !strings.Contains(b, "Informe o motivo") {
		t.Error("o erro não aparece na conversa")
	}

	// Recusada.
	sessao := strings.TrimPrefix(pede(id, n, "chamado 1234, ver a fila da impressora."), "/painel/tela/")
	if b := mensagens(); !strings.Contains(b, "thyago pediu para ver a sua tela, sem mexer nela, por até 15 minutos. Motivo: chamado 1234, ver a fila da impressora. O computador vai perguntar") {
		t.Errorf("o motivo não está na conversa: %s", b)
	}
	if b := pagina(h, "GET", "/painel/tela/"+sessao, sessaoAdmin, nil).Body.String(); !strings.Contains(b, conversa+`"`) {
		t.Error("a página da tela não leva à conversa")
	}
	enviaTela(t, h, cred, sessao, protocol.ScreenStateRefused, nil, protocol.ScreenHeaderDetail, "quem está na máquina disse não")
	if b := mensagens(); !strings.Contains(b, "não foi autorizado") {
		t.Errorf("a recusa: %s", b)
	}
	if b := pagina(h, "GET", conversa, sessaoAdmin, nil).Body.String(); !strings.Contains(b, "Resolvido sem acessar") {
		t.Error("a recusa contou como acesso")
	}

	// Aceita: a conversa segue aberta durante o acesso, e termina como tal.
	sessao = strings.TrimPrefix(pede(id, n, "chamado 1234, ver a fila da impressora"), "/painel/tela/")
	enviaTela(t, h, cred, sessao, protocol.ScreenStateActive, quadroJPEG(t, 64, 36), protocol.ScreenHeaderSize, "1920x1080", protocol.ScreenHeaderFrame, "64x36")
	if b := pagina(h, "GET", conversa, sessaoAdmin, nil).Body.String(); strings.Contains(b, "Resolvido sem acessar") {
		t.Error("com a tela aberta, oferece \"sem acessar\"")
	}
	pagina(h, "POST", "/painel/tela/"+sessao+"/encerrar", sessaoAdmin, url.Values{})
	if b := mensagens(); !strings.Contains(b, "O acesso à tela terminou.") {
		t.Errorf("o fim do acesso: %s", b)
	}
	if b := pagina(h, "GET", conversa, sessaoAdmin, nil).Body.String(); strings.Contains(b, "Resolvido sem acessar") {
		t.Error("depois do acesso, não foi sem acessar")
	}
	pagina(h, "POST", conversa+"/encerrar", sessaoAdmin, url.Values{"como": {"resolvida"}})
	if b := mensagens(); !strings.Contains(b, "seguiu para o acesso remoto") {
		t.Errorf("o desfecho: %s", b)
	}
	if ev, _ := st.AuditEvents(ctx, store.AuditFilter{Action: "conversa.encerrar"}); len(ev) != 1 || !strings.Contains(ev[0].Detail, "seguiu para o acesso remoto") {
		t.Errorf("trilha: %+v", ev)
	}

	// Conversa de outro computador, encerrada ou que não existe: a tela é pedida como sempre, sem escrever em conversa nenhuma.
	for _, c := range []string{n, "999", "x"} {
		l := pede(maqs[1].MachineID, c, "conferir a impressora")
		if !strings.HasPrefix(l, "/painel/tela/") {
			t.Fatalf("%s: %s", c, l)
		}
		pagina(h, "POST", l+"/encerrar", sessaoAdmin, url.Values{})
	}
	if strings.Count(mensagens(), "aviso-papo") != 4 {
		t.Errorf("avisos na conversa errada: %s", mensagens())
	}

	// A página Acesso remoto conta, e mostra a aberta a quem atende.
	conversa = abre()
	abreSessaoDe(t, st, sessaoN1, "ana.souza", panel.RoleSupport)
	frota := pagina(h, "GET", "/painel/inventario/acesso-remoto", sessaoN1, nil)
	if b := frota.Body.String(); frota.Code != http.StatusOK || !strings.Contains(b, `Seguiram para o acesso</span><span class="kpi-val">1<`) || !strings.Contains(b, conversa+`">Acompanhar`) {
		t.Error("a página Acesso remoto")
	}
	if b := pagina(h, "GET", "/painel/inventario/acesso-remoto", sessaoTeste, nil).Body.String(); strings.Contains(b, `id="conversas"`) {
		t.Error("quem só lê vê as conversas")
	}
	// O atendimento conversa, mas não pede a tela.
	pagina(h, "POST", conversa+"/encerrar", sessaoAdmin, nil)
	conversa = destino(pagina(h, "POST", "/painel/maquinas/"+id+"/conversa", sessaoN1, url.Values{"mensagem": {"Oi"}}))
	if b := pagina(h, "GET", conversa, sessaoN1, nil).Body.String(); strings.Contains(b, `id="tela-remota"`) || !strings.Contains(b, "/dizer") {
		t.Error("o atendimento e a tela")
	}
}

// Ao encerrar, o servidor solta quem espera por novidade: sem isto, cada reinício com uma conversa ou uma tela aberta levava 10 s e terminava em erro.
func TestEncerrarSoltaAsEsperas(t *testing.T) {
	_, priv, _ := jobs.GenerateKey()
	bg, para := context.WithCancel(context.Background())
	defer para()
	h, st, maqs := ambienteTela(t, 1, api.WithJobKey(priv), api.WithBackground(bg))
	id, cred := maqs[0].MachineID, maqs[0].Credential
	ehWindows(t, st, id)
	corpo, _ := json.Marshal(protocol.CheckinRequest{AgentVersion: "v-teste", SentAt: time.Now().UTC(), Capabilities: []string{protocol.CapabilityJobs, protocol.CapabilityScreen, protocol.CapabilityTalk}})
	envia(h, "POST", "/api/v1/agent/checkin", cred, corpo)
	mensagens := destino(pagina(h, "POST", "/painel/maquinas/"+id+"/conversa", sessaoAdmin, url.Values{"mensagem": {"Bom dia!"}})) + "/mensagens"
	b := pagina(h, "GET", mensagens, sessaoAdmin, nil).Body.String()
	_, visto, ok := strings.Cut(b, "?visto=")
	if !ok || !strings.Contains(b, `content="1;`) {
		t.Fatal(b)
	}
	visto, _, _ = strings.Cut(visto, `"`)
	tela := pedeTela(h, sessaoAdmin, id)
	enviaTela(t, h, cred, strings.TrimPrefix(tela, "/painel/tela/"), protocol.ScreenStateActive, quadroJPEG(t, 64, 36), protocol.ScreenHeaderSize, "1920x1080", protocol.ScreenHeaderFrame, "64x36")

	fim := make(chan string, 2)
	go func() { fim <- pagina(h, "GET", mensagens+"?visto="+visto, sessaoAdmin, nil).Body.String() }()
	go func() { pagina(h, "GET", tela+"/video", sessaoAdmin, nil); fim <- "" }()
	select {
	case <-fim:
		t.Fatal("não esperou")
	case <-time.After(300 * time.Millisecond):
	}
	para()
	for range 2 {
		select {
		case b := <-fim:
			if b != "" && !strings.Contains(b, `content="15;`) {
				t.Errorf("a página da conversa não volta depois do reinício: %s", b)
			}
		case <-time.After(3 * time.Second):
			t.Fatal("a espera segurou o encerramento")
		}
	}
}
