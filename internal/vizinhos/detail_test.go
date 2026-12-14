package vizinhos

import (
	"context"
	"encoding/binary"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"golang.org/x/net/dns/dnsmessage"

	"github.com/tasantiago/patchd/internal/protocol"
)

// redeDetalhe: o AP (192.0.2.50: web e telnet), a impressora (192.0.2.60: web e 9100), o
// Windows (192.0.2.20) e a estação fechada (192.0.2.40). Conta as tentativas por porta.
type redeDetalhe struct {
	mu      sync.Mutex
	arp     []Entry
	porPort map[int]int
	extras  map[netip.Addr]bool // quem recebeu tentativa numa porta nova
}

func (r *redeDetalhe) dial(_ context.Context, a netip.Addr, port int) bool {
	r.mu.Lock()
	r.porPort[port]++
	if !slices.Contains(protocol.NeighborPorts, port) {
		r.extras[a] = true
	}
	r.mu.Unlock()
	open := map[string][]int{"192.0.2.50": {80, 23}, "192.0.2.60": {80, 9100}, "192.0.2.20": {135, 445, 3389}}[a.String()]
	return slices.Contains(open, port)
}

func (r *redeDetalhe) readARP(context.Context) ([]Entry, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]Entry(nil), r.arp...), nil
}

func novoDetalhe(r *redeDetalhe, agora *time.Time) *Watcher {
	return &Watcher{
		Nets:   func() []Net { return []Net{{Self: ip("192.0.2.10"), Prefix: netip.MustParsePrefix("192.0.2.10/24")}} },
		ARP:    r.readARP,
		Dial:   r.dial,
		Lookup: func(context.Context, netip.Addr) string { return "" },
		Now:    func() time.Time { return *agora },
		Banner: func(_ context.Context, a netip.Addr, port int) map[string]string {
			switch {
			case a.String() == "192.0.2.50" && port == 80:
				return map[string]string{"http": "3Com Wireless\n  Access Point"}
			case a.String() == "192.0.2.50" && port == 23:
				return map[string]string{"telnet": stripTelnet([]byte("\xff\xfb\x01\xff\xfb\x03Login: "))}
			case a.String() == "192.0.2.60" && port == 80:
				return map[string]string{"http": "HP LaserJet M404", "ftp": "ignorado"}
			}
			return nil
		},
		NetBIOS: func(_ context.Context, a netip.Addr) string {
			if a.String() == "192.0.2.20" {
				return "PC-EXEMPLO20"
			}
			return ""
		},
		MDNS: func(context.Context) map[netip.Addr]MDNSInfo {
			return map[netip.Addr]MDNSInfo{
				ip("192.0.2.60"): {Services: []string{"_ipp._tcp", "_http._tcp"}, Model: "LaserJet M404"},
				ip("192.0.2.99"): {Services: []string{"_ipp._tcp"}}, // fora da lista: ignorado
			}
		},
	}
}

func porIP(list []protocol.Neighbor) map[string]protocol.Neighbor {
	out := map[string]protocol.Neighbor{}
	for _, n := range list {
		out[n.IP] = n
	}
	return out
}

