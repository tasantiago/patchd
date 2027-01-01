package api

import (
	"log/slog"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/devclass"
	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/settings"
	"github.com/tasantiago/patchd/internal/store"
)

func apiDoVigia(t *testing.T, minutos string, agora *time.Time) (*api, *store.Memory) {
	t.Helper()
	pass := func(v string) (string, error) { return v, nil }
	st := store.NewMemory()
	p := settings.New([]settings.Def{{Key: NeighborsKey, Group: "Agentes", Label: "Vizinhos", Check: pass}, {Key: NeighborWatchKey, Group: "Agentes", Label: "Vigia", Check: pass}},
		func(string) (string, bool) { return "", false }, store.NewMemory(), slog.New(slog.DiscardHandler))
	if _, err := p.Apply(t.Context(), map[string]string{NeighborsKey: "1", NeighborWatchKey: minutos}, "admin"); err != nil {
		t.Fatal(err)
	}
	return &api{store: st, logger: slog.New(slog.DiscardHandler), now: func() time.Time { return *agora }, params: p}, st
}

func placas(l ...protocol.NetInterface) *protocol.MachineState {
	return &protocol.MachineState{Interfaces: l}
}

// A rede que o agente vigia: a da placa por onde ele fala; sem isso, a da primeira placa de verdade.
func TestRedeDoVigia(t *testing.T) {
	sede := protocol.NetInterface{Name: "Ethernet", MAC: "f8:bc:12:00:00:01", IPv4: []string{"192.0.2.10/23"}, Up: true}
	wifi := protocol.NetInterface{Name: "Wi-Fi", MAC: "f8:bc:12:00:00:02", IPv4: []string{"198.51.100.10/24"}, Up: true}
	virtual := protocol.NetInterface{Name: "vEthernet", MAC: "00:15:5d:00:00:01", IPv4: []string{"172.16.0.1/20"}, Up: true}
	desligada, ponto := sede, sede
	desligada.Up = false
	ponto.IPv4 = []string{"192.0.2.10/32", "169.254.1.1/16", "lixo", "2001:db8::1/64"}
	for nome, c := range map[string]struct {
		st   *protocol.MachineState
		addr string
		quer string
	}{
		"a do endereço":        {placas(sede, wifi), "198.51.100.10", "198.51.100.10/24"},
		"com um encaminhador":  {placas(virtual, sede, wifi), "203.0.113.1", "192.0.2.10/23"},
		"dentro de uma VM":     {placas(virtual), "", "172.16.0.1/20"},
		"desligada":            {placas(desligada), "", ""},
		"sem rede para vigiar": {placas(ponto), "", ""},
		"sem estado":           {nil, "192.0.2.10", ""},
	} {
		if got := watchNet(c.st, c.addr); got != c.quer {
			t.Errorf("%s: %q, quer %q", nome, got, c.quer)
		}
	}
}

// Dois vigias por rede; o que some dá o lugar; o que muda de rede, sai pelo relé ou não sabe pingar também.
func TestEscolhaDoVigia(t *testing.T) {
	agora := time.Date(2027, 1, 4, 11, 0, 0, 0, time.UTC)
	a, _ := apiDoVigia(t, "10", &agora)
	sabe := []string{protocol.CapabilityNeighborPing}
	na := func(ip string) *protocol.MachineState {
		return placas(protocol.NetInterface{Name: "eth0", MAC: "f8:bc:12:00:00:01", IPv4: []string{ip}, Up: true})
	}
	r := httptest.NewRequest("POST", "/", nil)
	pede := func(id string, caps []string, st *protocol.MachineState) bool {
		o := a.watchOrder(r, id, caps, st)
		if o != nil && o.Minutes != 10 {
			t.Errorf("passo: %+v", o)
		}
		return o != nil
	}
	if pede("velho", nil, na("192.0.2.9/24")) {
		t.Error("o agente anterior virou vigia")
	}
	if !pede("a", sabe, na("192.0.2.10/24")) || !pede("b", sabe, na("192.0.2.11/24")) || pede("c", sabe, na("192.0.2.12/24")) {
		t.Fatal("quer dois por rede")
	}
	if !pede("d", sabe, na("198.51.100.12/24")) {
		t.Error("a outra rede ficou sem vigia")
	}
	if !pede("a", sabe, nil) { // este check-in não trouxe o estado
		t.Error("sem o estado, perdeu o lugar")
	}
	agora = agora.Add(70 * time.Minute)
	if !pede("b", sabe, na("192.0.2.11/24")) || pede("c", sabe, na("192.0.2.12/24")) {
		t.Fatal("ainda no prazo")
	}
	agora = agora.Add(10 * time.Minute) // o a calou
	if !pede("c", sabe, na("192.0.2.12/24")) || pede("a", sabe, na("192.0.2.10/24")) {
		t.Fatal("quem calou segurou o lugar")
	}
	if !pede("b", sabe, na("198.51.100.20/24")) || !pede("a", sabe, na("192.0.2.10/24")) { // o b mudou de rede
		t.Error("quem mudou de rede segurou o lugar")
	}
	desligado, _ := apiDoVigia(t, "0", &agora)
	if desligado.watchOrder(r, "a", sabe, na("192.0.2.10/24")) != nil {
		t.Error("desligado, pediu")
	}
}

