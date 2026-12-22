package vizinhos

import (
	"bufio"
	"context"
	"crypto/tls"
	"encoding/binary"
	"html"
	"io"
	"math/rand/v2"
	"net"
	"net/netip"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"golang.org/x/net/dns/dnsmessage"

	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/safego"
)

// O detalhe dos vizinhos (docs/vizinhos.md, "O que é cada vizinho"): só com o servidor pedindo
// (CheckinResponse.NeighborDetail), e só para quem já está na tabela ARP ou respondeu na
// varredura. Cada leitura é curta, com prazo e tamanho máximos, e nada é mandado além do
// mínimo para o equipamento se apresentar: o SSH e o telnet falam primeiro; na web, um GET /;
// no NetBIOS, a pergunta do nome; no mDNS, uma pergunta para a rede inteira.

const (
	bannerTimeout = 2 * time.Second
	maxRead       = 16 << 10
	mdnsWait      = 2 * time.Second
	userAgent     = "patchd-vizinhos"
)

// MDNSInfo: o que um endereço anunciou no mDNS.
type MDNSInfo struct {
	Services []string // _ipp._tcp...
	Model    string   // model= do _device-info
}

// SetDetail diz se o servidor entende o detalhe (o check-in diz). Ligado pela primeira vez,
// os vizinhos são sondados de novo, com o detalhe, na próxima atualização.
func (w *Watcher) SetDetail(on bool) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if on && !w.detail && w.kick != nil {
		select {
		case w.kick <- struct{}{}:
		default:
		}
	}
	w.detail = on
}

// describe: os textos dos serviços abertos e o nome NetBIOS de um vizinho.
func (w *Watcher) describe(ctx context.Context, ip netip.Addr, open []int) *protocol.NeighborDetail {
	d := &protocol.NeighborDetail{}
	if w.Banner != nil {
		var mu sync.Mutex
		var wg sync.WaitGroup
		for _, p := range open {
			if p != 22 && p != 23 && p != 80 && p != 443 {
				continue
			}
			wg.Add(1)
			go func() {
				defer wg.Done()
				var got map[string]string
				safego.Do(nil, "cumprimento de "+ip.String(), func() { got = w.Banner(ctx, ip, p) })
				mu.Lock()
				defer mu.Unlock()
				for k, v := range got {
					if v = protocol.CleanBanner(v); v != "" && slices.Contains(protocol.NeighborBannerKeys, k) {
						if d.Banners == nil {
							d.Banners = map[string]string{}
						}
						d.Banners[k] = v
					}
				}
			}()
		}
		wg.Wait()
	}
	if w.NetBIOS != nil {
		d.NetBIOS = w.NetBIOS(ctx, ip)
	}
	if d.Check() != nil { // nunca deveria: os textos já vêm limpos
		return nil
	}
	if d.Banners == nil && d.NetBIOS == "" {
		return nil
	}
	return d
}

