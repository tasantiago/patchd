// Package vpn acha as VPNs deste computador, para o "A VPN não conecta" da Central (docs/resolver.md): o programa, o
// servidor, se está ligada e como terminou a última tentativa. Só lê, com a conta de quem abriu a Central. Nenhuma
// senha ou chave é lida, e nada do que se acha vai ao servidor do patchd.
package vpn

import (
	"bufio"
	"cmp"
	"encoding/xml"
	"errors"
	"net"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/tasantiago/patchd/internal/texto"
	"github.com/tasantiago/patchd/internal/wevt"
)

// VPN é uma conexão configurada neste computador.
type VPN struct {
	Client  string // o programa, como ele se chama na tela
	Name    string // o nome da conexão; vazio: o programa não dá nome
	Servers []Server
	Up      bool // ligada agora
	Stopped bool // o serviço do programa está parado: ele não conecta
	Last    *Failure
}

// Server é o endereço de uma VPN. Port 0: ela usa UDP, que não responde a quem não é dela, e só o nome se confere.
type Server struct {
	Host string
	Port int
}

func (s Server) String() string {
	if s.Port == 0 {
		return s.Host
	}
	return net.JoinHostPort(s.Host, strconv.Itoa(s.Port))
}

// Failure é a última tentativa, quando falhou. Code é o erro do Windows (internal/errcode).
type Failure struct {
	At   time.Time
	Code uint32
}

const (
	maxVPNs     = 12
	maxServers  = 4
	maxName     = 80
	maxFile     = 1 << 20
	readTimeout = 10 * time.Second
)

// ErrUnknown: neste computador não dá para saber quais VPNs existem.
var ErrUnknown = errors.New("não dá para ler as VPNs neste computador")

// tidy junta o que as fontes acharam: sem repetir, com os nomes cortados e no máximo maxVPNs. As ligadas e as que têm
// servidor vêm antes.
func tidy(l []VPN) []VPN {
	var out []VPN
	for _, v := range l {
		v.Name = texto.Clip(strings.TrimSpace(texto.Clean(v.Name)), maxName)
		v.Servers = slices.DeleteFunc(slices.Clone(v.Servers), func(s Server) bool { return !validHost(s.Host) })
		slices.SortStableFunc(v.Servers, func(a, b Server) int { return cmp.Or(cmp.Compare(a.Host, b.Host), cmp.Compare(b.Port, a.Port)) })
		v.Servers = slices.Compact(v.Servers)
		v.Servers = v.Servers[:min(len(v.Servers), maxServers)]
		i := slices.IndexFunc(out, func(o VPN) bool { return o.Client == v.Client && o.Name == v.Name })
		if i < 0 {
			out = append(out, v)
			continue
		}
		o := &out[i]
		o.Up, o.Stopped, o.Last = o.Up || v.Up, o.Stopped || v.Stopped, cmp.Or(o.Last, v.Last)
		if len(o.Servers) == 0 {
			o.Servers = v.Servers
		}
	}
	rank := func(v VPN) int {
		switch {
		case v.Up:
			return 0
		case v.Last != nil:
			return 1
		case len(v.Servers) > 0:
			return 2
		}
		return 3
	}
	slices.SortStableFunc(out, func(a, b VPN) int { return cmp.Compare(rank(a), rank(b)) })
	return out[:min(len(out), maxVPNs)]
}

// validHost: um nome de computador ou um IP. O que vem dos arquivos do programa vai para uma conexão e para a tela.
func validHost(h string) bool {
	if net.ParseIP(h) != nil {
		return true
	}
	if h == "" || len(h) > 253 || strings.HasPrefix(h, "-") || strings.HasPrefix(h, ".") {
		return false
	}
	for _, r := range h {
		if r != '-' && r != '.' && r != '_' && (r < '0' || r > '9') && (r < 'a' || r > 'z') && (r < 'A' || r > 'Z') {
			return false
		}
	}
	return true
}

