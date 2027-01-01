package vizinhos

import (
	"context"
	"encoding/binary"
	"net/netip"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/protocol"
)

// O pacote do ping: a pergunta com o resumo certo, e a resposta lida com o TTL. O que não é resposta nossa não conta.
func TestPacoteDoPing(t *testing.T) {
	q := echoRequest(0x1234, 7)
	if q[0] != 8 || checksum(q) != 0 || binary.BigEndian.Uint16(q[6:]) != 7 {
		t.Fatalf("pergunta: % x", q)
	}
	r := slices.Clone(q)
	r[0], r[2], r[3] = 0, 0, 0
	p := append([]byte{0x45, 0, 0, 0, 0, 0, 0, 0, 128, 1, 0, 0, 192, 0, 2, 20, 192, 0, 2, 10}, r...)
	if from, seq, ttl, ok := echoReply(p, 0x1234); !ok || from != ip("192.0.2.20") || seq != 7 || ttl != 128 {
		t.Fatalf("resposta: %v %d %d %v", from, seq, ttl, ok)
	}
	for nome, mexe := range map[string]func([]byte) []byte{
		"outro id":            func(b []byte) []byte { b[24]++; return b },
		"é a pergunta":        func(b []byte) []byte { b[20] = 8; return b },
		"destino inacessível": func(b []byte) []byte { b[20] = 3; return b },
		"não é ICMP":          func(b []byte) []byte { b[9] = 17; return b },
		"IPv6":                func(b []byte) []byte { b[0] = 0x65; return b },
		"cabeçalho mentiroso": func(b []byte) []byte { b[0] = 0x4f; return b[:40] },
		"cabeçalho curto":     func(b []byte) []byte { b[0] = 0x41; return b },
		"cortado":             func(b []byte) []byte { return b[:25] },
		"vazio":               func([]byte) []byte { return nil },
	} {
		if _, _, _, ok := echoReply(mexe(slices.Clone(p)), 0x1234); ok {
			t.Errorf("%s: aceito", nome)
		}
	}
}

// A tabela ARP como o Windows a entrega em memória.
func TestTabelaARPDoWindowsEmMemoria(t *testing.T) {
	linha := func(mac [8]byte, n uint32, addr [4]byte, tipo uint32) []byte {
		b := binary.LittleEndian.AppendUint32(nil, 11)
		b = binary.LittleEndian.AppendUint32(b, n)
		b = append(append(b, mac[:]...), addr[:]...)
		return binary.LittleEndian.AppendUint32(b, tipo)
	}
	b := binary.LittleEndian.AppendUint32(nil, 5)
	b = append(b, linha([8]byte{0, 0x11, 0x22, 0x33, 0x44, 0x55}, 6, [4]byte{192, 0, 2, 1}, 3)...)
	b = append(b, linha([8]byte{0, 0x11, 0x22, 0x33, 0x44, 0x56}, 6, [4]byte{192, 0, 2, 2}, 2)...) // já descartada
	b = append(b, linha([8]byte{}, 0, [4]byte{192, 0, 2, 3}, 3)...)                                // ninguém respondeu
	b = append(b, linha([8]byte{1, 0, 0x5e, 0, 0, 0xfb}, 6, [4]byte{224, 0, 0, 251}, 4)...)
	got := parseIPNet(b) // a contagem diz 5, e só há 4
	if len(got) != 1 || got[0].IP != ip("192.0.2.1") || got[0].MAC != "00:11:22:33:44:55" {
		t.Fatalf("%+v", got)
	}
	if parseIPNet(nil) != nil || parseIPNet(b[:10]) != nil {
		t.Error("tabela cortada aceita")
	}
}

// rede em que os computadores ligam e desligam.
type redeViva struct {
	mu    sync.Mutex
	ttl   map[string]int    // responde ao ping com este TTL
	macs  map[string]string // está na rede (responde ao ARP)
	ports map[string][]int
	pings int
	dials map[string]int
}

