package vpn

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/wevt"
)

func resumo(l []VPN) string {
	var out []string
	for _, v := range l {
		s := v.Client + "/" + v.Name
		for _, x := range v.Servers {
			s += " " + x.String()
		}
		if v.Up {
			s += " ligada"
		}
		if v.Stopped {
			s += " parada"
		}
		if v.Last != nil {
			s += fmt.Sprintf(" erro %d", v.Last.Code)
		}
		out = append(out, s)
	}
	return strings.Join(out, "\n")
}

func confere(t *testing.T, tem []VPN, quer string) {
	t.Helper()
	if got := resumo(tem); got != quer {
		t.Errorf("tem:\n%s\n\nquero:\n%s", got, quer)
	}
}

func TestVPNsDoWindows(t *testing.T) {
	secao := func(nome, tipo, estrategia, servidor string) string {
		return "[" + nome + "]\r\nEncoding=1\r\nPBVersion=6\r\nType=" + tipo + "\r\nVpnStrategy=" + estrategia + "\r\nCustomAuthKey=0\r\n\r\nNETCOMPONENTS=\r\nms_msclient=1\r\n\r\nMEDIA=rastapi\r\nPort=VPN2-0\r\nDevice=WAN Miniport (IKEv2)\r\n\r\nDEVICE=vpn\r\nPhoneNumber=" + servidor + "\r\nAreaCode=\r\n\r\n"
	}
	pbk := secao("Trabalho", "2", "7", "vpn.exemplo.org") + secao("Trabalho (SSTP)", "2", "6", "vpn.exemplo.org:8443") + secao("Antiga", "2", "1", "192.0.2.9") + secao("Banda larga", "5", "0", "provedor") + secao("Ruim", "2", "6", "a b;c")
	confere(t, parsePhonebook(pbk), "Windows/Trabalho vpn.exemplo.org\nWindows/Trabalho (SSTP) vpn.exemplo.org:8443\nWindows/Antiga 192.0.2.9:1723\nWindows/Ruim")
	if l := parsePhonebook("sem seção\nType=2\nPhoneNumber=x\n"); len(l) != 0 {
		t.Errorf("%+v", l)
	}
}

func TestUltimaTentativa(t *testing.T) {
	ev := func(id int, min string, dados ...string) string {
		s := fmt.Sprintf(`<Event xmlns='http://schemas.microsoft.com/win/2004/08/events/event'><System><Provider Name='RasClient'/><EventID Qualifiers='0'>%d</EventID><Level>4</Level><TimeCreated SystemTime='2026-12-22T21:%s:00.0000000Z'/></System><EventData>`, id, min)
		for _, d := range dados {
			s += "<Data>" + d + "</Data>"
		}
		return s + "</EventData></Event>"
	}
	const conta = `EXEMPLO\ana`
	l := wevt.Parse(ev(20227, "40", "{A}", conta, "Trabalho", "691") + ev(20225, "30", "{B}", conta, "Trabalho", "Dial-in User = ") + ev(20225, "20", "{C}", conta, "Casa", "x") + ev(20227, "10", "{D}", conta, "Casa", "809") + ev(20227, "05", "{E}", conta, "Estranha", "abc") + ev(20227, "01", "{F}"))
	f := rasFailures(l)
	if len(f) != 1 || f["Trabalho"].Code != 691 || !f["Trabalho"].At.Equal(time.Date(2026, 12, 22, 21, 40, 0, 0, time.UTC)) {
		t.Errorf("%+v", f)
	}
}