// parseServer lê "vpn.exemplo.org", "vpn.exemplo.org:10443" ou "https://vpn.exemplo.org/portal". def é a porta de quem
// não diz uma.
func parseServer(s string, def int) (Server, bool) {
	s = strings.TrimSpace(s)
	if _, rest, ok := strings.Cut(s, "://"); ok {
		s = rest
	}
	s, _, _ = strings.Cut(s, "/")
	host, port, err := net.SplitHostPort(s)
	if err != nil {
		host, port = strings.Trim(s, "[]"), ""
	}
	n := def
	if port != "" {
		if n, err = strconv.Atoi(port); err != nil || n < 1 || n > 65535 {
			return Server{}, false
		}
	}
	return Server{Host: host, Port: n}, validHost(host)
}

// parsePhonebook lê as conexões VPN do próprio Windows (rasphone.pbk): uma seção por conexão.
func parsePhonebook(text string) (out []VPN) {
	var name string
	var host, kind, strategy string
	flush := func() {
		if name != "" && kind == "2" { // RASET_Vpn: as outras são discadas ou PPPoE
			v := VPN{Client: "Windows", Name: name}
			port := 0
			switch strategy { // VpnStrategy: só o SSTP e o PPTP atendem por TCP
			case "1", "2":
				port = 1723
			case "5", "6":
				port = 443
			}
			if s, ok := parseServer(host, port); ok {
				v.Servers = []Server{s}
			}
			out = append(out, v)
		}
		name, host, kind, strategy = "", "", "", ""
	}
	sc := bufio.NewScanner(strings.NewReader(text))
	sc.Buffer(nil, 1<<20)
	for sc.Scan() {
		l := strings.TrimSpace(sc.Text())
		if strings.HasPrefix(l, "[") && strings.HasSuffix(l, "]") {
			flush()
			name = l[1 : len(l)-1]
			continue
		}
		k, v, ok := strings.Cut(l, "=")
		if !ok {
			continue
		}
		switch k {
		case "PhoneNumber":
			if host == "" { // a do primeiro dispositivo: a VPN só tem um
				host = v
			}
		case "Type":
			kind = v
		case "VpnStrategy":
			strategy = v
		}
	}
	flush()
	return out
}

// parseOpenVPN lê os "remote" de um .ovpn.
func parseOpenVPN(text string) (out []Server) {
	type remote struct{ host, port, proto string }
	port, proto := "1194", "udp"
	var l []remote
	sc := bufio.NewScanner(strings.NewReader(text))
	sc.Buffer(nil, 1<<20)
	for sc.Scan() {
		f := strings.Fields(sc.Text())
		if len(f) > 0 && strings.HasPrefix(f[0], "<") && f[0] != "<connection>" && f[0] != "</connection>" {
			break // a chave e o certificado vêm no fim: não interessam
		}
		if len(f) < 2 {
			continue
		}
		switch strings.ToLower(f[0]) {
		case "port", "rport":
			port = f[1]
		case "proto":
			proto = f[1]
		case "remote":
			r := remote{host: f[1]}
			if len(f) > 2 {
				r.port = f[2]
			}
			if len(f) > 3 {
				r.proto = f[3]
			}
			l = append(l, r)
		}
	}
	for _, r := range l {
		p := cmp.Or(r.port, port)
		if !strings.HasPrefix(strings.ToLower(cmp.Or(r.proto, proto)), "tcp") {
			p = "0"
		}
		n, err := strconv.Atoi(p)
		if err == nil && n >= 0 && n <= 65535 {
			out = append(out, Server{Host: strings.Trim(r.host, "[]"), Port: n})
		}
	}
	return out
}

// parseCisco lê o perfil do Cisco Secure Client (AnyConnect): um HostEntry por conexão.
func parseCisco(text []byte) (out []VPN) {
	var p struct {
		Hosts []struct {
			Name    string `xml:"HostName"`
			Address string `xml:"HostAddress"`
		} `xml:"ServerList>HostEntry"`
	}
	if xml.Unmarshal(text, &p) != nil {
		return nil
	}
	for _, h := range p.Hosts {
		if s, ok := parseServer(cmp.Or(strings.TrimSpace(h.Address), h.Name), 443); ok {
			out = append(out, VPN{Client: "Cisco Secure Client", Name: strings.TrimSpace(h.Name), Servers: []Server{s}})
		}
	}
	return out
}

