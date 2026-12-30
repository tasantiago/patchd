package api_test

import (
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/api"
	"github.com/tasantiago/patchd/internal/jobs"
	"github.com/tasantiago/patchd/internal/machinebox"
	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/store"
)

// linuxGuardado é um computador com Linux que fala com o servidor pelas rotas de verdade.
type linuxGuardado struct {
	t     *testing.T
	h     http.Handler
	st    *store.Memory
	log   *syncBuffer
	par   parametrosFixos
	cred  string
	caixa string
	agora time.Time
	velho bool // o agente anterior, que não confere
}

func novoLinuxGuardado(t *testing.T) *linuxGuardado {
	t.Helper()
	_, chave, _ := jobs.GenerateKey()
	guarda, _ := machinebox.Generate()
	caixa, _ := machinebox.Generate()
	pub, _ := machinebox.Public(caixa)
	c := &linuxGuardado{t: t, par: parametrosFixos{api.LocalAdminKey: "0", api.LocalAdminLinuxKey: "suporte"}, caixa: machinebox.EncodePublic(pub), agora: time.Now().UTC()}
	src := &complianceFalso{fleet: protocol.ComplianceFleet{EvaluatedAt: c.agora, Machines: []protocol.ComplianceStatus{{MachineID: maqWin, State: "em_dia", LastSeenAt: c.agora}}}}
	c.h, c.st, c.log = ambientePaginas(t, api.WithJobKey(chave), api.WithBIOSEscrow(guarda), api.WithSettings(c.par), api.WithClock(func() time.Time { return c.agora }), api.WithCompliance(src))
	c.cred = credencialDe(t, c.st, maqWin)
	_, _ = c.st.SaveInventory(t.Context(), maqWin, protocol.InventoryReport{SchemaVersion: 1, Hash: "l", OS: protocol.OSInfo{Family: "linux", Name: "Ubuntu", Version: "24.04", Hostname: "note-7"}})
	return c
}

// contata faz um check-in. sup nil: o agente não tem o que contar da conta. Volta quantas trocas de senha vieram na resposta.
func (c *linuxGuardado) contata(sup *protocol.SupportAccess) (trocas int) {
	c.t.Helper()
	s := estadoFora("ana.souza")
	s.BoxKey, s.Support = c.caixa, sup
	caps := []string{protocol.CapabilityJobs, protocol.CapabilityLocalAdminLinux}
	if !c.velho {
		caps = append(caps, protocol.CapabilitySupportWatch)
	}
	b, _ := json.Marshal(protocol.CheckinRequest{AgentVersion: "v1", SentAt: c.agora, Capabilities: caps, State: s})
	r := envia(c.h, "POST", "/api/v1/agent/checkin", c.cred, b)
	var resp protocol.CheckinResponse
	if r.Code != http.StatusOK || json.Unmarshal(r.Body.Bytes(), &resp) != nil {
		c.t.Fatalf("%d %s", r.Code, r.Body)
	}
	return len(resp.Jobs)
}

func (c *linuxGuardado) mexida(p ...string) *protocol.SupportAccess {
	return &protocol.SupportAccess{Account: "suporte", Problems: p}
}

func (c *linuxGuardado) senhas() []store.LocalAdminPassword {
	l, _ := c.st.LocalAdminPasswords(c.t.Context(), maqWin)
	return l
}

func (c *linuxGuardado) responde(status, detalhe string) {
	c.t.Helper()
	mandaResultado(c.t, c.h, c.cred, c.senhas()[0].JobID, protocol.JobResult{Status: status, Detail: detalhe, FinishedAt: c.agora})
}

func (c *linuxGuardado) ocorrencias() []store.SupportIncident {
	l, _ := c.st.SupportIncidents(c.t.Context(), store.SupportIncidentFilter{MachineID: maqWin})
	return l
}

func (c *linuxGuardado) aba() string {
	_, b, _ := strings.Cut(pagina(c.h, "GET", "/painel/maquinas/"+maqWin+"?aba=seguranca", sessaoAdmin, nil).Body.String(), `id="admin-local"`)
	return b
}