func TestVPNsDosProgramas(t *testing.T) {
	ovpn := "client\ndev tun\nproto udp\nremote vpn.exemplo.org 1194\nremote vpn2.exemplo.org 443 tcp\n# remote comentado 1\nremote vpn3.exemplo.org\n<ca>\nremote nao.e.isto 1\n</ca>\n"
	confere(t, []VPN{{Client: "OpenVPN", Servers: parseOpenVPN(ovpn)}}, "OpenVPN/ vpn.exemplo.org vpn2.exemplo.org:443 vpn3.exemplo.org")
	confere(t, []VPN{{Servers: parseOpenVPN("proto tcp-client\nport 8443\nremote vpn.exemplo.org\nremote outra.exemplo.org 1194 udp\n")}}, "/ vpn.exemplo.org:8443 outra.exemplo.org")
	cisco := `<?xml version="1.0" encoding="UTF-8"?><AnyConnectProfile xmlns="http://schemas.xmlsoap.org/encoding/"><ServerList><HostEntry><HostName>Exemplo</HostName><HostAddress>vpn.exemplo.org/grupo</HostAddress></HostEntry><HostEntry><HostName>vpn2.exemplo.org</HostName></HostEntry><HostEntry><HostName>Dois nomes</HostName></HostEntry></ServerList></AnyConnectProfile>`
	confere(t, parseCisco([]byte(cisco)), "Cisco Secure Client/Exemplo vpn.exemplo.org:443\nCisco Secure Client/vpn2.exemplo.org vpn2.exemplo.org:443")
	if l := parseCisco([]byte("<x")); len(l) != 0 {
		t.Errorf("%+v", l)
	}
}

func TestVPNsDoLinuxEDoMac(t *testing.T) {
	nm := parseNmcli("a-1:vpn:activated:Trabalho\\: sede\nb-2:802-11-wireless:activated:Casa\nc-3:wireguard::wg0\nd-4:vpn::Outra\n\n")
	if len(nm) != 3 || nm[0].uuid != "a-1" || nm[1].kind != "wireguard" {
		t.Fatalf("%+v", nm)
	}
	confere(t, []VPN{nm[0].VPN, nm[1].VPN, nm[2].VPN}, "a VPN do sistema/Trabalho: sede ligada\na VPN do sistema/wg0\na VPN do sistema/Outra")
	const nmd = "org.freedesktop.NetworkManager."
	for _, c := range []struct{ service, data, quer string }{
		{nmd + "openvpn", "ca = /x/ca.pem, connection-type = tls, remote = vpn.exemplo.org:1194:udp, vpn2.exemplo.org:443:tcp, username = ana", "vpn.exemplo.org vpn2.exemplo.org:443"},
		{nmd + "openvpn", "remote = vpn.exemplo.org, proto-tcp = yes, port = 8443", "vpn.exemplo.org:8443"},
		{nmd + "openconnect", "gateway = vpn.exemplo.org, protocol = gp", "vpn.exemplo.org:443"},
		{nmd + "fortisslvpn", "gateway = vpn.exemplo.org:10443, user = ana", "vpn.exemplo.org:10443"},
		{nmd + "l2tp", "gateway = vpn.exemplo.org, ipsec-enabled = yes", "vpn.exemplo.org"},
		{nmd + "vpnc", "IPSec gateway = 192.0.2.1", "192.0.2.1"},
		{"", "", ""},
	} {
		var got []string
		for _, s := range nmServers(c.service, c.data) {
			got = append(got, s.String())
		}
		if g := strings.Join(got, " "); g != c.quer {
			t.Errorf("%s: %q, quero %q", c.service, g, c.quer)
		}
	}
	confere(t, parseScutil("Available network connection services in the current set (*=enabled):\n* (Disconnected)   B0C1 IPSec (L2TP)       \"Trabalho\"                       [IPSec]\n* (Connected)      D2E3 VPN (com.exemplo)  \"Sede \"\"2\"\"\" [VPN:com.exemplo]\n  (Disconnected)   F4 PPP \"Desligada\" [PPP]\n"),
		"a VPN do sistema/Trabalho\na VPN do sistema/Sede \"\"2\"\" ligada")
}