// mergeMDNS pergunta no mDNS e junta o que cada vizinho anunciou.
func (w *Watcher) mergeMDNS(ctx context.Context) {
	if w.MDNS == nil {
		return
	}
	got := w.MDNS(ctx)
	if len(got) == 0 {
		return
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	for ip, info := range got {
		k := w.list[ip]
		if k == nil {
			continue
		}
		d := protocol.NeighborDetail{}
		if k.n.Detail != nil {
			d = *k.n.Detail
		}
		d.Services, d.Model = nil, ""
		for _, s := range info.Services {
			if len(d.Services) < protocol.MaxNeighborServices && !slices.Contains(d.Services, s) {
				d.Services = append(d.Services, s)
			}
		}
		if m := protocol.CleanBanner(info.Model); m != "" && len(m) <= protocol.MaxNeighborModel {
			d.Model = m
		}
		if d.Check() == nil {
			k.n.Detail = &d
		}
	}
}

// --- Os cumprimentos -----------------------------------------------------------------------

var (
	reTitle  = regexp.MustCompile(`(?is)<title[^>]*>(.*?)</title>`)
	reServer = regexp.MustCompile(`(?im)^server:\s*(.+)$`)
)

// grabBanners lê o que o serviço da porta diz de si: a primeira linha do SSH e do telnet, o
// título (ou o Server) da página web, o assunto do certificado HTTPS.
func grabBanners(ctx context.Context, ip netip.Addr, port int) map[string]string {
	kind := map[int]string{22: "ssh", 23: "telnet", 80: "http", 443: "https"}[port]
	if kind == "" {
		return nil
	}
	return grabAt(ctx, kind, net.JoinHostPort(ip.String(), strconv.Itoa(port)), ip.String())
}

// grabAt lê o cumprimento do serviço kind (ssh, telnet, http, https) em addr; host vai no
// cabeçalho Host do GET.
func grabAt(ctx context.Context, kind, addr, host string) map[string]string {
	ctx, cancel := context.WithTimeout(ctx, bannerTimeout)
	defer cancel()
	d := net.Dialer{Timeout: bannerTimeout}
	switch kind {
	case "ssh", "telnet":
		c, err := d.DialContext(ctx, "tcp", addr)
		if err != nil {
			return nil
		}
		defer c.Close()
		_ = c.SetDeadline(time.Now().Add(bannerTimeout))
		buf := make([]byte, 512)
		n, _ := io.ReadAtLeast(c, buf, 1)
		if kind == "ssh" {
			line, _, _ := strings.Cut(string(buf[:n]), "\n")
			if line = strings.TrimRight(line, "\r"); strings.HasPrefix(line, "SSH-") {
				return map[string]string{"ssh": line}
			}
			return nil
		}
		return map[string]string{"telnet": stripTelnet(buf[:n])}
	case "http":
		c, err := d.DialContext(ctx, "tcp", addr)
		if err != nil {
			return nil
		}
		defer c.Close()
		return httpTitle(c, host, "http")
	case "https":
		// #nosec G402 -- só lê o certificado e o título da página de um equipamento da rede
		// local (impressora, AP, switch), quase sempre com certificado próprio; nada é enviado
		// além do GET /, e nada do que vem é confiado além do texto.
		cfg := &tls.Config{InsecureSkipVerify: true, MinVersion: tls.VersionTLS10}
		td := tls.Dialer{NetDialer: &d, Config: cfg}
		c, err := td.DialContext(ctx, "tcp", addr)
		if err != nil {
			return nil
		}
		defer c.Close()
		out := httpTitle(c, host, "https")
		if tc, ok := c.(*tls.Conn); ok {
			if certs := tc.ConnectionState().PeerCertificates; len(certs) > 0 {
				s := certs[0].Subject
				parts := []string{}
				if s.CommonName != "" {
					parts = append(parts, s.CommonName)
				}
				parts = append(parts, s.Organization...)
				parts = append(parts, s.OrganizationalUnit...)
				if len(parts) > 0 {
					if out == nil {
						out = map[string]string{}
					}
					out["cert"] = strings.Join(parts, " · ")
				}
			}
		}
		return out
	}
	return nil
}

// httpTitle manda o GET / e lê o título da página (sem título, o Server).
func httpTitle(c net.Conn, host, key string) map[string]string {
	_ = c.SetDeadline(time.Now().Add(bannerTimeout))
	req := "GET / HTTP/1.0\r\nHost: " + host + "\r\nUser-Agent: " + userAgent + "\r\nAccept: text/html\r\nConnection: close\r\n\r\n"
	if _, err := io.WriteString(c, req); err != nil {
		return nil
	}
	body, _ := io.ReadAll(io.LimitReader(bufio.NewReader(c), maxRead))
	text := string(body)
	if m := reTitle.FindStringSubmatch(text); m != nil {
		if t := strings.TrimSpace(html.UnescapeString(m[1])); t != "" {
			return map[string]string{key: t}
		}
	}
	head, _, _ := strings.Cut(text, "\r\n\r\n")
	if m := reServer.FindStringSubmatch(head); m != nil {
		return map[string]string{key: "Server: " + strings.TrimSpace(m[1])}
	}
	return nil
}

// stripTelnet tira a negociação do telnet (IAC ...) e fica com o texto.
func stripTelnet(b []byte) string {
	var out []byte
	for i := 0; i < len(b); i++ {
		if b[i] == 0xff && i+1 < len(b) {
			switch {
			case b[i+1] >= 0xfb && b[i+1] <= 0xfe: // WILL, WONT, DO, DONT + opção
				i += 2
			case b[i+1] == 0xfa: // subnegociação até IAC SE
				for i+1 < len(b) && (b[i] != 0xff || b[i+1] != 0xf0) {
					i++
				}
				i++
			default:
				i++
			}
			continue
		}
		out = append(out, b[i])
	}
	return string(out)
}

// --- NetBIOS ---------------------------------------------------------------------------------

// netbiosQuery: a pergunta de "status do nó" (NBSTAT) para o nome "*".
func netbiosQuery(id uint16) []byte {
	q := make([]byte, 0, 50)
	q = binary.BigEndian.AppendUint16(q, id)
	q = append(q, 0, 0, 0, 1, 0, 0, 0, 0, 0, 0) // flags, 1 pergunta
	q = append(q, 0x20)
	name := append([]byte{'*'}, make([]byte, 15)...)
	for _, c := range name {
		q = append(q, 'A'+c>>4, 'A'+c&0x0f)
	}
	return append(q, 0, 0, 0x21, 0, 1) // fim do nome, NBSTAT, IN
}

// parseNetbios: o nome da máquina (o primeiro único com o sufixo 0x00).
func parseNetbios(b []byte, id uint16) string {
	if len(b) < 12 || binary.BigEndian.Uint16(b) != id || binary.BigEndian.Uint16(b[6:8]) == 0 {
		return ""
	}
	i := 12
	switch {
	case i < len(b) && b[i] == 0x20:
		i += 34
	case i < len(b) && b[i]&0xc0 == 0xc0:
		i += 2
	default:
		return ""
	}
	i += 10 // tipo, classe, TTL, tamanho
	if i >= len(b) {
		return ""
	}
	count := int(b[i])
	i++
	for range count {
		if i+18 > len(b) {
			return ""
		}
		name := strings.TrimRight(string(b[i:i+15]), " \x00")
		suffix, flags := b[i+15], binary.BigEndian.Uint16(b[i+16:i+18])
		i += 18
		if suffix == 0x00 && flags&0x8000 == 0 && name != "" {
			return name
		}
	}
	return ""
}

var netbiosName = func(ctx context.Context, ip netip.Addr) string {
	ctx, cancel := context.WithTimeout(ctx, time.Second)
	defer cancel()
	var d net.Dialer
	c, err := d.DialContext(ctx, "udp4", net.JoinHostPort(ip.String(), "137"))
	if err != nil {
		return ""
	}
	defer c.Close()
	dl, _ := ctx.Deadline()
	_ = c.SetDeadline(dl)
	id := uint16(rand.IntN(1 << 16)) // #nosec G404 G115 -- só para casar a resposta, não é segredo
	if _, err := c.Write(netbiosQuery(id)); err != nil {
		return ""
	}
	buf := make([]byte, 1024)
	n, err := c.Read(buf)
	if err != nil {
		return ""
	}
	name := parseNetbios(buf[:n], id)
	if (&protocol.NeighborDetail{NetBIOS: name}).Check() != nil {
		return ""
	}
	return name
}

// --- mDNS ------------------------------------------------------------------------------------

// mdnsQuestion: a pergunta "legada" (de uma porta qualquer, resposta direta para ela): os tipos
// de serviço anunciados e o modelo (_device-info).
func mdnsQuestion(id uint16) []byte {
	b := dnsmessage.NewBuilder(nil, dnsmessage.Header{ID: id})
	b.EnableCompression()
	_ = b.StartQuestions()
	for _, n := range []string{"_services._dns-sd._udp.local.", "_device-info._tcp.local."} {
		_ = b.Question(dnsmessage.Question{Name: dnsmessage.MustNewName(n), Type: dnsmessage.TypePTR, Class: dnsmessage.ClassINET})
	}
	out, _ := b.Finish()
	return out
}

var reService = regexp.MustCompile(`^(_[a-z0-9-]{1,40}\._(tcp|udp))\.local\.$`)

// parseMDNS lê uma resposta: os tipos de serviço (dos PTR do _services) e o model= dos TXT.
func parseMDNS(b []byte, into *MDNSInfo) {
	var p dnsmessage.Parser
	if _, err := p.Start(b); err != nil {
		return
	}
	_ = p.SkipAllQuestions()
	for {
		h, err := p.AnswerHeader()
		if err != nil {
			break
		}
		readRecord(&p, h, into)
	}
	_ = p.SkipAllAuthorities()
	for {
		h, err := p.AdditionalHeader()
		if err != nil {
			break
		}
		readRecord(&p, h, into)
	}
}

func readRecord(p *dnsmessage.Parser, h dnsmessage.ResourceHeader, into *MDNSInfo) {
	switch h.Type {
	case dnsmessage.TypePTR:
		r, err := p.PTRResource()
		if err != nil {
			return
		}
		if strings.EqualFold(h.Name.String(), "_services._dns-sd._udp.local.") {
			if m := reService.FindStringSubmatch(strings.ToLower(r.PTR.String())); m != nil && !slices.Contains(into.Services, m[1]) {
				into.Services = append(into.Services, m[1])
			}
		}
	case dnsmessage.TypeTXT:
		r, err := p.TXTResource()
		if err != nil {
			return
		}
		for _, t := range r.TXT {
			if v, ok := strings.CutPrefix(t, "model="); ok && into.Model == "" {
				into.Model = v
			}
		}
	default:
		_ = p.SkipAnswer()
	}
}

var queryMDNS = func(ctx context.Context) map[netip.Addr]MDNSInfo {
	c, err := net.ListenUDP("udp4", &net.UDPAddr{})
	if err != nil {
		return nil
	}
	defer c.Close()
	id := uint16(rand.IntN(1 << 16)) // #nosec G404 G115 -- só para casar a resposta
	dst := &net.UDPAddr{IP: net.IPv4(224, 0, 0, 251), Port: 5353}
	if _, err := c.WriteToUDP(mdnsQuestion(id), dst); err != nil {
		return nil
	}
	_ = c.SetReadDeadline(time.Now().Add(mdnsWait))
	out := map[netip.Addr]MDNSInfo{}
	buf := make([]byte, 9000)
	for range 512 {
		if ctx.Err() != nil {
			break
		}
		n, from, err := c.ReadFromUDPAddrPort(buf)
		if err != nil {
			break
		}
		ip := from.Addr().Unmap()
		info := out[ip]
		parseMDNS(buf[:n], &info)
		if len(info.Services) > 0 || info.Model != "" {
			out[ip] = info
		}
	}
	return out
}
