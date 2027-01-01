package api

import (
	"fmt"
	"net/http/httptest"
	"os"
	"os/exec"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/identity"
	"github.com/tasantiago/patchd/internal/panel"
	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/store"
)

// As redes sem vigia, com o motivo e o que fazer: sem agente, só com agente antigo, todos desligados, e a que espera o servidor
// escolher. A da casa de alguém (pelo relé) e a que ninguém usa mais ficam de fora.
func TestRedesSemVigia(t *testing.T) {
	agora := time.Now().UTC().Truncate(time.Second)
	a, st := apiDoVigia(t, "5", &agora)
	ctx := t.Context()
	sabe := []string{protocol.CapabilityNeighbors, protocol.CapabilityNeighborPing}
	falou := map[string]time.Time{}
	poe := func(id, ip string, caps []string, ha time.Duration, relay bool, viz ...protocol.Neighbor) *protocol.MachineState {
		t.Helper()
		if _, err := st.SaveInventory(ctx, id, protocol.InventoryReport{SchemaVersion: 1, Hash: id, OS: protocol.OSInfo{Family: "windows", Hostname: strings.ToUpper(id)}}); err != nil {
			t.Fatal(err)
		}
		s := placas(protocol.NetInterface{Name: "eth0", MAC: "f8:bc:12:00:00:01", IPv4: []string{ip}, Up: true})
		s.Neighbors = viz
		if _, err := st.CheckInAll(ctx, id, store.Checkin{At: agora.Add(-ha), Capabilities: caps, Relay: relay, State: s}); err != nil {
			t.Fatal(err)
		}
		falou[id] = agora.Add(-ha)
		return s
	}
	viz := func(ip string, portas ...int) protocol.Neighbor {
		return protocol.Neighbor{IP: ip, MAC: "f8:bc:12:00:00:99", Ports: portas, Source: protocol.NeighborARP, SeenAt: agora}
	}
	com := poe("pc900001", "192.0.2.10/24", sabe, 0, false, viz("192.0.2.77", 445), viz("192.0.3.7", 445), viz("192.0.3.8", 9100))
	poe("pc900002", "198.51.100.10/24", sabe[:1], time.Minute, false)
	poe("pc900003", "198.51.100.11/24", sabe, 5*time.Hour, false)
	poe("pc900004", "203.0.113.10/24", sabe, 20*time.Hour, false)
	poe("pc900005", "198.18.5.10/24", sabe, time.Minute, false)
	poe("nt900006", "198.18.77.10/24", sabe, time.Minute, true)
	poe("pc900007", "198.18.99.10/24", sabe, 40*24*time.Hour, false)
	if err := st.ReplaceAssetLocations(ctx, []store.AssetLocation{{Tombo: "900002", Building: "ANEXO TESTE"}, {Tombo: "900004", Building: "SEDE"}}, store.AssetImport{By: "t", File: "p.csv"}); err != nil {
		t.Fatal(err)
	}
	if a.watchOrder(httptest.NewRequest("POST", "/", nil), "pc900001", sabe, com) == nil {
		t.Fatal("o primeiro devia vigiar")
	}
	// O banco em memória põe a hora de agora em todo check-in: a lista guardada leva a de cada um.
	linhas, err := st.InventoryList(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for i := range linhas {
		linhas[i].LastSeenAt = falou[linhas[i].ID]
	}
	a.invList.rows, a.invList.at, a.invList.ttl = linhas, agora, 100*time.Hour
	ver := func() *watchView {
		t.Helper()
		nb, err := a.neighborsView(ctx, nil)
		if err != nil {
			t.Fatal(err)
		}
		v, err := a.watchNets(ctx, nil, nb)
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	v := ver()
	if len(v.With) != 1 || v.With[0].Prefix != "192.0.2.0/24" || v.With[0].Watchers[0].Name != "PC900001" || v.Single != 1 || v.With[0].Seen != 1 {
		t.Errorf("com vigia: %+v", v.With)
	}
	motivos := map[string]string{}
	for _, r := range v.Without {
		s := fmt.Sprintf("%s|%s|%s|%d/%d/%d", r.Place, r.Why, r.Do, r.On, r.Agents, r.Seen)
		for _, m := range r.Suggest {
			s += "|" + m.Name
		}
		motivos[r.Prefix] = s
	}
	quer := map[string][]string{
		"192.0.3.0/24":    {"Nenhum computador com o agente.", "0/0/1"}, // a impressora não conta
		"198.51.100.0/24": {"Anexo Teste|", "versão que não vigia", "1/2/0", "|PC900002"},
		"203.0.113.0/24":  {"Sede|", "está ligado", "0/1/0", "|PC900004"},
	}
	if len(v.Waiting) != 1 || v.Waiting[0].Prefix != "198.18.5.0/24" || v.Wait != 60 {
		t.Errorf("esperando a escolha: %+v", v.Waiting)
	}
	if len(motivos) != len(quer) {
		t.Errorf("redes sem vigia: %v", motivos)
	}
	for rede, l := range quer {
		for _, s := range l {
			if !strings.Contains(motivos[rede], s) {
				t.Errorf("%s: falta %q em %q", rede, s, motivos[rede])
			}
		}
	}
	if strings.Contains(motivos["198.51.100.0/24"], "PC900003") {
		t.Error("manda atualizar quem está desligado")
	}

	// Na tela: o aviso na visão geral, a lista na aba, e nada para quem não é admin.
	ck := panel.SessionPrefix + "foto"
	_ = st.CreatePanelSession(ctx, identity.Hash(ck), panel.Session{Username: "ana.souza", Role: panel.RoleAdmin, Source: panel.SourceLocal, CreatedAt: agora, ExpiresAt: agora.Add(time.Hour), LastSeenAt: agora})
	h := New(st, a.logger, WithCompliance(complianceUmaMaquina{}), WithSettings(a.params), func(b *api) {
		b.invList.rows, b.invList.at, b.invList.ttl, b.netWatch.nets = linhas, agora, time.Hour, a.netWatch.nets
	})
	srv := httptest.NewServer(h)
	defer srv.Close()
	pg := func(q string) string {
		r := httptest.NewRequest("GET", "/painel/descoberta"+q, nil)
		r.Header.Set("Cookie", "patchd_sessao="+ck)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w.Body.String()
	}
	if b := pg(""); !strings.Contains(b, "3 rede(s) sem vigia") {
		t.Error("visão geral sem o aviso")
	}
	if b := pg("?aba=agentes"); !strings.Contains(b, `id="vigias"`) || !strings.Contains(b, `<a href="/painel/maquinas/pc900002">PC900002</a>`) || !strings.Contains(b, "/painel/descoberta?rede=192.0.3.0%2f24&amp;tipo=computadores#resultados") || strings.Contains(b, "198.18.77.0") || strings.Contains(b, "198.18.99.0") || !strings.Contains(b, "1 rede(s) esperando o servidor escolher") || !strings.Contains(b, "Ver as 1 redes com vigia (1 com um só)") {
		t.Errorf("aba:\n%s", b[max(0, strings.Index(b, `id="vigias"`)):])
	}
	if js := os.Getenv("FOTOS"); js != "" {
		out, err := exec.Command("node", js, srv.URL, ck, "/painel/descoberta?aba=agentes,/painel/descoberta").CombinedOutput() // #nosec G204 -- teste local
		t.Log(string(out), err)
	}

	// Quem calou sai da lista de vigias sem esperar outro check-in.
	agora = agora.Add(2 * time.Hour)
	if v = ver(); len(v.With) != 0 || !slices.ContainsFunc(v.Without, func(r watchNetRow) bool { return r.Prefix == "192.0.2.0/24" && r.On == 0 }) {
		t.Errorf("o vigia que calou: %+v", v)
	}
	desligado, _ := apiDoVigia(t, "0", &agora)
	if v, err := desligado.watchNets(ctx, nil, nil); err != nil || v == nil || v.Minutes != 0 || len(v.Without) != 0 {
		t.Errorf("desligado: %+v %v", v, err)
	}
}