func (r *redeViva) vigia(agora *time.Time) *Watcher {
	w := &Watcher{
		Nets: func() []Net {
			return []Net{{Self: ip("192.0.2.10"), Prefix: netip.MustParsePrefix("192.0.2.10/24")}, {Self: ip("198.51.100.1"), Prefix: netip.MustParsePrefix("198.51.100.1/24")}}
		},
		ARP: func(context.Context) (l []Entry, _ error) {
			r.mu.Lock()
			defer r.mu.Unlock()
			for a, m := range r.macs {
				l = append(l, Entry{IP: ip(a), MAC: m})
			}
			return l, nil
		},
		Dial: func(_ context.Context, a netip.Addr, port int) bool {
			r.mu.Lock()
			defer r.mu.Unlock()
			r.dials[a.String()]++
			return slices.Contains(r.ports[a.String()], port)
		},
		Lookup: func(context.Context, netip.Addr) string { return "" },
		Ping: func(_ context.Context, ips []netip.Addr) (map[netip.Addr]int, error) {
			r.mu.Lock()
			defer r.mu.Unlock()
			out := map[netip.Addr]int{}
			for _, a := range ips {
				r.pings++
				if v := r.ttl[a.String()]; v > 0 {
					out[a] = v
				}
			}
			return out, nil
		},
		Now: func() time.Time { return *agora },
	}
	w.on, w.ttl = true, true
	w.watch = watchState{on: true, order: protocol.NeighborWatchOrder{Minutes: 5, Net: "192.0.2.10/24"}}
	return w
}

func achado(t *testing.T, w *Watcher, a string) protocol.Neighbor {
	t.Helper()
	l := w.Report()
	i := slices.IndexFunc(l, func(n protocol.Neighbor) bool { return n.IP == a })
	if i < 0 {
		t.Fatalf("%s não está na lista: %+v", a, l)
	}
	if err := l[i].Check(); err != nil {
		t.Fatalf("%s: o servidor recusaria: %v", a, err)
	}
	return l[i]
}