// TestDetalheDosVizinhos: sem o servidor pedir, nada muda (as portas de antes, sem detalhe);
// pedindo, as portas novas, os textos, o NetBIOS e o mDNS; o servidor deixando de pedir, volta
// ao formato de antes; a varredura sonda as portas novas só em quem está ligado.
func TestDetalheDosVizinhos(t *testing.T) {
	agora := time.Date(2026, 12, 14, 3, 0, 0, 0, time.UTC)
	r := &redeDetalhe{porPort: map[int]int{}, extras: map[netip.Addr]bool{}, arp: []Entry{
		{IP: ip("192.0.2.20"), MAC: "f8:bc:12:00:00:20"}, {IP: ip("192.0.2.40"), MAC: "aa:aa:aa:aa:aa:40"},
		{IP: ip("192.0.2.50"), MAC: "00:50:04:aa:bb:cc"}, {IP: ip("192.0.2.60"), MAC: "f4:ce:46:00:00:60"},
	}}
	w := novoDetalhe(r, &agora)
	w.mu.Lock()
	w.on = true
	w.mu.Unlock()
	ctx := context.Background()

	// Servidor anterior: só as portas de antes, sem detalhe.
	w.Refresh(ctx)
	if len(r.extras) != 0 {
		t.Fatalf("portas novas sem o servidor pedir: %v", r.extras)
	}
	for _, n := range w.Report() {
		if n.Detail != nil {
			t.Fatalf("detalhe sem o servidor pedir: %+v", n)
		}
	}

	// O servidor pede: a próxima atualização sonda de novo, com o detalhe.
	w.SetDetail(true)
	w.Refresh(ctx)
	got := porIP(w.Report())
	for _, n := range got {
		if err := n.Check(); err != nil {
			t.Errorf("%s fora do formato: %v", n.IP, err)
		}
	}
	ap, imp, win := got["192.0.2.50"], got["192.0.2.60"], got["192.0.2.20"]
	if !slices.Equal(ap.Ports, []int{23, 80}) || ap.Detail == nil || ap.Detail.Banners["http"] != "3Com Wireless Access Point" || ap.Detail.Banners["telnet"] != "Login:" {
		t.Errorf("AP: %+v %+v", ap, ap.Detail)
	}
	if !slices.Equal(imp.Ports, []int{80, 9100}) || imp.Detail == nil || !slices.Equal(imp.Detail.Services, []string{"_ipp._tcp", "_http._tcp"}) ||
		imp.Detail.Model != "LaserJet M404" || imp.Detail.Banners["http"] != "HP LaserJet M404" || imp.Detail.Banners["ftp"] != "" {
		t.Errorf("impressora: %+v %+v", imp, imp.Detail)
	}
	if !slices.Equal(win.Ports, []int{445, 3389, 135}) || win.Detail == nil || win.Detail.NetBIOS != "PC-EXEMPLO20" {
		t.Errorf("Windows: %+v %+v", win, win.Detail)
	}
	if n := got["192.0.2.40"]; n.Detail != nil || len(n.Ports) != 0 {
		t.Errorf("fechada: %+v", n)
	}
	if _, ok := got["192.0.2.99"]; ok {
		t.Error("o mDNS de fora da lista entrou")
	}

	// O servidor deixa de pedir (voltou para a versão anterior): o formato de antes.
	w.SetDetail(false)
	for _, n := range w.Report() {
		if n.Detail != nil || slices.ContainsFunc(n.Ports, func(p int) bool { return !slices.Contains(protocol.NeighborPorts, p) }) {
			t.Errorf("formato de antes: %+v", n)
		}
		if err := (protocol.Neighbor{IP: n.IP, MAC: n.MAC, Ports: n.Ports, Source: n.Source, SeenAt: n.SeenAt}).Check(); err != nil {
			t.Errorf("%s: %v", n.IP, err)
		}
	}

	// A varredura com o detalhe: as portas de antes nos 253 endereços; as novas, só nos ligados.
	w.SetDetail(true)
	r.mu.Lock()
	r.extras, r.porPort = map[netip.Addr]bool{}, map[int]int{}
	r.mu.Unlock()
	agora = agora.Add(25 * time.Hour) // a sondagem do dia venceu
	if _, err := w.Sweep(ctx); err != nil {
		t.Fatal(err)
	}
	if r.porPort[445] < 250 {
		t.Errorf("a varredura não sondou a rede: %d", r.porPort[445])
	}
	for a := range r.extras {
		if !slices.ContainsFunc(r.arp, func(e Entry) bool { return e.IP == a }) {
			t.Errorf("porta nova sondada em %s, que não está ligado", a)
		}
	}
	if len(r.extras) != 4 {
		t.Errorf("portas novas em %d endereço(s), quer 4: %v", len(r.extras), r.extras)
	}
	if ap := porIP(w.Report())["192.0.2.50"]; !slices.Contains(ap.Ports, 80) || ap.Detail == nil {
		t.Errorf("depois da varredura, o AP perdeu o detalhe: %+v", ap)
	}
}

// TestCumprimentos: o SSH, o telnet e a web (HTTP e HTTPS) de verdade, em portas locais.
func TestCumprimentos(t *testing.T) {
	ctx := context.Background()
	serve := func(t *testing.T, hello []byte) string {
		l, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { l.Close() })
		go func() {
			for {
				c, err := l.Accept()
				if err != nil {
					return
				}
				_, _ = c.Write(hello)
				time.Sleep(50 * time.Millisecond)
				c.Close()
			}
		}()
		return l.Addr().String()
	}
	if got := grabAt(ctx, "ssh", serve(t, []byte("SSH-2.0-OpenSSH_9.6p1 Ubuntu-3ubuntu13.5\r\n")), "x"); got["ssh"] != "SSH-2.0-OpenSSH_9.6p1 Ubuntu-3ubuntu13.5" {
		t.Errorf("ssh: %q", got)
	}
	if got := grabAt(ctx, "ssh", serve(t, []byte("HTTP/1.0 400\r\n")), "x"); got != nil {
		t.Errorf("não é SSH: %q", got)
	}
	tel := []byte("\xff\xfd\x18\xff\xfb\x01\xff\xfa\x18\x01\xff\xf0\r\nUser Access Verification\r\n\r\nUsername: ")
	if got := protocol.CleanBanner(grabAt(ctx, "telnet", serve(t, tel), "x")["telnet"]); got != "User Access Verification Username:" {
		t.Errorf("telnet: %q", got)
	}
	var ua, path string
	web := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ua, path = r.UserAgent(), r.URL.Path
		w.Header().Set("Server", "Virata-EmWeb/R6_2_0")
		_, _ = w.Write([]byte("<html><head><TITLE>3Com &amp; Wireless\nAP</TITLE></head></html>"))
	}))
	defer web.Close()
	if got := grabAt(ctx, "http", strings.TrimPrefix(web.URL, "http://"), "192.0.2.50"); got["http"] != "3Com & Wireless\nAP" || ua != "patchd-vizinhos" || path != "/" {
		t.Errorf("http: %q (ua %q, path %q)", got, ua, path)
	}
	semTitulo := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Server", "Virata-EmWeb/R6_2_0")
		_, _ = w.Write([]byte("ok"))
	}))
	defer semTitulo.Close()
	if got := grabAt(ctx, "http", strings.TrimPrefix(semTitulo.URL, "http://"), "x"); got["http"] != "Server: Virata-EmWeb/R6_2_0" {
		t.Errorf("http sem título: %q", got)
	}
	tlsWeb := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("<title>HPE OfficeConnect Switch</title>"))
	}))
	defer tlsWeb.Close()
	got := grabAt(ctx, "https", strings.TrimPrefix(tlsWeb.URL, "https://"), "x")
	if got["https"] != "HPE OfficeConnect Switch" || !strings.Contains(got["cert"], "Acme Co") {
		t.Errorf("https: %q", got)
	}
	// Porta fechada: nada, sem esperar o prazo.
	l, _ := net.Listen("tcp", "127.0.0.1:0")
	fechada := l.Addr().String()
	l.Close()
	inicio := time.Now()
	if got := grabAt(ctx, "http", fechada, "x"); got != nil || time.Since(inicio) > time.Second {
		t.Errorf("fechada: %q em %v", got, time.Since(inicio))
	}
	if grabBanners(ctx, ip("192.0.2.1"), 8080) != nil {
		t.Error("porta sem cumprimento")
	}
}

