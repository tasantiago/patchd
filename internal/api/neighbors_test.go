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
	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/settings"
	"github.com/tasantiago/patchd/internal/store"
)

// Os vizinhos: desligados, o check-in não pede e a Descoberta não mostra; ligados, o que a
// máquina A informa aparece sem os que já têm o agente (pelo IP, pelo MAC e pelo nome), por
// rede, com quem viu e os comandos de instalação; a faixa entra na descoberta com um clique;
// a varredura da rede vira um job assinado, uma vez só, na auditoria.
func TestVizinhos(t *testing.T) {
	ctx := context.Background()
	pass := func(v string) (string, error) { return v, nil }
	params := settings.New([]settings.Def{{Key: api.NeighborsKey, Group: "Agentes", Label: "Vizinhos", Check: pass}},
		func(string) (string, bool) { return "", false }, store.NewMemory(), slog.New(slog.NewTextHandler(io.Discard, nil)))
	pub, priv, _ := jobs.GenerateKey()
	src := &complianceFalso{}
	h, st, _ := ambientePaginas(t, api.WithCompliance(src), api.WithSettings(params), api.WithJobKey(priv))
	tok, hash := identity.NewSecret(identity.EnrollmentPrefix)
	_, _ = st.CreateEnrollmentToken(ctx, hash, "teste", time.Now().Add(time.Hour), 3)
	a, b, c := registra(t, h, tok), registra(t, h, tok), registra(t, h, tok)
	agora := time.Now().UTC().Truncate(time.Second)
	for _, m := range []protocol.EnrollResponse{a, c} {
		src.fleet.Machines = append(src.fleet.Machines, protocol.ComplianceStatus{MachineID: m.MachineID, Hostname: "pc-" + m.MachineID[:4],
			OS: "Windows 11 Pro", State: "em_dia", LastSeenAt: agora, EvaluatedAt: agora})
	}
	src.fleet.EvaluatedAt = agora
	checkin := func(m protocol.EnrollResponse, caps []string, st *protocol.MachineState) protocol.CheckinResponse {
		t.Helper()
		corpo, _ := json.Marshal(protocol.CheckinRequest{AgentVersion: "v-teste", SentAt: time.Now().UTC(), Capabilities: caps, State: st})
		r := envia(h, "POST", "/api/v1/agent/checkin", m.Credential, corpo)
		var resp protocol.CheckinResponse
		if r.Code != http.StatusOK || json.Unmarshal(r.Body.Bytes(), &resp) != nil {
			t.Fatalf("check-in: %d %s", r.Code, r.Body)
		}
		return resp
	}
	estado := func(ifs []protocol.NetInterface, viz []protocol.Neighbor) *protocol.MachineState {
		return &protocol.MachineState{CollectedAt: agora, Interfaces: ifs, Disks: []protocol.Disk{}, Neighbors: viz}
	}
	caps := []string{protocol.CapabilityJobs, protocol.CapabilityNeighbors}
	descoberta := func(sessao string) string {
		return pagina(h, "GET", "/painel/descoberta?aba=agentes", sessao, nil).Body.String()
	}

	// Desligado.
	if resp := checkin(a, caps, nil); resp.Neighbors {
		t.Fatal("desligado, o check-in pediu os vizinhos")
	}
	if strings.Contains(descoberta(sessaoAdmin), `id="vizinhos"`) {
		t.Error("desligado e sem nada informado, o cartão apareceu")
	}
	if _, err := params.Apply(ctx, map[string]string{api.NeighborsKey: "1"}, "admin"); err != nil {
		t.Fatal(err)
	}
	if resp := checkin(a, caps, nil); !resp.Neighbors {
		t.Fatal("ligado, o check-in não pediu os vizinhos")
	}
	if b := descoberta(sessaoAdmin); !strings.Contains(b, `id="vizinhos"`) || !strings.Contains(b, "Nenhum vizinho sem agente") {
		t.Error("ligado, sem lista: o cartão vazio")
	}

	// A máquina B tem o agente (o IP 198.51.100.21 e o MAC ...:0b); C não varre (agente anterior).
	checkin(b, caps, estado([]protocol.NetInterface{{Name: "eth0", MAC: "aa:aa:aa:aa:aa:0b", IPv4: []string{"198.51.100.21/24"}, Up: true}}, nil))
	checkin(c, []string{protocol.CapabilityJobs}, estado([]protocol.NetInterface{}, nil))
	viz := []protocol.Neighbor{
		{IP: "198.51.100.21", Source: protocol.NeighborARP, SeenAt: agora},                           // B, pelo IP
		{IP: "198.51.100.22", MAC: "aa:aa:aa:aa:aa:0b", Source: protocol.NeighborARP, SeenAt: agora}, // B, pelo MAC
		{IP: "198.51.100.23", Name: "vm.exemplo.local", Source: protocol.NeighborARP, SeenAt: agora}, // o inventário "vm", pelo nome
		{IP: "198.51.100.30", MAC: "aa:aa:aa:aa:aa:30", Name: "pc-sala-12.exemplo.local", Ports: []int{445, 3389}, Source: protocol.NeighborSweep, SeenAt: agora},
		{IP: "198.51.100.40", MAC: "aa:aa:aa:aa:aa:40", Source: protocol.NeighborARP, SeenAt: agora},
		{IP: "203.0.113.50", Ports: []int{22}, Source: protocol.NeighborARP, SeenAt: agora},
	}
	checkin(a, caps, estado([]protocol.NetInterface{{Name: "eth0", MAC: "aa:aa:aa:aa:aa:0a", IPv4: []string{"198.51.100.10/24"}, Up: true}}, viz))
	pg := descoberta(sessaoAdmin)
	for _, quer := range []string{"198.51.100.0/24", "203.0.113.0/24", "3 sem agente · 3 já com agente", "<code>198.51.100.30</code>", "pc-sala-12.exemplo.local",
		"<code>aa:aa:aa:aa:aa:30</code>", "Windows", "445, 3389", "(varredura)", "(tabela ARP)", "Linux / Unix", `href="/painel/maquinas/` + a.MachineID + `"`,
		"PowerShell", `name="faixa" value="198.51.100.0/24"`, `name="maquina" value="` + a.MachineID + `"`} {
		if !strings.Contains(pg, quer) {
			t.Errorf("descoberta: faltou %q", quer)
		}
	}
	// O mesmo vizinho com agente visto também por B não conta duas vezes.
	checkin(b, caps, estado([]protocol.NetInterface{{Name: "eth0", MAC: "aa:aa:aa:aa:aa:0b", IPv4: []string{"198.51.100.21/24"}, Up: true}},
		[]protocol.Neighbor{{IP: "198.51.100.23", Name: "vm.exemplo.local", Source: protocol.NeighborARP, SeenAt: agora}}))
	if !strings.Contains(descoberta(sessaoAdmin), "3 sem agente · 3 já com agente") {
		t.Error("o vizinho com agente visto por duas máquinas contou duas vezes")
	}
	for _, nao := range []string{"<code>198.51.100.21</code>", "<code>198.51.100.22</code>", "<code>198.51.100.23</code>"} {
		if strings.Contains(pg, nao) {
			t.Errorf("o que tem agente apareceu: %s", nao)
		}
	}
	if strings.Contains(descoberta(sessaoTeste), "Vizinhos vistos") {
		t.Error("leitura vê a descoberta")
	}

	// Incluir a faixa: entra na descoberta e o botão vira o aviso.
	if r := pagina(h, "POST", "/painel/descoberta/faixas", sessaoAdmin, url.Values{"faixa": {"198.51.100.0/24"}, "nota": {"vizinhos vistos pelos agentes"}}); r.Code != http.StatusSeeOther {
		t.Fatalf("incluir a faixa: %d", r.Code)
	}
	if !strings.Contains(descoberta(sessaoAdmin), "Faixa já na descoberta do servidor.") {
		t.Error("a faixa incluída não aparece como incluída")
	}

	// A varredura: job assinado, uma vez só, na auditoria; agente anterior e leitura recusados.
	varrer := func(sessao, id string) *http.Response {
		return pagina(h, "POST", "/painel/descoberta/vizinhos/varrer", sessao, url.Values{"maquina": {id}}).Result()
	}
	if l := varrer(sessaoAdmin, c.MachineID).Header.Get("Location"); !strings.Contains(l, "erro=vizinhos-agente") {
		t.Errorf("agente anterior: %s", l)
	}
	if r := varrer(sessaoTeste, a.MachineID); r.StatusCode != http.StatusForbidden {
		t.Errorf("leitura varreu: %d", r.StatusCode)
	}
	// Pelo relé (fora da rede): recusada no servidor, que vale também para o agente anterior.
	_ = st.SetCheckinRelay(ctx, a.MachineID, true)
	if l := varrer(sessaoAdmin, a.MachineID).Header.Get("Location"); !strings.Contains(l, "erro=vizinhos-fora-da-rede") {
		t.Errorf("máquina pelo relé: %s", l)
	}
	if b := pagina(h, "GET", "/painel/maquinas/"+a.MachineID, sessaoAdmin, nil).Body.String(); strings.Contains(b, "Varrer a rede desta máquina") || !strings.Contains(b, "fora da rede") {
		t.Error("o cartão da máquina pelo relé oferece a varredura")
	}
	if b := pagina(h, "GET", "/painel/descoberta?erro=vizinhos-fora-da-rede", sessaoAdmin, nil).Body.String(); !strings.Contains(b, "fora da rede") {
		t.Error("o aviso da máquina fora da rede")
	}
	_ = st.SetCheckinRelay(ctx, a.MachineID, false)
	for range 2 {
		if l := varrer(sessaoAdmin, a.MachineID).Header.Get("Location"); !strings.Contains(l, "vizinhos=varrendo") {
			t.Fatalf("varrer: %s", l)
		}
	}
	env, _ := st.DeliverJobs(ctx, a.MachineID, time.Now().UTC())
	if len(env) != 1 {
		t.Fatalf("jobs: %d (esperado 1, sem repetir)", len(env))
	}
	if j, err := jobs.Verify(pub, env[0], a.MachineID, time.Now().UTC(), 0); err != nil || j.Type != jobs.TypeNeighbors {
		t.Fatalf("job: %+v %v", j, err)
	}
	ev, _ := st.AuditEvents(ctx, store.AuditFilter{Action: "vizinhos.varrer"})
	if len(ev) != 1 || ev[0].Target != a.MachineID {
		t.Fatalf("auditoria: %+v", ev)
	}
	if b := pagina(h, "GET", "/painel/descoberta?vizinhos=varrendo", sessaoAdmin, nil).Body.String(); !strings.Contains(b, "Varredura pedida") {
		t.Error("o aviso da varredura")
	}
	// O cartão na página da máquina.
	if b := pagina(h, "GET", "/painel/maquinas/"+a.MachineID, sessaoAdmin, nil).Body.String(); !strings.Contains(b, "6 vizinho(s) informado(s)") || !strings.Contains(b, "Varrer a rede desta máquina") {
		t.Error("cartão da máquina")
	}
	if b := pagina(h, "GET", "/painel/maquinas/"+c.MachineID, sessaoAdmin, nil).Body.String(); !strings.Contains(b, "ainda não varre a rede") {
		t.Error("cartão da máquina com agente anterior")
	}
	// Desligado de novo: a lista que já veio continua, com o aviso.
	_, _ = params.Apply(ctx, map[string]string{api.NeighborsKey: "0"}, "admin")
	if b := descoberta(sessaoAdmin); !strings.Contains(b, "Desligado: as máquinas não mandam mais") || !strings.Contains(b, "<code>198.51.100.30</code>") {
		t.Error("desligado com lista")
	}
}