func (c *linuxGuardado) quadro() string {
	_, b, _ := strings.Cut(pagina(c.h, "GET", "/painel/linux", sessaoAdmin, nil).Body.String(), `id="conta-de-suporte"`)
	b, _, _ = strings.Cut(b, `id="programas"`)
	return b
}

// posta deixa a conta com a senha do patchd, e a conferência andando.
func (c *linuxGuardado) posta() {
	c.t.Helper()
	c.contata(nil)
	pagina(c.h, "POST", "/painel/maquinas/"+maqWin+"/admin-local/trocar", sessaoAdmin, nil)
	if c.contata(nil) != 1 {
		c.t.Fatal("a primeira troca não chegou")
	}
	c.responde(protocol.JobResultOK, "conta suporte criada, administradora")
	c.agora = c.agora.Add(time.Minute)
	if c.contata(c.mexida()) != 0 || len(c.ocorrencias()) != 0 {
		c.t.Fatal("nada mudou, e o servidor fez algo")
	}
}

// O caso do pedido: a pessoa muda a senha da conta de suporte. O conserto sai na mesma resposta, sem ninguém pedir.
func TestConsertaAContaDeSuporteMexida(t *testing.T) {
	c := novoLinuxGuardado(t)
	c.posta()
	if b := c.aba(); !strings.Contains(b, "O agente confere se alguém mexe nesta conta") || strings.Contains(b, "Mexeram") {
		t.Errorf("protegida: %s", b)
	}
	if n := c.contata(c.mexida(protocol.SupportNoSudo, protocol.SupportPassword)); n != 1 {
		t.Fatalf("o conserto não foi na mesma resposta: %d", n)
	}
	if l := c.senhas(); len(l) != 2 || l[0].CreatedBy != "automático" || l[0].Account != "suporte" {
		t.Fatalf("%+v", l)
	}
	if b := c.aba(); !strings.Contains(b, "Mexeram na conta suporte por fora do patchd: a senha foi mudada e a conta perdeu o sudo") || !strings.Contains(b, "O patchd já pediu uma senha nova") || !strings.Contains(b, "pode não valer") {
		t.Errorf("enquanto conserta: %s", b)
	}
	// Outro contato antes da resposta: nada se repete.
	if n := c.contata(c.mexida(protocol.SupportPassword)); n != 0 || len(c.ocorrencias()) != 1 {
		t.Errorf("pediu de novo: %d %+v", n, c.ocorrencias())
	}
	c.agora = c.agora.Add(time.Minute)
	c.responde(protocol.JobResultOK, "senha de suporte trocada, e o sudo devolvido")
	c.contata(c.mexida())
	if l := c.ocorrencias(); len(l) != 1 || l[0].ClosedAt == nil || !l[0].Fixed || l[0].Tries != 1 {
		t.Fatalf("%+v", l)
	}
	if b := c.aba(); strings.Contains(b, "Mexeram na conta") || !strings.Contains(b, "Mexeram nela 1 vez em 90 dias") || strings.Contains(b, "pode não valer") || !strings.Contains(b, "e o sudo devolvido") {
		t.Errorf("depois: %s", b)
	}
	if b := c.quadro(); !strings.Contains(b, "note-7") || !strings.Contains(b, "consertada") || !strings.Contains(b, "Todos os computadores") {
		t.Errorf("a página Linux: %s", b)
	}
	ev, _ := c.st.AuditEvents(t.Context(), store.AuditFilter{Action: "admin_local.consertar"})
	if len(ev) != 1 || ev[0].Username != "patchd" || ev[0].Target != maqWin || !strings.Contains(ev[0].Detail, "a senha foi mudada e a conta perdeu o sudo") {
		t.Errorf("auditoria: %+v", ev)
	}
}