// Está ligado? O TTL da placa num computador é desligado; numa impressora, é ela ligada.
func TestSituacaoNaTela(t *testing.T) {
	agora := time.Date(2027, 1, 4, 11, 0, 0, 0, time.UTC)
	a, _ := apiDoVigia(t, "5", &agora)
	velho := agora.Add(-3 * time.Hour)
	pc, nada, imp := deviceInfo{Kind: devclass.Windows, Installable: true}, deviceInfo{Kind: devclass.Unknown, Installable: true}, deviceInfo{Kind: devclass.Printer}
	for _, c := range []struct {
		p            *protocol.NeighborPing
		dev          deviceInfo
		power, texto string
	}{
		{nil, pc, "", ""},
		{&protocol.NeighborPing{TTL: 128, At: agora, OnTTL: 128}, pc, powerOn, "Ligado · Windows (TTL 128)"},
		{&protocol.NeighborPing{TTL: 64, At: agora, OnTTL: 64, UpAt: &agora}, nada, powerOn, "Ligado · Linux ou Mac (TTL 64) · desde "},
		{&protocol.NeighborPing{At: agora}, pc, powerOn, "Ligado · não responde ao ping"},
		{&protocol.NeighborPing{TTL: 255, At: agora}, pc, powerCard, "Desligado: só a placa de rede responde (TTL 255)"},
		{&protocol.NeighborPing{TTL: 255, At: agora, OnTTL: 64}, nada, powerCard, "Desligado: "},
		{&protocol.NeighborPing{TTL: 255, At: agora}, nada, powerCard, "computador desligado ou equipamento de rede"},
		{&protocol.NeighborPing{TTL: 255, At: agora}, imp, powerOn, "Ligado"},
		{&protocol.NeighborPing{TTL: 128, At: velho, OnTTL: 128}, pc, powerWas, "Visto ligado em "},
		{&protocol.NeighborPing{TTL: 255, At: velho}, pc, powerWas, "Só a placa de rede respondia em "},
	} {
		if v := a.powerOf(c.p, c.dev); v.Power != c.power || !strings.Contains(v.PowerLabel, c.texto) {
			t.Errorf("%+v: %+v", c.p, v)
		}
	}
}

