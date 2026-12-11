package vizinhos

import (
	"context"
	"net/netip"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/protocol"
)

func TestTabelaARP(t *testing.T) {
	proc := `IP address       HW type     Flags       HW address            Mask     Device
192.0.2.1        0x1         0x2         00:11:22:33:44:55     *        eth0
192.0.2.20       0x1         0x0         00:00:00:00:00:00     *        eth0
192.0.2.30       0x1         0x2         AA:BB:CC:DD:EE:0F     *        eth0
192.0.2.40       0x1         0x2         01:00:5e:00:00:fb     *        eth0
`
	got := ParseProcARP(strings.NewReader(proc))
	if len(got) != 2 || got[0].IP.String() != "192.0.2.1" || got[1].MAC != "aa:bb:cc:dd:ee:0f" {
		t.Fatalf("/proc/net/arp: %+v", got)
	}
	win := "\r\nInterface: 192.0.2.10 --- 0xb\r\n  Endereço IP           Endereço físico       Tipo\r\n" +
		"  192.0.2.1             00-11-22-33-44-55     dinâmico\r\n  192.0.2.255           ff-ff-ff-ff-ff-ff     estático\r\n" +
		"  224.0.0.22            01-00-5e-00-00-16     estático\r\n  192.0.2.31            a0-b1-c2-d3-e4-f5     dynamic\r\n"
	got = ParseArpA(win)
	if len(got) != 2 || got[0].MAC != "00:11:22:33:44:55" || got[1].IP.String() != "192.0.2.31" {
		t.Fatalf("Windows: %+v", got)
	}
	mac := "? (192.0.2.1) at 0:11:22:3:44:55 on en0 ifscope [ethernet]\n? (192.0.2.9) at (incomplete) on en0 ifscope [ethernet]\n"
	got = ParseArpA(mac)
	if len(got) != 1 || got[0].MAC != "00:11:22:03:44:55" {
		t.Fatalf("macOS: %+v", got)
	}
	for _, ruim := range []string{"", "00:11:22:33:44", "00:11:22:33:44:55:66", "zz:11:22:33:44:55", "000:11:22:33:44:55"} {
		if normMAC(ruim) != "" {
			t.Errorf("MAC %q aceito", ruim)
		}
	}
}

// rede falsa: a máquina é 192.0.2.10/24; respondem nas portas 192.0.2.20 (Windows) e
// 192.0.2.30 (SSH); 192.0.2.40 está ligada mas com tudo fechado (só aparece na tabela ARP).
type redeFalsa struct {
	mu     sync.Mutex
	arp    []Entry
	dials  atomic.Int64
	vistos map[netip.Addr]bool
}

func (r *redeFalsa) dial(_ context.Context, ip netip.Addr, port int) bool {
	r.dials.Add(1)
	r.mu.Lock()
	if r.vistos == nil {
		r.vistos = map[netip.Addr]bool{}
	}
	r.vistos[ip] = true
	r.mu.Unlock()
	switch ip.String() {
	case "192.0.2.20":
		return port == 445 || port == 3389
	case "192.0.2.30":
		return port == 22
	}
	return false
}

func (r *redeFalsa) readARP(context.Context) ([]Entry, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]Entry(nil), r.arp...), nil
}

func ip(s string) netip.Addr { return netip.MustParseAddr(s) }

func novo(r *redeFalsa, agora *time.Time) *Watcher {
	return &Watcher{
		Nets: func() []Net {
			return []Net{{Self: ip("192.0.2.10"), Prefix: netip.MustParsePrefix("192.0.2.10/24")}}
		},
		ARP:  r.readARP,
		Dial: r.dial,
		Lookup: func(_ context.Context, a netip.Addr) string {
			if a.String() == "192.0.2.20" {
				return "pc-sala-12.exemplo.local."
			}
			return ""
		},
		Now: func() time.Time { return *agora },
	}
}