func TestNetBIOS(t *testing.T) {
	q := netbiosQuery(0x1234)
	if len(q) != 50 || q[12] != 0x20 || q[13] != 'C' || q[14] != 'K' || q[15] != 'A' || binary.BigEndian.Uint16(q[46:48]) != 0x21 {
		t.Fatalf("pergunta: % x", q)
	}
	resp := []byte{0x12, 0x34, 0x84, 0x00, 0, 0, 0, 1, 0, 0, 0, 0}
	resp = append(resp, q[12:46]...)                     // o nome
	resp = append(resp, 0, 0x21, 0, 1, 0, 0, 0, 0, 0, 0) // tipo, classe, TTL, tamanho
	resp = append(resp, 3)
	entrada := func(nome string, sufixo byte, flags uint16) []byte {
		b := []byte(nome + strings.Repeat(" ", 15-len(nome)))
		b = append(b, sufixo)
		return binary.BigEndian.AppendUint16(b, flags)
	}
	resp = append(resp, entrada("EXEMPLO", 0x00, 0x8400)...)      // o grupo
	resp = append(resp, entrada("PC-EXEMPLO01", 0x20, 0x0400)...) // o servidor de arquivos
	resp = append(resp, entrada("PC-EXEMPLO01", 0x00, 0x0400)...) // a estação
	if got := parseNetbios(resp, 0x1234); got != "PC-EXEMPLO01" {
		t.Errorf("nome: %q", got)
	}
	if parseNetbios(resp, 0x9999) != "" || parseNetbios(resp[:30], 0x1234) != "" || parseNetbios(nil, 0) != "" {
		t.Error("resposta errada aceita")
	}
}

func TestMDNS(t *testing.T) {
	var p dnsmessage.Parser
	if _, err := p.Start(mdnsQuestion(7)); err != nil {
		t.Fatal(err)
	}
	qs, err := p.AllQuestions()
	if err != nil || len(qs) != 2 || qs[0].Name.String() != "_services._dns-sd._udp.local." {
		t.Fatalf("pergunta: %v %v", qs, err)
	}
	b := dnsmessage.NewBuilder(nil, dnsmessage.Header{ID: 7, Response: true})
	_ = b.StartAnswers()
	svc := dnsmessage.MustNewName("_services._dns-sd._udp.local.")
	for _, s := range []string{"_ipp._tcp.local.", "_http._tcp.local.", "_IPP._tcp.local.", "lixo.local."} {
		_ = b.PTRResource(dnsmessage.ResourceHeader{Name: svc, Class: dnsmessage.ClassINET}, dnsmessage.PTRResource{PTR: dnsmessage.MustNewName(s)})
	}
	_ = b.StartAdditionals()
	_ = b.TXTResource(dnsmessage.ResourceHeader{Name: dnsmessage.MustNewName("Sala._device-info._tcp.local."), Class: dnsmessage.ClassINET},
		dnsmessage.TXTResource{TXT: []string{"osxvers=23", "model=MacBookPro18,1"}})
	msg, err := b.Finish()
	if err != nil {
		t.Fatal(err)
	}
	var info MDNSInfo
	parseMDNS(msg, &info)
	if !slices.Equal(info.Services, []string{"_ipp._tcp", "_http._tcp"}) || info.Model != "MacBookPro18,1" {
		t.Errorf("resposta: %+v", info)
	}
	parseMDNS([]byte{1, 2, 3}, &info) // lixo: não quebra
}