// O pedido de 01/01/2027: TTL de placa é computador desligado com o Wake on LAN; quem liga aparece na volta seguinte, com a
// hora, e o servidor fica sabendo já. Um pacote perdido não é desligar.
func TestVigiaViuLigar(t *testing.T) {
	agora := time.Date(2027, 1, 4, 11, 0, 0, 0, time.UTC)
	r := &redeViva{dials: map[string]int{},
		ttl:   map[string]int{"192.0.2.20": 128, "192.0.2.30": 64, "192.0.2.40": 255, "198.51.100.9": 128},
		macs:  map[string]string{"192.0.2.20": "aa:aa:aa:aa:aa:20", "192.0.2.30": "aa:aa:aa:aa:aa:30", "192.0.2.40": "aa:aa:aa:aa:aa:40", "192.0.2.60": "aa:aa:aa:aa:aa:60"},
		ports: map[string][]int{"192.0.2.20": {445}, "192.0.2.60": {3389}}}
	w := r.vigia(&agora)
	avisos := 0
	w.OnUp = func() { avisos++ }
	ctx := context.Background()

	w.Watch(ctx)
	if avisos != 1 || r.pings != 253 { // a rede pedida, sem ele mesmo; a outra placa fica de fora
		t.Fatalf("primeira volta: %d aviso(s), %d pings", avisos, r.pings)
	}
	if n := achado(t, w, "192.0.2.20"); n.Ping == nil || n.Ping.TTL != 128 || !n.Ping.On() || n.Ping.UpAt != nil || n.Source != protocol.NeighborWatch {
		t.Fatalf("já estava ligado: %+v %+v", n, n.Ping)
	}
	if n := achado(t, w, "192.0.2.40"); n.Ping.On() || n.Ping.OnTTL != 0 {
		t.Fatalf("só a placa: %+v", n.Ping)
	}
	if n := achado(t, w, "192.0.2.60"); n.Ping == nil || n.Ping.TTL != 0 || !n.Ping.On() {
		t.Fatalf("firewall fechado para o ping, com a porta 3389 aberta: %+v", n.Ping)
	}

	// O 40 liga. Nada mais muda.
	agora = agora.Add(5 * time.Minute)
	r.ttl["192.0.2.40"], r.ports["192.0.2.40"] = 128, []int{135, 445}
	w.Watch(ctx)
	n := achado(t, w, "192.0.2.40")
	if avisos != 2 || n.Ping.UpAt == nil || !n.Ping.UpAt.Equal(agora) || n.Ping.TTL != 128 || !slices.Contains(n.Ports, 445) {
		t.Fatalf("ligou: %d aviso(s), %+v %+v", avisos, n, n.Ping)
	}
	ligou := *n.Ping.UpAt

	// Uma volta sem ninguém novo não avisa, e a hora de ligar fica.
	agora = agora.Add(5 * time.Minute)
	w.Watch(ctx)
	if n = achado(t, w, "192.0.2.40"); avisos != 2 || !n.Ping.UpAt.Equal(ligou) || !n.Ping.At.Equal(agora) {
		t.Fatalf("mesma situação: %d aviso(s), %+v", avisos, n.Ping)
	}

	// Desliga, e a placa passa a responder: fica o sistema que ele tinha, as portas de antes, e nenhuma sondagem.
	agora = agora.Add(25 * time.Hour)
	r.ttl["192.0.2.40"], r.ports["192.0.2.40"] = 255, nil
	antes := r.dials["192.0.2.40"]
	w.Watch(ctx)
	if n = achado(t, w, "192.0.2.40"); n.Ping.On() || n.Ping.OnTTL != 128 || n.Ping.UpAt != nil || !slices.Contains(n.Ports, 445) || r.dials["192.0.2.40"] != antes {
		t.Fatalf("desligou: %+v %+v, %d sondagens", n, n.Ping, r.dials["192.0.2.40"]-antes)
	}

	// O 20 some uma volta (pacote perdido) e volta: não ligou de novo. Some duas: ligou.
	agora = agora.Add(time.Minute)
	w.Watch(ctx)
	conta := avisos
	some := func(voltas int) {
		delete(r.ttl, "192.0.2.20")
		delete(r.macs, "192.0.2.20")
		for range voltas {
			agora = agora.Add(5 * time.Minute)
			w.Watch(ctx)
		}
		r.ttl["192.0.2.20"], r.macs["192.0.2.20"] = 128, "aa:aa:aa:aa:aa:20"
		agora = agora.Add(5 * time.Minute)
		w.Watch(ctx)
	}
	some(1)
	if avisos != conta {
		t.Error("um pacote perdido virou computador ligando")
	}
	some(2)
	if n = achado(t, w, "192.0.2.20"); avisos != conta+1 || n.Ping.UpAt == nil || !n.Ping.UpAt.Equal(agora) {
		t.Errorf("voltou depois de duas voltas: %d aviso(s), %+v", avisos-conta, n.Ping)
	}

	// Outro aparelho no mesmo endereço: nada do anterior vale.
	agora = agora.Add(5 * time.Minute)
	r.macs["192.0.2.20"], r.ttl["192.0.2.20"], r.ports["192.0.2.20"] = "aa:aa:aa:aa:aa:99", 255, nil
	w.Watch(ctx)
	if n = achado(t, w, "192.0.2.20"); n.MAC != "aa:aa:aa:aa:aa:99" || n.Ping.OnTTL != 0 || len(n.Ports) != 0 {
		t.Errorf("outro aparelho ficou com o passado do anterior: %+v %+v", n, n.Ping)
	}

	// O computador do vigia dormiu a noite toda: quem está ligado de manhã não "ligou agora".
	agora = agora.Add(12 * time.Hour)
	r.ttl["192.0.2.77"], r.macs["192.0.2.77"] = 128, "aa:aa:aa:aa:aa:77"
	w.Watch(ctx)
	if n = achado(t, w, "192.0.2.77"); n.Ping.UpAt != nil {
		t.Errorf("hora de ligar inventada: %+v", n.Ping)
	}
}

// O computador com o ping fechado desliga: a entrada some da tabela ARP, ou fica e a porta não abre.
func TestVigiaPelaPorta(t *testing.T) {
	agora := time.Date(2027, 1, 4, 11, 0, 0, 0, time.UTC)
	r := &redeViva{dials: map[string]int{}, ttl: map[string]int{}, macs: map[string]string{"192.0.2.60": "aa:aa:aa:aa:aa:60"}, ports: map[string][]int{"192.0.2.60": {445}}}
	w := r.vigia(&agora)
	avisos := 0
	w.OnUp = func() { avisos++ }
	w.Watch(context.Background())
	volta := func() {
		agora = agora.Add(5 * time.Minute)
		w.Watch(context.Background())
	}
	volta()
	if avisos != 1 || r.dials["192.0.2.60"] != len(protocol.NeighborPorts)+1 { // na segunda volta, só a porta que já se conhece
		t.Fatalf("%d aviso(s), %d sondagens", avisos, r.dials["192.0.2.60"])
	}
	r.ports = map[string][]int{}
	volta()
	volta()
	visto := achado(t, w, "192.0.2.60").Ping.At
	r.ports["192.0.2.60"] = []int{445}
	volta()
	if n := achado(t, w, "192.0.2.60"); avisos != 2 || !n.Ping.UpAt.Equal(agora) || !n.Ping.At.After(visto) {
		t.Fatalf("voltou: %d aviso(s), %+v", avisos, n.Ping)
	}
}