func TestVizinhosPelaTabelaARP(t *testing.T) {
	agora := time.Date(2026, 12, 11, 3, 0, 0, 0, time.UTC)
	r := &redeFalsa{arp: []Entry{
		{IP: ip("192.0.2.20"), MAC: "aa:aa:aa:aa:aa:20"},
		{IP: ip("192.0.2.40"), MAC: "aa:aa:aa:aa:aa:40"},
		{IP: ip("192.0.2.10"), MAC: "aa:aa:aa:aa:aa:10"},   // a própria máquina
		{IP: ip("192.0.2.255"), MAC: "aa:aa:aa:aa:aa:ff"},  // o broadcast
		{IP: ip("198.51.100.7"), MAC: "aa:aa:aa:aa:aa:07"}, // outra rede
	}}
	w := novo(r, &agora)
	if w.Report() != nil {
		t.Fatal("desligado mandou vizinhos")
	}
	w.mu.Lock()
	w.on = true // sem a goroutine do SetEnabled
	w.mu.Unlock()
	w.Refresh(context.Background())
	got := w.Report()
	if len(got) != 2 || got[0].IP != "192.0.2.20" || got[1].IP != "192.0.2.40" {
		t.Fatalf("vizinhos: %+v", got)
	}
	if g := got[0]; g.Name != "pc-sala-12.exemplo.local" || len(g.Ports) != 2 || g.Source != protocol.NeighborARP || g.MAC != "aa:aa:aa:aa:aa:20" {
		t.Fatalf("vizinho 20: %+v", g)
	}
	for _, n := range got {
		if err := n.Check(); err != nil {
			t.Fatalf("vizinho fora do protocolo: %v", err)
		}
	}
	// Sondado há menos de um dia: não sonda de novo.
	antes := r.dials.Load()
	w.Refresh(context.Background())
	if r.dials.Load() != antes {
		t.Error("sondou de novo antes do prazo")
	}
	// Depois de uma semana sem aparecer, sai.
	r.mu.Lock()
	r.arp = r.arp[:1]
	r.mu.Unlock()
	agora = agora.Add(8 * 24 * time.Hour)
	w.Refresh(context.Background())
	if got := w.Report(); len(got) != 1 || got[0].IP != "192.0.2.20" {
		t.Fatalf("depois de uma semana: %+v", got)
	}
}

func TestVarreduraDaRede(t *testing.T) {
	agora := time.Date(2026, 12, 11, 3, 0, 0, 0, time.UTC)
	r := &redeFalsa{}
	w := novo(r, &agora)
	w.on = true
	// A varredura "faz" a tabela ARP: no fim, quem está ligado aparece nela.
	w.ARP = func(context.Context) ([]Entry, error) {
		return []Entry{{IP: ip("192.0.2.20"), MAC: "aa:aa:aa:aa:aa:20"}, {IP: ip("192.0.2.40"), MAC: "aa:aa:aa:aa:aa:40"}}, nil
	}
	det, err := w.Sweep(context.Background())
	if err != nil || !strings.Contains(det, "253 endereço(s) sondado(s) em 192.0.2.0/24; 3 vizinho(s) ligado(s), 2 com portas") {
		t.Fatalf("%q %v", det, err)
	}
	r.mu.Lock()
	if r.vistos[ip("192.0.2.10")] || r.vistos[ip("192.0.2.0")] || r.vistos[ip("192.0.2.255")] {
		t.Error("varreu a própria máquina, a rede ou o broadcast")
	}
	r.mu.Unlock()
	got := w.Report()
	if len(got) != 3 {
		t.Fatalf("vizinhos: %+v", got)
	}
	porIP := map[string]protocol.Neighbor{}
	for _, n := range got {
		porIP[n.IP] = n
		if n.Source != protocol.NeighborSweep {
			t.Errorf("%s: fonte %q", n.IP, n.Source)
		}
	}
	if porIP["192.0.2.30"].MAC != "" || len(porIP["192.0.2.30"].Ports) != 1 {
		t.Errorf("o SSH sem MAC: %+v", porIP["192.0.2.30"])
	}
	if porIP["192.0.2.40"].MAC != "aa:aa:aa:aa:aa:40" || len(porIP["192.0.2.40"].Ports) != 0 {
		t.Errorf("o ligado com tudo fechado: %+v", porIP["192.0.2.40"])
	}
	if porIP["192.0.2.20"].Name != "pc-sala-12.exemplo.local" {
		t.Errorf("o nome do Windows: %+v", porIP["192.0.2.20"])
	}
}