// Um vizinho fora do formato sai sozinho: o resto do estado (a rede, os outros vizinhos) fica.
func TestVizinhoInvalidoNaoDerrubaOEstado(t *testing.T) {
	ctx := context.Background()
	h, st, logs := ambientePaginas(t)
	tok, hash := identity.NewSecret(identity.EnrollmentPrefix)
	_, _ = st.CreateEnrollmentToken(ctx, hash, "teste", time.Now().Add(time.Hour), 1)
	m := registra(t, h, tok)
	agora := time.Now().UTC().Truncate(time.Second)
	viz := []protocol.Neighbor{{IP: "198.51.100.30", Source: protocol.NeighborARP, SeenAt: agora},
		{IP: "198.51.100.31", Name: "<script>", Source: protocol.NeighborARP, SeenAt: agora},
		{IP: "x", Source: protocol.NeighborARP, SeenAt: agora}}
	corpo, _ := json.Marshal(protocol.CheckinRequest{AgentVersion: "v-teste", SentAt: agora, State: &protocol.MachineState{CollectedAt: agora,
		Interfaces: []protocol.NetInterface{{Name: "eth0", IPv4: []string{"198.51.100.10/24"}, Up: true}}, Disks: []protocol.Disk{}, Neighbors: viz}})
	if r := envia(h, "POST", "/api/v1/agent/checkin", m.Credential, corpo); r.Code != http.StatusOK {
		t.Fatalf("check-in: %d", r.Code)
	}
	hs, ok, err := st.HostState(ctx, m.MachineID)
	if err != nil || !ok || hs.State == nil || len(hs.State.Interfaces) != 1 {
		t.Fatalf("o estado sumiu por causa de um vizinho: %+v %v", hs, err)
	}
	if len(hs.State.Neighbors) != 1 || hs.State.Neighbors[0].IP != "198.51.100.30" {
		t.Fatalf("vizinhos: %+v", hs.State.Neighbors)
	}
	if !strings.Contains(logs.String(), "descartados=2") {
		t.Error("o descarte não foi para o log")
	}
}