// O servidor não manda o agente olhar outra rede, e o que ele não entende não vai.
func TestVigiaSoNaPropriaRede(t *testing.T) {
	agora := time.Date(2027, 1, 4, 11, 0, 0, 0, time.UTC)
	r := &redeViva{dials: map[string]int{}, ttl: map[string]int{"192.0.2.20": 128}, macs: map[string]string{"192.0.2.20": "aa:aa:aa:aa:aa:20"}}
	w := r.vigia(&agora)
	for _, net := range []string{"203.0.113.0/24", "192.0.2.0/24", "192.0.0.0/16", "", "0.0.0.0/0"} {
		w.watch.order.Net = net
		w.Watch(context.Background())
	}
	w.watch.order.Net = "192.0.2.10/24"
	w.Away = func() bool { return true }
	w.Watch(context.Background())
	w.Away = nil
	w.on = false // os vizinhos desligados desligam o vigia
	w.Watch(context.Background())
	w.on = true
	if r.pings != 0 {
		t.Fatalf("pingou %d endereço(s) sem poder", r.pings)
	}
	w.Watch(context.Background())
	w.SetTTL(false)
	if n := achado(t, w, "192.0.2.20"); n.Ping != nil || n.Source != protocol.NeighborARP {
		t.Errorf("o servidor anterior recebeu o que não entende: %+v", n)
	}
	// A leitura de costume, sem o vigia, também pinga quem está na tabela, e só eles.
	w.SetTTL(true)
	r.pings = 0
	w.Refresh(context.Background())
	if n := achado(t, w, "192.0.2.20"); r.pings != 1 || n.Ping == nil || n.Ping.UpAt != nil {
		t.Errorf("leitura da tabela ARP: %d ping(s), %+v", r.pings, n.Ping)
	}
}

// O pedido do servidor liga o vigia, muda o passo e desliga. Fora dos limites, nada.
func TestPedidoDoVigia(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	agora := time.Now()
	r := &redeViva{dials: map[string]int{}, ttl: map[string]int{}, macs: map[string]string{}}
	w := r.vigia(&agora)
	w.watch = watchState{}
	conta := func() int { r.mu.Lock(); defer r.mu.Unlock(); return r.pings }
	espera := func(n int) {
		t.Helper()
		for range 500 {
			if conta() >= n {
				return
			}
			time.Sleep(10 * time.Millisecond)
		}
		t.Fatalf("%d pings, esperava %d", conta(), n)
	}
	for _, o := range []*protocol.NeighborWatchOrder{nil, {Minutes: 1, Net: "192.0.2.10/24"}, {Minutes: 600, Net: "192.0.2.10/24"}} {
		if w.SetWatch(ctx, o); w.watch.started {
			t.Fatalf("%+v ligou o vigia", o)
		}
	}
	w.SetWatch(ctx, &protocol.NeighborWatchOrder{Minutes: 5, Net: "192.0.2.10/24"})
	espera(253)
	w.SetWatch(ctx, &protocol.NeighborWatchOrder{Minutes: 5, Net: "192.0.2.10/24"}) // o mesmo pedido, a cada check-in: não recomeça
	time.Sleep(50 * time.Millisecond)
	if conta() != 253 {
		t.Fatalf("o mesmo pedido recomeçou a volta: %d", conta())
	}
	w.SetWatch(ctx, &protocol.NeighborWatchOrder{Minutes: 10, Net: "192.0.2.10/24"})
	espera(506)
	w.SetWatch(ctx, nil)
	w.Watch(ctx)
	if conta() != 506 {
		t.Error("desligado, pingou")
	}
}
