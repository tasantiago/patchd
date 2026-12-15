package api_test

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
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

// TestTipoDosVizinhos (docs/vizinhos.md, "O que é cada vizinho"): o AP 3Com, a impressora e o
// celular aparecem com o tipo e o motivo, fora da conta "para instalar" e sem os comandos; o
// Windows fica com eles; o filtro por tipo separa; o check-in pede o detalhe; a etiqueta manual
// troca o tipo, só para admin, auditada, e volta ao palpite quando removida.
func TestTipoDosVizinhos(t *testing.T) {
	ctx := context.Background()
	pass := func(v string) (string, error) { return v, nil }
	params := settings.New([]settings.Def{{Key: api.NeighborsKey, Group: "Agentes", Label: "Vizinhos", Check: pass}},
		func(string) (string, bool) { return "", false }, store.NewMemory(), slog.New(slog.NewTextHandler(io.Discard, nil)))
	h, st, _ := ambientePaginas(t, api.WithCompliance(&complianceFalso{}), api.WithSettings(params))
	if _, err := params.Apply(ctx, map[string]string{api.NeighborsKey: "1"}, "admin"); err != nil {
		t.Fatal(err)
	}
	tok, hash := identity.NewSecret(identity.EnrollmentPrefix)
	_, _ = st.CreateEnrollmentToken(ctx, hash, "teste", time.Now().Add(time.Hour), 1)
	m := registra(t, h, tok)
	agora := time.Now().UTC().Truncate(time.Second)
	viz := []protocol.Neighbor{
		{IP: "198.51.100.31", MAC: "00:50:04:aa:bb:cc", Source: protocol.NeighborARP, SeenAt: agora, Ports: []int{80, 23},
			Detail: &protocol.NeighborDetail{Banners: map[string]string{"http": "3Com Wireless Access Point"}}},
		{IP: "198.51.100.32", MAC: "f4:ce:46:00:00:01", Source: protocol.NeighborARP, SeenAt: agora, Ports: []int{80, 9100}},
		{IP: "198.51.100.33", MAC: "da:a1:19:01:02:03", Source: protocol.NeighborARP, SeenAt: agora},
		{IP: "198.51.100.34", MAC: "f8:bc:12:00:00:01", Source: protocol.NeighborARP, SeenAt: agora, Ports: []int{135, 445, 3389},
			Detail: &protocol.NeighborDetail{NetBIOS: "PC-EXEMPLO34"}},
		{IP: "198.51.100.35", MAC: "00:50:04:aa:bb:dd", Source: protocol.NeighborARP, SeenAt: agora}, // outro 3Com, só pelo MAC
	}
	corpo, _ := json.Marshal(protocol.CheckinRequest{AgentVersion: "v-teste", SentAt: time.Now().UTC(), Capabilities: []string{protocol.CapabilityNeighbors},
		State: &protocol.MachineState{CollectedAt: agora, Interfaces: []protocol.NetInterface{{Name: "eth0", MAC: "aa:aa:aa:aa:aa:01", IPv4: []string{"198.51.100.10/24"}, Up: true}},
			Disks: []protocol.Disk{}, Neighbors: viz}})
	r := envia(h, "POST", "/api/v1/agent/checkin", m.Credential, corpo)
	var resp protocol.CheckinResponse
	if r.Code != http.StatusOK || json.Unmarshal(r.Body.Bytes(), &resp) != nil || !resp.Neighbors || !resp.NeighborDetail {
		t.Fatalf("check-in: %d %+v", r.Code, resp)
	}
	lista := func(q string) string {
		t.Helper()
		return pagina(h, "GET", "/painel/descoberta?"+q, sessaoAdmin, nil).Body.String()
	}
	linha := func(b, ip string) string {
		i := strings.Index(b, "<code>"+ip+"</code>")
		if i < 0 {
			t.Fatalf("%s fora da lista:\n%s", ip, b)
		}
		j := strings.Index(b[i:], "</tr>")
		return b[i : i+j]
	}
	b := lista("aba=geral")
	if !strings.Contains(b, "1 computador(es) ou não identificado(s) · 4 impressora(s), equipamento(s) de rede e outros") {
		t.Errorf("resumo:\n%s", b)
	}
	for ip, quer := range map[string][]string{
		"198.51.100.31": {"Access point (Wi-Fi)", "confiança alta", "Fabricante: 3COM", "Ver detalhes</summary>", "fica fora da instalação"},
		"198.51.100.32": {"Impressora", "9100", "fica fora da instalação"},
		"198.51.100.33": {"Celular ou tablet", "MAC aleatório"},
		"198.51.100.34": {"Computador Windows", "NetBIOS", "Ver detalhes e instalar", "PowerShell"},
		"198.51.100.35": {"Equipamento de rede (switch, roteador ou AP)", "Fabricante: 3COM"},
	} {
		l := linha(b, ip)
		for _, q := range quer {
			if !strings.Contains(l, q) {
				t.Errorf("%s sem %q:\n%s", ip, q, l)
			}
		}
		if ip != "198.51.100.34" && strings.Contains(l, "PowerShell") {
			t.Errorf("%s com comando de instalação", ip)
		}
	}
	// O filtro: só os computadores; só os outros; só os 3Com pela busca do fabricante.
	if b := lista("aba=geral&tipo=computadores"); !strings.Contains(b, "198.51.100.34") || strings.Contains(b, "198.51.100.31") {
		t.Errorf("filtro computadores:\n%s", b)
	}
	if b := lista("aba=geral&tipo=outros"); strings.Contains(b, "<code>198.51.100.34</code>") || !strings.Contains(b, "198.51.100.31") {
		t.Errorf("filtro outros")
	}
	if b := lista("aba=geral&q=3com"); !strings.Contains(b, "198.51.100.31") || !strings.Contains(b, "198.51.100.35") || strings.Contains(b, "<code>198.51.100.32</code>") {
		t.Errorf("busca pelo fabricante")
	}
	if b := lista("aba=geral&tipo=inventado"); !strings.Contains(b, `<option value="" selected`) && strings.Contains(b, `value="inventado"`) {
		t.Errorf("tipo inventado no filtro")
	}
	// A opção "Somente servidor" do filtro de origem existe (o HTML estava quebrado).
	if !strings.Contains(b, `<option value="servidor">Somente servidor</option>`) {
		t.Error("opção Somente servidor ausente")
	}

	// A etiqueta: o outro 3Com é um AP do corredor.
	etiqueta := func(sessao string, f url.Values) *httptest.ResponseRecorder {
		return pagina(h, "POST", "/painel/descoberta/etiqueta", sessao, f)
	}
	f := url.Values{"chave": {"mac:00:50:04:aa:bb:dd"}, "tipo": {"ap"}, "nota": {"AP do corredor do 2º andar"}, "volta": {"/painel/descoberta?aba=geral&tipo=outros"}}
	if r := etiqueta(sessaoTeste, f); r.Code != http.StatusForbidden {
		t.Errorf("leitura etiqueta: %d", r.Code)
	}
	if l := local(etiqueta(sessaoAdmin, f)); !strings.HasPrefix(l, "/painel/descoberta?") || !strings.Contains(l, "etiqueta=gravada") || !strings.Contains(l, "tipo=outros") {
		t.Fatalf("etiqueta: %s", l)
	}
	l := linha(lista("aba=geral&etiqueta=gravada"), "198.51.100.35")
	if !strings.Contains(l, "Access point (Wi-Fi)") || !strings.Contains(l, ">etiqueta<") || !strings.Contains(l, "AP do corredor do 2º andar") || !strings.Contains(l, "Remover etiqueta") {
		t.Errorf("com etiqueta:\n%s", l)
	}
	for nome, ruim := range map[string]url.Values{
		"chave inventada": {"chave": {"qualquer"}, "tipo": {"ap"}},
		"MAC maiúsculo":   {"chave": {"mac:00:50:04:AA:BB:DD"}, "tipo": {"ap"}},
		"tipo inventado":  {"chave": {"ip:198.51.100.40"}, "tipo": {"servidor"}},
		"tipo vazio":      {"chave": {"ip:198.51.100.40"}, "tipo": {""}},
		"nota longa":      {"chave": {"ip:198.51.100.40"}, "tipo": {"ap"}, "nota": {strings.Repeat("a", 81)}},
		"volta para fora": {"chave": {"ip:198.51.100.40"}, "tipo": {"zzz"}, "volta": {"https://exemplo.invalid/"}},
	} {
		if l := local(etiqueta(sessaoAdmin, ruim)); !strings.Contains(l, "etiqueta=erro") || !strings.HasPrefix(l, "/painel/descoberta") {
			t.Errorf("%s: %s", nome, l)
		}
	}
	if labels, _ := st.DeviceLabels(ctx); len(labels) != 1 {
		t.Errorf("etiquetas: %+v", labels)
	}
	if ev, _ := st.AuditEvents(ctx, store.AuditFilter{Action: "descoberta.etiqueta"}); len(ev) != 1 || ev[0].Target != "mac:00:50:04:aa:bb:dd" ||
		!strings.Contains(ev[0].Detail, "Access point") {
		t.Errorf("trilha: %+v", ev)
	}
	// Remover: volta o palpite.
	f.Set("remover", "1")
	if l := local(etiqueta(sessaoAdmin, f)); !strings.Contains(l, "etiqueta=removida") {
		t.Fatalf("remover: %s", l)
	}
	if l := linha(lista("aba=geral"), "198.51.100.35"); !strings.Contains(l, "Equipamento de rede") || strings.Contains(l, ">etiqueta<") {
		t.Errorf("depois de remover:\n%s", l)
	}
	if ev, _ := st.AuditEvents(ctx, store.AuditFilter{Action: "descoberta.etiqueta_remover"}); len(ev) != 1 {
		t.Errorf("trilha da remoção: %+v", ev)
	}
}