func TestServidorDaVPN(t *testing.T) {
	for v, quer := range map[string]string{
		"vpn.exemplo.org": "vpn.exemplo.org:443", " https://vpn.exemplo.org/portal ": "vpn.exemplo.org:443", "vpn.exemplo.org:10443": "vpn.exemplo.org:10443",
		"192.0.2.1:500": "192.0.2.1:500", "2001:db8::1": "[2001:db8::1]:443", "[2001:db8::1]:8443": "[2001:db8::1]:8443",
		"": "", "vpn exemplo": "", "vpn.exemplo.org:0": "", "vpn.exemplo.org:x": "", "-opcao": "", "vpn\x00": "", "a/b": "a:443",
	} {
		s, ok := parseServer(v, 443)
		if got := s.String(); ok != (quer != "") || ok && got != quer {
			t.Errorf("%q: %q %v, quero %q", v, got, ok, quer)
		}
	}
}

// As fontes se somam: a mesma conexão entra uma vez, a ligada vem na frente, e a que não tem nome de verdade fica sem servidor.
func TestJuntaAsVPNs(t *testing.T) {
	var muitas []VPN
	for i := range 20 {
		muitas = append(muitas, VPN{Client: "OpenVPN", Name: fmt.Sprint("n", i)})
	}
	if l := tidy(muitas); len(l) != maxVPNs {
		t.Errorf("%d", len(l))
	}
	confere(t, tidy([]VPN{
		{Client: "FortiClient"},
		{Client: "Windows", Name: "Trabalho", Servers: []Server{{"vpn.exemplo.org", 0}, {"vpn.exemplo.org", 0}, {"ruim ;", 1}}},
		{Client: "Windows", Name: "Trabalho", Last: &Failure{Code: 691}},
		{Client: "Cisco Secure Client", Name: strings.Repeat("a", 200), Up: true},
		{Client: "OpenVPN", Name: "b", Servers: []Server{{"b.exemplo.org", 443}}},
	}), "Cisco Secure Client/"+strings.Repeat("a", maxName)+" ligada\nWindows/Trabalho vpn.exemplo.org erro 691\nOpenVPN/b b.exemplo.org:443\nFortiClient/")
}

// Neste computador, seja qual for: a leitura de verdade não quebra, e o que ela diz serve para a tela.
func TestLeAsVPNsDeVerdade(t *testing.T) {
	l, err := Read(t.Context())
	t.Logf("%s (%v)", resumo(l), err)
	for _, v := range l {
		if v.Client == "" || len(v.Name) > 4*maxName {
			t.Errorf("%+v", v)
		}
		for _, s := range v.Servers {
			if !validHost(s.Host) {
				t.Errorf("%+v", s)
			}
		}
	}
}

func FuzzArquivosDeVPN(f *testing.F) {
	f.Add("[a]\nType=2\nPhoneNumber=vpn.exemplo.org\nVpnStrategy=6\n")
	f.Add("remote vpn.exemplo.org 443 tcp\n<ca>")
	f.Add("<AnyConnectProfile><ServerList><HostEntry><HostName>a</HostName></HostEntry></ServerList></AnyConnectProfile>")
	f.Add("a:vpn:activated:b")
	f.Add("remote = a:1:tcp, b, gateway = c:99999")
	f.Fuzz(func(t *testing.T, text string) {
		l := append(parsePhonebook(text), parseCisco([]byte(text))...)
		l = append(l, VPN{Client: "x", Servers: parseOpenVPN(text)}, VPN{Client: "y", Servers: nmServers("a.openvpn", text)}, VPN{Client: "z", Servers: nmServers("a.fortisslvpn", text)})
		for _, v := range parseNmcli(text) {
			l = append(l, v.VPN)
		}
		l = tidy(append(l, parseScutil(text)...))
		if len(l) > maxVPNs {
			t.Fatal(len(l))
		}
		for _, v := range l {
			for _, s := range v.Servers {
				if !validHost(s.Host) || s.Port < 0 || s.Port > 65535 {
					t.Fatalf("%+v", s)
				}
			}
			if strings.ContainsAny(v.Name, "\x00\n") {
				t.Fatalf("%q", v.Name)
			}
		}
	})
}