// Quem insiste não entra numa briga com a máquina: na quarta vez em 7 dias, o patchd para e diz.
func TestParaDeConsertarQuandoSeRepete(t *testing.T) {
	c := novoLinuxGuardado(t)
	c.posta()
	for i := range 3 {
		if c.contata(c.mexida(protocol.SupportPassword)) != 1 {
			t.Fatalf("a %dª vez não foi consertada", i+1)
		}
		c.responde(protocol.JobResultOK, "senha de suporte trocada")
		c.agora = c.agora.Add(time.Minute)
		c.contata(c.mexida())
	}
	if n := c.contata(c.mexida(protocol.SupportPassword)); n != 0 {
		t.Fatal("consertou a quarta")
	}
	c.agora = c.agora.Add(10 * time.Minute)
	c.contata(c.mexida(protocol.SupportPassword))
	if l := c.ocorrencias(); len(l) != 4 || !l[0].Held || len(c.senhas()) != 4 {
		t.Fatalf("%+v", l)
	}
	if ev, _ := c.st.AuditEvents(t.Context(), store.AuditFilter{Action: "admin_local.consertar.parar"}); len(ev) != 1 {
		t.Errorf("auditoria: %+v", ev)
	}
	if b := c.aba(); !strings.Contains(b, "parou de consertar sozinho. Converse com quem usa") || !strings.Contains(b, "Trocar agora") {
		t.Errorf("a aba: %s", b)
	}
	if b := c.quadro(); !strings.Contains(b, "repetiu: o patchd parou") {
		t.Errorf("o quadro: %s", b)
	}
	// Alguém clica em Trocar agora, e volta ao normal. Uma semana depois, o conserto volta a ser automático.
	pagina(c.h, "POST", "/painel/maquinas/"+maqWin+"/admin-local/trocar", sessaoAdmin, nil)
	if c.contata(c.mexida(protocol.SupportPassword)) != 1 {
		t.Fatal("a troca pedida por uma pessoa não foi")
	}
	c.agora = c.agora.Add(time.Minute)
	c.responde(protocol.JobResultOK, "senha de suporte trocada")
	c.contata(c.mexida())
	if l := c.ocorrencias(); l[0].ClosedAt == nil || !l[0].Fixed {
		t.Errorf("%+v", l[0])
	}
	c.agora = c.agora.Add(8 * 24 * time.Hour)
	if c.contata(c.mexida(protocol.SupportLocked)) != 1 {
		t.Error("uma semana depois, não voltou a consertar")
	}
}

// O conserto que o computador recusa aparece com o motivo, e as tentativas se espaçam.
func TestConsertoQueNaoDa(t *testing.T) {
	c := novoLinuxGuardado(t)
	c.posta()
	c.contata(c.mexida(protocol.SupportGone))
	c.responde(protocol.JobResultRejected, "job recusado: a conta suporte já existe neste computador e não é administradora: pode ser de uma pessoa")
	c.agora = c.agora.Add(5 * time.Minute)
	if c.contata(c.mexida(protocol.SupportGone)) != 0 {
		t.Error("insistiu cedo demais")
	}
	if l := c.ocorrencias(); l[0].Tries != 1 || !strings.Contains(l[0].Failure, "pode ser de uma pessoa") {
		t.Errorf("%+v", l)
	}
	if b := c.aba(); !strings.Contains(b, "tentou consertar e não conseguiu") || !strings.Contains(b, "pode ser de uma pessoa") {
		t.Errorf("a aba: %s", b)
	}
	esperas := []time.Duration{}
	for range 3 {
		antes := c.agora
		for c.contata(c.mexida(protocol.SupportGone)) == 0 {
			c.agora = c.agora.Add(5 * time.Minute)
		}
		esperas = append(esperas, c.agora.Sub(antes))
		c.responde(protocol.JobResultRejected, "job recusado: não deu")
	}
	if !(esperas[0] < esperas[1] && esperas[1] < esperas[2]) || esperas[1] != time.Hour {
		t.Errorf("as esperas não crescem: %v", esperas)
	}
}