// rasFailures: a última tentativa de cada conexão do Windows, das que falharam (evento 20227 do RasClient). A que
// conectou depois (20225) apaga a falha. Os eventos vêm do mais novo para o mais velho.
func rasFailures(l []wevt.Event) map[string]Failure {
	out, seen := map[string]Failure{}, map[string]bool{}
	for _, e := range l {
		if len(e.Data) < 3 || !strings.EqualFold(e.Provider, "RasClient") {
			continue
		}
		name := strings.TrimSpace(e.Data[2])
		if seen[name] {
			continue
		}
		seen[name] = true
		if e.ID == 20227 && len(e.Data) > 3 {
			if n, err := strconv.ParseUint(strings.TrimSpace(e.Data[3]), 10, 32); err == nil && n != 0 {
				out[name] = Failure{At: e.At, Code: uint32(n)}
			}
		}
	}
	return out
}

// parseNmcli lê "nmcli -t -f UUID,TYPE,STATE,NAME connection show": as VPNs do NetworkManager.
func parseNmcli(text string) (out []nmVPN) {
	for _, l := range strings.Split(text, "\n") {
		f := strings.SplitN(strings.TrimRight(l, "\r"), ":", 4)
		if len(f) == 4 && (f[1] == "vpn" || f[1] == "wireguard") {
			out = append(out, nmVPN{uuid: f[0], kind: f[1], VPN: VPN{Client: ofSystem, Name: strings.ReplaceAll(f[3], `\:`, ":"), Up: f[2] == "activated"}})
		}
	}
	return out
}

type nmVPN struct {
	uuid, kind string
	VPN
}

// ofSystem: a VPN configurada na tela de redes do Linux ou do macOS, sem programa à parte.
const ofSystem = "a VPN do sistema"

// nmServers lê o vpn.data do NetworkManager ("gateway = vpn.exemplo.org, cipher = AES…"): o servidor, e nada mais.
func nmServers(service, data string) (out []Server) {
	m, last := map[string]string{}, ""
	for _, p := range strings.Split(data, ",") {
		if k, v, ok := strings.Cut(p, "="); ok {
			last = strings.TrimSpace(k)
			m[last] = strings.TrimSpace(v)
		} else if last != "" { // "remote" com mais de um endereço
			m[last] += " " + strings.TrimSpace(p)
		}
	}
	switch service[strings.LastIndex(service, ".")+1:] {
	case "openconnect", "fortisslvpn":
		if s, ok := parseServer(m["gateway"], 443); ok {
			out = append(out, s)
		}
	case "openvpn":
		for _, r := range strings.Fields(m["remote"]) { // host[:porta[:protocolo]]
			f := append(strings.Split(r, ":"), "", "")
			s := Server{Host: f[0]}
			if f[2] == "tcp" || f[2] == "" && m["proto-tcp"] == "yes" {
				s.Port, _ = strconv.Atoi(cmp.Or(f[1], m["port"], "1194"))
			}
			out = append(out, s)
		}
	default: // IPsec, L2TP e os outros: UDP
		if s, ok := parseServer(cmp.Or(m["gateway"], m["address"], m["IPSec gateway"]), 0); ok {
			out = append(out, Server{Host: s.Host})
		}
	}
	return out
}

// parseScutil lê "scutil --nc list" do macOS: * (Connected) UUID IPSec "Nome" [IPSec].
func parseScutil(text string) (out []VPN) {
	for _, l := range strings.Split(text, "\n") {
		l = strings.TrimSpace(l)
		a, b := strings.Index(l, `"`), strings.LastIndex(l, `"`)
		if !strings.HasPrefix(l, "*") || a < 0 || b <= a {
			continue
		}
		out = append(out, VPN{Client: ofSystem, Name: l[a+1 : b], Up: strings.Contains(l[:a], "(Connected)")})
	}
	return out
}