func TestAlvosDaVarredura(t *testing.T) {
	self := map[netip.Addr]bool{ip("10.1.2.3"): true}
	// Uma /16: só a /24 em volta da máquina.
	got := sweepTargets([]Net{{Self: ip("10.1.2.3"), Prefix: netip.MustParsePrefix("10.1.2.3/16")}}, self)
	if len(got) != 253 || got[0].String() != "10.1.2.1" || got[len(got)-1].String() != "10.1.2.254" {
		t.Fatalf("/16: %d %v..%v", len(got), got[0], got[len(got)-1])
	}
	// Uma /31 ou /32: nada.
	if got := sweepTargets([]Net{{Self: ip("10.9.9.9"), Prefix: netip.MustParsePrefix("10.9.9.9/31")}}, nil); len(got) != 0 {
		t.Fatalf("/31: %v", got)
	}
	// Muitas redes: no máximo MaxSweep.
	var nets []Net
	for i := range 8 {
		a := netip.AddrFrom4([4]byte{10, byte(i), 0, 5})
		nets = append(nets, Net{Self: a, Prefix: netip.PrefixFrom(a, 24)})
	}
	if got := sweepTargets(nets, nil); len(got) != MaxSweep {
		t.Fatalf("teto: %d", len(got))
	}
}

func TestLigarComecaAAtualizacao(t *testing.T) {
	agora := time.Now()
	r := &redeFalsa{arp: []Entry{{IP: ip("192.0.2.20"), MAC: "aa:aa:aa:aa:aa:20"}}}
	w := novo(r, &agora)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	w.SetEnabled(ctx, true)
	for i := 0; i < 200 && len(w.Report()) == 0; i++ {
		time.Sleep(10 * time.Millisecond)
	}
	if len(w.Report()) != 1 {
		t.Fatal("ligado, não atualizou")
	}
	w.SetEnabled(ctx, false)
	if w.Report() != nil {
		t.Fatal("desligado, continuou mandando")
	}
}

// A varredura não sonda de novo quem ela acabou de sondar: 253 endereços × 4 portas, e só.
func TestVarreduraNaoSondaDuasVezes(t *testing.T) {
	agora := time.Date(2026, 12, 11, 3, 0, 0, 0, time.UTC)
	r := &redeFalsa{}
	w := novo(r, &agora)
	w.on = true
	w.ARP = func(context.Context) ([]Entry, error) {
		return []Entry{{IP: ip("192.0.2.40"), MAC: "aa:aa:aa:aa:aa:40"}, {IP: ip("192.0.2.41"), MAC: "aa:aa:aa:aa:aa:41"}}, nil
	}
	if _, err := w.Sweep(context.Background()); err != nil {
		t.Fatal(err)
	}
	if n := r.dials.Load(); n != 253*int64(len(protocol.NeighborPorts)) {
		t.Fatalf("%d sondagens (esperado %d)", n, 253*len(protocol.NeighborPorts))
	}
}

// Desligar e religar atualiza na hora, e não só no próximo tique de 6 h.
func TestReligarAtualizaNaHora(t *testing.T) {
	agora := time.Now()
	r := &redeFalsa{arp: []Entry{{IP: ip("192.0.2.20"), MAC: "aa:aa:aa:aa:aa:20"}}}
	w := novo(r, &agora)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	w.SetEnabled(ctx, true)
	for i := 0; i < 200 && len(w.Report()) == 0; i++ {
		time.Sleep(10 * time.Millisecond)
	}
	w.SetEnabled(ctx, false)
	r.mu.Lock()
	r.arp = append(r.arp, Entry{IP: ip("192.0.2.21"), MAC: "aa:aa:aa:aa:aa:21"})
	r.mu.Unlock()
	w.SetEnabled(ctx, true)
	for i := 0; i < 200 && len(w.Report()) < 2; i++ {
		time.Sleep(10 * time.Millisecond)
	}
	if len(w.Report()) != 2 {
		t.Fatalf("religado, não atualizou: %+v", w.Report())
	}
}