func TestSoAvisaDaContaDeSuporte(t *testing.T) {
	c := novoLinuxGuardado(t)
	c.posta()
	c.par[api.SupportGuardKey] = api.SupportTell
	if c.contata(c.mexida(protocol.SupportPassword)) != 0 || len(c.senhas()) != 1 || len(c.ocorrencias()) != 1 {
		t.Error("era só para avisar")
	}
	if b := c.aba(); !strings.Contains(b, "configurado só para avisar") {
		t.Errorf("a aba: %s", b)
	}
	c.agora = c.agora.Add(time.Minute)
	c.contata(c.mexida()) // a própria pessoa desfez
	if l := c.ocorrencias(); l[0].ClosedAt == nil || l[0].Fixed {
		t.Errorf("voltou sem o patchd: %+v", l)
	}
}

// O que o computador conta não basta para mexer em qualquer conta, nem para fechar uma ocorrência sem conferir.
func TestContaDeSuporteQueNaoEAEscolhida(t *testing.T) {
	c := novoLinuxGuardado(t)
	c.posta()
	outra := &protocol.SupportAccess{Account: "root", Problems: []string{protocol.SupportPassword}}
	if c.contata(outra) != 0 || len(c.ocorrencias()) != 0 {
		t.Error("a TI não escolheu o root")
	}
	if c.contata(c.mexida("inventado")) != 0 || len(c.ocorrencias()) != 0 {
		t.Error("um problema que não existe abriu ocorrência")
	}
	c.par[api.SupportGuardKey] = api.SupportTell
	c.contata(c.mexida(protocol.SupportPassword))
	c.contata(nil) // não conseguiu conferir
	if l := c.ocorrencias(); len(l) != 1 || l[0].ClosedAt != nil {
		t.Errorf("sem conferir, fechou: %+v", l)
	}
	c.par[api.LocalAdminLinuxKey] = "" // a TI deixou de cuidar da conta
	c.contata(c.mexida(protocol.SupportPassword))
	if l := c.ocorrencias(); l[0].ClosedAt == nil || l[0].Fixed {
		t.Errorf("%+v", l)
	}
}

// A senha posta por um agente anterior ainda não é conferida: as telas dizem, e o botão da página Linux alcança o computador.
func TestComecarAConferirAContaDeSuporte(t *testing.T) {
	c := novoLinuxGuardado(t)
	c.velho = true
	c.contata(nil)
	pagina(c.h, "POST", "/painel/maquinas/"+maqWin+"/admin-local/trocar", sessaoAdmin, nil)
	c.contata(nil)
	c.responde(protocol.JobResultOK, "conta suporte criada, administradora")
	if b := c.quadro(); !strings.Contains(b, "Todos os computadores") || strings.Contains(b, "<form") {
		t.Errorf("com o agente anterior, não há o que pedir: %s", b)
	}
	if strings.Contains(c.aba(), "ainda não confere") {
		t.Error("com o agente anterior, trocar não começaria nada")
	}
	c.velho = false
	c.contata(nil)
	if b := c.aba(); !strings.Contains(b, "O patchd ainda não confere se alguém mexe nesta conta") {
		t.Errorf("a aba não diz: %s", b)
	}
	if b := c.quadro(); !strings.Contains(b, "Um computador já tem a senha na guarda, mas") || !strings.Contains(b, "Cuidar da conta no que falta") || strings.Contains(b, "Onde a conta") {
		t.Errorf("o quadro: %s", b)
	}
	if l := local(pagina(c.h, "POST", "/painel/linux/conta-de-suporte", sessaoAdmin, nil)); !strings.Contains(l, "assumidos=1") {
		t.Fatal(l)
	}
	if b := c.quadro(); strings.Contains(b, "<form") {
		t.Errorf("com a troca a caminho, o botão continua: %s", b)
	}
	if c.contata(nil) != 1 {
		t.Fatal("a troca não chegou")
	}
	c.responde(protocol.JobResultOK, "senha de suporte trocada")
	c.contata(c.mexida())
	if b := c.quadro(); strings.Contains(b, "ainda não confere") || !strings.Contains(c.aba(), "O agente confere") {
		t.Errorf("depois da troca: %s", b)
	}
	if slices.ContainsFunc(c.ocorrencias(), func(store.SupportIncident) bool { return true }) {
		t.Error("abriu ocorrência sem ninguém mexer")
	}
}
