package api_test

import (
	"context"
	"io"
	"log/slog"
	"maps"
	"net/http/httptest"
	"net/netip"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/agent"
	"github.com/tasantiago/patchd/internal/alerts"
	"github.com/tasantiago/patchd/internal/api"
	"github.com/tasantiago/patchd/internal/identity"
	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/settings"
	"github.com/tasantiago/patchd/internal/store"
	"github.com/tasantiago/patchd/internal/vizinhos"
)

// O pedido de 01/01/2027, de ponta a ponta: o servidor escolhe o agente para vigiar a rede; ele vê um computador desligado (só a
// placa responde) ligar, adianta o check-in, e o aviso, a tela e o robô dizem quem é. Dispensado do agente, cala.
func TestLigouDePontaAPonta(t *testing.T) {
	defer api.SetTelegramResultsEvery(0)()
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	pass := func(v string) (string, error) { return v, nil }
	params := settings.New([]settings.Def{{Key: api.NeighborsKey, Group: "Agentes", Label: "Vizinhos", Check: pass}, {Key: api.NeighborWatchKey, Group: "Agentes", Label: "Vigia", Check: pass}},
		func(string) (string, bool) { return "", false }, store.NewMemory(), slog.New(slog.NewTextHandler(io.Discard, nil)))
	_, _ = params.Apply(ctx, map[string]string{api.NeighborsKey: "1", api.NeighborWatchKey: "5"}, "admin")
	src, toque := &alerts.ArrivalSource{}, make(chan struct{}, 9)
	r := novoRobo(t, api.WithSettings(params), api.WithArrivals(src), api.WithAlarm(func() { toque <- struct{}{} }), api.WithBackground(ctx))
	srv := httptest.NewServer(r.h)
	defer srv.Close()
	tok, hash := identity.NewSecret(identity.EnrollmentPrefix)
	_, _ = r.st.CreateEnrollmentToken(ctx, hash, "teste", time.Now().Add(time.Hour), 1)
	maq := registra(t, r.h, tok)

	var mu sync.Mutex
	ttl := map[string]int{"198.51.100.40": 255, "198.51.100.50": 255}
	w := vizinhos.New()
	w.Nets = func() []vizinhos.Net {
		return []vizinhos.Net{{Self: netip.MustParseAddr("198.51.100.10"), Prefix: netip.MustParsePrefix("198.51.100.10/24")}}
	}
	w.ARP = func(context.Context) ([]vizinhos.Entry, error) {
		return []vizinhos.Entry{{IP: netip.MustParseAddr("198.51.100.40"), MAC: "f8:bc:12:00:00:40"}, {IP: netip.MustParseAddr("198.51.100.50"), MAC: "f4:ce:46:00:00:50"}}, nil
	}
	w.Dial = func(_ context.Context, ip netip.Addr, port int) bool {
		mu.Lock()
		defer mu.Unlock()
		return ip.String() == "198.51.100.50" && port == 9100 || port == 445 && ttl[ip.String()] == 128
	}
	w.Lookup = func(_ context.Context, ip netip.Addr) string {
		if ip.String() == "198.51.100.40" {
			return "pc-sala-40.exemplo.local."
		}
		return ""
	}
	w.Banner, w.NetBIOS, w.MDNS = nil, nil, nil
	w.Ping = func(context.Context, []netip.Addr) (map[netip.Addr]int, error) {
		mu.Lock()
		defer mu.Unlock()
		out := map[netip.Addr]int{}
		for ip, v := range maps.All(ttl) {
			out[netip.MustParseAddr(ip)] = v
		}
		return out, nil
	}
	subiu := make(chan struct{}, 9)
	w.OnUp = func() { subiu <- struct{}{} }
	espera := func(c chan struct{}, o string) {
		t.Helper()
		select {
		case <-c:
		case <-time.After(30 * time.Second):
			t.Fatalf("%s: não veio", o)
		}
	}

	cli := agent.NewClient(srv.URL, maq.Credential, "v-teste")
	cli.Capabilities = append(cli.Capabilities, protocol.CapabilityNeighbors, protocol.CapabilityNeighborPing)
	fala := func() protocol.CheckinResponse {
		t.Helper()
		resp, err := cli.CheckIn(ctx, "", &protocol.MachineState{CollectedAt: time.Now().UTC(), Disks: []protocol.Disk{}, Neighbors: w.Report(),
			Interfaces: []protocol.NetInterface{{Name: "eth0", MAC: "f8:bc:12:00:00:01", IPv4: []string{"198.51.100.10/24"}, Up: true}}})
		if err != nil {
			t.Fatal(err)
		}
		return resp
	}
	resp := fala()
	if !resp.NeighborTTL || resp.NeighborWatch == nil || resp.NeighborWatch.Net != "198.51.100.10/24" || resp.NeighborWatch.Minutes != 5 {
		t.Fatalf("o servidor não pediu o vigia: %+v", resp.NeighborWatch)
	}
	w.SetDetail(resp.NeighborDetail)
	w.SetTTL(resp.NeighborTTL)
	w.SetEnabled(ctx, resp.Neighbors)
	w.SetWatch(ctx, resp.NeighborWatch)
	espera(subiu, "a primeira volta")
	fala()
	lista := func(q string) string {
		t.Helper()
		return pagina(r.h, "GET", "/painel/descoberta?"+q, sessaoAdmin, nil).Body.String()
	}
	if b := lista("situacao=placa"); !strings.Contains(b, "Desligado: só a placa de rede responde (TTL 255)") && !strings.Contains(b, "computador desligado ou equipamento de rede") || strings.Contains(b, "<code>198.51.100.50</code>") {
		t.Errorf("o desligado:\n%s", b)
	}
	if b := lista("situacao=ligado"); strings.Contains(b, "<code>198.51.100.40</code>") || strings.Contains(b, "ligado(s) agora") {
		t.Error("o desligado apareceu como ligado")
	}
	if l, err := src.List(ctx); err != nil || len(l) != 0 {
		t.Fatalf("avisou de quem está desligado: %+v %v", l, err)
	}

	mu.Lock()
	ttl["198.51.100.40"] = 128
	mu.Unlock()
	w.Watch(ctx) // a volta seguinte
	espera(subiu, "quem ligou")
	fala()
	espera(toque, "a campainha")
	l, err := src.List(ctx)
	if err != nil || len(l) != 1 || l[0].Name != "pc-sala-40.exemplo.local" || l[0].System != "Windows (TTL 128)" || !l[0].Up {
		t.Fatalf("aviso: %+v %v", l, err)
	}
	if b := lista("situacao=ligado"); !strings.Contains(b, "<code>198.51.100.40</code>") || !strings.Contains(b, "Ligado · Windows (TTL 128) · desde ") || !strings.Contains(b, "1 ligado(s) agora") || strings.Contains(b, "<code>198.51.100.50</code>") {
		t.Errorf("o ligado:\n%s", b)
	}
	if s := tgTexto(r.diz(t, "/ligados")); !strings.Contains(s, "Ligados sem o agente: 1") || !strings.Contains(s, "pc-sala-40") || !strings.Contains(s, "198.51.100.40") || !strings.Contains(s, "Windows (TTL 128) · ligou em ") || !strings.Contains(s, "perto de ") {
		t.Errorf("/ligados:\n%s", s)
	}

	// Dispensado do agente, ou com a etiqueta do que é, não avisa.
	if _, err := r.st.SaveCoverageExemption(ctx, store.CoverageExemption{Name: "pc-sala-*", Reason: "teste", By: "thyago", At: time.Now()}); err != nil {
		t.Fatal(err)
	}
	if l, err = src.List(ctx); err != nil || len(l) != 0 {
		t.Errorf("dispensado: %+v %v", l, err)
	}
	if s := tgTexto(r.diz(t, "/ligados")); !strings.Contains(s, "Nenhum computador ligado sem o agente") {
		t.Errorf("/ligados sem ninguém:\n%s", s)
	}
	_, _ = params.Apply(ctx, map[string]string{api.NeighborWatchKey: "0"}, "admin")
	if fala().NeighborWatch != nil {
		t.Error("desligado, o servidor ainda pede o vigia")
	}
	if s := tgTexto(r.diz(t, "/ligados")); !strings.Contains(s, "O vigia da rede está desligado") {
		t.Errorf("/ligados desligado:\n%s", s)
	}
}