// Os serviços com defeito saem sozinhos; a rede fica. E o remote_access (o RustDesk) que um
// agente anterior ainda manda é ignorado, sem derrubar o estado (o RustDesk saiu do patchd).
func TestParteOpcionalInvalidaNaoDerrubaOEstado(t *testing.T) {
	ctx := context.Background()
	h, st, logs := ambientePaginas(t)
	tok, hash := identity.NewSecret(identity.EnrollmentPrefix)
	_, _ = st.CreateEnrollmentToken(ctx, hash, "teste", time.Now().Add(time.Hour), 1)
	m := registra(t, h, tok)
	agora := time.Now().UTC().Truncate(time.Second)
	corpo, _ := json.Marshal(protocol.CheckinRequest{AgentVersion: "v-anterior", SentAt: agora, State: &protocol.MachineState{CollectedAt: agora,
		Interfaces: []protocol.NetInterface{{Name: "eth0", IPv4: []string{"198.51.100.10/24"}, Up: true}}, Disks: []protocol.Disk{},
		Services: &protocol.RunningServices{Family: "plan9", Names: []string{"spooler"}}}})
	// O estado do agente anterior, com o RustDesk dele (inválido, até: um erro longo demais).
	antigo := strings.Replace(string(corpo), `"collected_at"`, `"remote_access":{"installed":true,"id":"123456789","error":"`+strings.Repeat("ç", 200)+`"},"collected_at"`, 1)
	if antigo == string(corpo) {
		t.Fatal("o corpo do agente anterior não foi montado")
	}
	if r := envia(h, "POST", "/api/v1/agent/checkin", m.Credential, []byte(antigo)); r.Code != http.StatusOK {
		t.Fatalf("check-in: %d", r.Code)
	}
	hs, ok, _ := st.HostState(ctx, m.MachineID)
	if !ok || hs.State == nil || len(hs.State.Interfaces) != 1 {
		t.Fatalf("o estado sumiu por causa de uma parte opcional: %+v", hs)
	}
	if hs.State.Services != nil {
		t.Fatalf("a parte inválida ficou: %+v", hs.State.Services)
	}
	if b, _ := json.Marshal(hs.State); strings.Contains(string(b), "remote_access") {
		t.Errorf("o RustDesk do agente anterior foi guardado: %s", b)
	}
	if !strings.Contains(logs.String(), "lista de serviços descartada") {
		t.Error("o descarte não foi para o log")
	}
}