// Quem avisa: o computador ligado que não está no parque, não foi dispensado e não é outro aparelho. Dois vigias que veem o
// mesmo são um aviso.
func TestQuemLigouSemAgente(t *testing.T) {
	agora := time.Date(2027, 1, 4, 11, 0, 0, 0, time.UTC)
	a, st := apiDoVigia(t, "5", &agora)
	ctx := t.Context()
	if _, err := st.SaveInventory(ctx, "maq-1", protocol.InventoryReport{SchemaVersion: 1, Hash: "x", OS: protocol.OSInfo{Family: "windows", Hostname: "PC900001"}}); err != nil {
		t.Fatal(err)
	}
	if err := st.SaveHostState(ctx, "maq-1", placas(protocol.NetInterface{Name: "eth0", MAC: "f8:bc:12:00:00:01", IPv4: []string{"192.0.2.10/24"}, Up: true}), ""); err != nil {
		t.Fatal(err)
	}
	ligou := agora.Add(-time.Minute)
	on := func(ttl int) *protocol.NeighborPing { return &protocol.NeighborPing{TTL: ttl, At: agora, OnTTL: ttl} }
	viz := []protocol.Neighbor{
		{IP: "192.0.2.10", MAC: "f8:bc:12:00:00:01", Ping: on(128)}, // tem o agente
		{IP: "192.0.2.40", MAC: "f8:bc:12:00:00:40", Name: "pc-exemplo40.exemplo.local", Ping: on(128)},
		{IP: "192.0.2.41", MAC: "f8:bc:12:00:00:41", Ping: &protocol.NeighborPing{TTL: 255, At: agora, OnTTL: 128}},                 // desligado
		{IP: "192.0.2.42", MAC: "f4:ce:46:00:00:42", Ports: []int{9100, 80}, Ping: on(64)},                                          // impressora
		{IP: "192.0.2.43", MAC: "da:a1:19:00:00:43", Ping: on(64)},                                                                  // celular
		{IP: "192.0.2.44", MAC: "f8:bc:12:00:00:44", Ping: &protocol.NeighborPing{TTL: 128, At: agora.Add(-time.Hour), OnTTL: 128}}, // faz tempo
		{IP: "192.0.2.45", Ports: []int{22}, Detail: &protocol.NeighborDetail{Banners: map[string]string{"ssh": "SSH-2.0-OpenSSH_9.6p1 Ubuntu-3"}}, Ping: on(64)},
	}
	a.noteUp("maq-1", &protocol.MachineState{Neighbors: viz})
	outra := viz[1]
	outra.Ping = &protocol.NeighborPing{TTL: 128, At: agora.Add(-2 * time.Minute), OnTTL: 128, UpAt: &ligou}
	a.noteUp("maq-2", &protocol.MachineState{Neighbors: []protocol.Neighbor{outra}})

	l, err := a.arrivals(ctx)
	if err != nil {
		t.Fatal(err)
	}
	por := map[string]string{}
	for _, x := range l {
		por[x.IP] = x.System
	}
	if len(l) != 2 || !strings.Contains(por["192.0.2.40"], "Windows (TTL 128)") || !strings.Contains(por["192.0.2.45"], "(TTL 64)") {
		t.Fatalf("%+v", l)
	}
	for _, x := range l {
		if x.IP == "192.0.2.40" && (!x.Up || !x.At.Equal(ligou) || !strings.Contains(x.Near, "PC900001")) {
			t.Errorf("a hora em que ligou é a do vigia que viu: %+v", x)
		}
	}

	// A etiqueta diz que o .45 é uma câmera: cala.
	if err := st.SetDeviceLabel(ctx, store.DeviceLabel{Key: labelKey("", "192.0.2.45"), Kind: string(devclass.Camera)}); err != nil {
		t.Fatal(err)
	}
	if l, err = a.arrivals(ctx); err != nil || len(l) != 1 || l[0].IP != "192.0.2.40" {
		t.Fatalf("com a etiqueta: %+v %v", l, err)
	}

	// A campainha toca uma vez por computador e por dia.
	toques := 0
	a.ring = func() { toques++ }
	for range 3 {
		if err := a.ringArrivals(ctx); err != nil {
			t.Fatal(err)
		}
	}
	if toques != 1 {
		t.Errorf("%d toques", toques)
	}
	x := arrival{n: viz[1]}
	if x.key(agora) != x.key(agora.Add(10*time.Hour)) || x.key(agora) == x.key(agora.Add(24*time.Hour)) {
		t.Error("um aviso por dia")
	}
	if x.unsure = true; x.key(agora) != x.key(agora.Add(240*time.Hour)) {
		t.Error("o duvidoso avisa uma vez só")
	}

	// Passados 20 minutos sem ninguém confirmar, não está mais "ligado agora".
	agora = agora.Add(arrivalRecent + time.Minute)
	if l, err = a.arrivals(ctx); err != nil || len(l) != 0 {
		t.Errorf("velhos: %+v %v", l, err)
	}
}