// O agente anterior mandava o erro da coleta sem cortar (várias linhas, longo): o servidor
// normaliza e grava o estado, em vez de descartá-lo inteiro.
func TestEstadoDoAgenteAnteriorComErroLongo(t *testing.T) {
	ctx := context.Background()
	h, st, _ := ambientePaginas(t)
	tok, hash := identity.NewSecret(identity.EnrollmentPrefix)
	_, _ = st.CreateEnrollmentToken(ctx, hash, "teste", time.Now().Add(time.Hour), 1)
	m := registra(t, h, tok)
	agora := time.Now().UTC().Truncate(time.Second)
	corpo, _ := json.Marshal(protocol.CheckinRequest{AgentVersion: "v-anterior", SentAt: agora, State: &protocol.MachineState{CollectedAt: agora,
		Interfaces: []protocol.NetInterface{{Name: "eth0", IPv4: []string{"198.51.100.10/24"}, Up: true}}, Disks: []protocol.Disk{},
		Errors: []string{"discos: o comando falhou:\nlinha 2 da saída\n" + strings.Repeat("ção", 150)}}})
	if r := envia(h, "POST", "/api/v1/agent/checkin", m.Credential, corpo); r.Code != http.StatusOK {
		t.Fatalf("check-in: %d", r.Code)
	}
	hs, ok, _ := st.HostState(ctx, m.MachineID)
	if !ok || hs.State == nil || len(hs.State.Interfaces) != 1 || len(hs.State.Errors) != 1 || strings.Contains(hs.State.Errors[0], "\n") {
		t.Fatalf("o estado do agente anterior: %+v", hs.State)
	}
}
