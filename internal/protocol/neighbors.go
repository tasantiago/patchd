package protocol

import (
	"errors"
	"fmt"
	"net/netip"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

// Os vizinhos (docs/vizinhos.md): as máquinas que o agente vê em volta, na mesma rede, para
// o painel mostrar as que ainda não têm o agente.

// CapabilityNeighbors: o agente executa o job vizinhos (a varredura da rede dele).
const CapabilityNeighbors = "vizinhos-v1"

// CapabilityNeighborPing: o agente sabe pingar e ler o TTL da resposta (docs/vizinhos.md, "Está ligado?").
const CapabilityNeighborPing = "vizinhos-ttl-v1"

// MaxNeighbors: quantos vizinhos vão num estado.
const MaxNeighbors = 256

// NeighborPorts: as portas sondadas nos vizinhos (as da descoberta do servidor): 445 e 3389 do
// Windows, 5986 do WinRM HTTPS e 22 do SSH.
var NeighborPorts = []int{445, 3389, 5986, 22}

// NeighborDetailPorts: com o servidor pedindo o detalhe, as de cima e as que dizem o tipo: 135
// (Windows), 23 (telnet), 80 e 443 (interface web), 515, 631 e 9100 (impressão), 548 e 5900
// (Mac), 554 (câmera) e 62078 (iPhone/iPad). Só TCP, uma tentativa de conexão em cada.
var NeighborDetailPorts = []int{445, 3389, 5986, 22, 135, 23, 80, 443, 515, 548, 554, 631, 5900, 9100, 62078}

// As fontes de um vizinho.
const (
	NeighborARP   = "arp"       // estava na tabela ARP da máquina (sem pacote a mais na rede)
	NeighborSweep = "varredura" // respondeu na varredura pedida pelo painel (job vizinhos)
	NeighborWatch = "vigia"     // o vigia da rede o viu (CheckinResponse.NeighborWatch)
)

// O TTL da resposta ao ping diz quem respondeu. Na mesma rede ele chega como saiu: 255 é a própria placa (a gerência da
// Intel, o Wake on LAN), ou um equipamento de rede; 128, o Windows; 64, o Linux e o macOS.
const (
	TTLCard    = 240 // deste para cima, a placa
	TTLWindows = 120 // acima deste, o Windows
	TTLUnix    = 60  // acima deste, o Linux ou o macOS
)

// NeighborPing: o vizinho respondeu. Só quando o servidor entende (CheckinResponse.NeighborTTL).
type NeighborPing struct {
	TTL int       `json:"ttl,omitempty"` // o da última resposta; 0: não responde ao ping, e uma porta de computador abriu
	At  time.Time `json:"at"`            // a última resposta
	// OnTTL: o TTL de quando o sistema respondeu por último. Com TTL de placa, diz que isto é um computador, e qual o sistema.
	OnTTL int `json:"on_ttl,omitempty"`
	// UpAt: quando o vigia o viu ligar. Ausente: já estava ligado quando o vigia chegou.
	UpAt *time.Time `json:"up_at,omitempty"`
}

// On: na última resposta, havia um sistema ligado, e não só a placa.
func (p *NeighborPing) On() bool { return p != nil && p.TTL < TTLCard }

// Check confere a resposta.
func (p *NeighborPing) Check() error {
	switch {
	case p == nil:
		return nil
	case p.TTL < 0 || p.TTL > 255 || p.OnTTL < 0 || p.OnTTL >= TTLCard:
		return errors.New("vizinho: TTL fora do intervalo")
	case p.At.IsZero() || p.UpAt != nil && p.UpAt.IsZero():
		return errors.New("vizinho: resposta sem data")
	}
	return nil
}

// NeighborWatchOrder: o servidor pediu a este agente para vigiar a própria rede.
type NeighborWatchOrder struct {
	Minutes int    `json:"minutes"`
	Net     string `json:"net"` // uma das redes do próprio agente, como ele a informou (192.0.2.10/24); outra, ele recusa
}

// Os limites do vigia.
const (
	MinWatchMinutes = 5
	MaxWatchMinutes = 60
)

// Neighbor: uma máquina vista em volta.
type Neighbor struct {
	IP     string    `json:"ip"`
	MAC    string    `json:"mac,omitempty"`  // aa:bb:cc:dd:ee:ff
	Name   string    `json:"name,omitempty"` // o nome pelo DNS reverso, visto da máquina
	Ports  []int     `json:"ports,omitempty"`
	Source string    `json:"source"`
	SeenAt time.Time `json:"seen_at"`
	// Detail (docs/vizinhos.md, "O que é cada vizinho"): o que o próprio equipamento disse, só
	// quando o servidor pede (CheckinResponse.NeighborDetail). Ausente no agente anterior.
	Detail *NeighborDetail `json:"detail,omitempty"`
	// Ping: está ligado? Ausente no agente anterior, e em quem nunca respondeu.
	Ping *NeighborPing `json:"ping,omitempty"`
}

// NeighborDetail: o que o vizinho diz de si, para o servidor dar o palpite do que ele é
// (internal/devclass). Texto de um equipamento qualquer da rede: curto, sem controle.
type NeighborDetail struct {
	Banners  map[string]string `json:"banners,omitempty"`  // ssh, telnet, http, https, cert (NeighborBannerKeys)
	Services []string          `json:"services,omitempty"` // os tipos anunciados no mDNS (_ipp._tcp...)
	Model    string            `json:"model,omitempty"`    // o modelo anunciado no mDNS (_device-info)
	NetBIOS  string            `json:"netbios,omitempty"`  // o nome NetBIOS
}

// Os limites do detalhe.
const (
	MaxNeighborBanner   = 160
	MaxNeighborServices = 16
	MaxNeighborModel    = 64
)

// NeighborBannerKeys: de onde vem cada texto: a primeira linha do SSH e do telnet, o título
// (ou o Server) da página web e o assunto do certificado HTTPS.
var NeighborBannerKeys = []string{"ssh", "telnet", "http", "https", "cert"}

var (
	servicePattern = regexp.MustCompile(`^_[a-z0-9-]{1,40}\._(tcp|udp)$`)
	netbiosPattern = regexp.MustCompile(`^[A-Za-z0-9!@#$%^&()'{}.~_ -]{1,15}$`)
)

// CleanBanner: o texto de um equipamento, pronto para o estado: uma linha, sem caracteres de
// controle nem espaços repetidos, cortado em MaxNeighborBanner bytes (sem partir caractere).
func CleanBanner(s string) string {
	s = strings.ToValidUTF8(s, "")
	s = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || r == '\uFFFD' {
			return ' '
		}
		return r
	}, s)
	s = strings.Join(strings.Fields(s), " ")
	for len(s) > MaxNeighborBanner {
		_, size := utf8.DecodeLastRuneInString(s)
		s = s[:len(s)-size]
	}
	return s
}

func printable(s string, max int) bool {
	return len(s) <= max && utf8.ValidString(s) && !strings.ContainsFunc(s, unicode.IsControl)
}

// Check confere o detalhe.
func (d *NeighborDetail) Check() error {
	if d == nil {
		return nil
	}
	if len(d.Banners) > len(NeighborBannerKeys) {
		return errors.New("vizinho: textos demais")
	}
	for k, v := range d.Banners {
		if !slices.Contains(NeighborBannerKeys, k) {
			return fmt.Errorf("vizinho: texto %q desconhecido", k)
		}
		if v == "" || !printable(v, MaxNeighborBanner) {
			return fmt.Errorf("vizinho: texto %q fora do formato", k)
		}
	}
	if len(d.Services) > MaxNeighborServices {
		return errors.New("vizinho: serviços mDNS demais")
	}
	for _, s := range d.Services {
		if !servicePattern.MatchString(s) {
			return fmt.Errorf("vizinho: serviço mDNS fora do formato %q", s)
		}
	}
	switch {
	case d.Model != "" && !printable(d.Model, MaxNeighborModel):
		return errors.New("vizinho: modelo fora do formato")
	case d.NetBIOS != "" && !netbiosPattern.MatchString(d.NetBIOS):
		return errors.New("vizinho: nome NetBIOS fora do formato")
	}
	return nil
}

var (
	macPattern  = regexp.MustCompile(`^[0-9a-f]{2}(:[0-9a-f]{2}){5}$`)
	hostPattern = regexp.MustCompile(`^[A-Za-z0-9_]([A-Za-z0-9_.-]{0,252})$`)
)

// Check confere o vizinho.
func (n Neighbor) Check() error {
	a, err := netip.ParseAddr(n.IP)
	switch {
	case err != nil || !a.Is4():
		return fmt.Errorf("vizinho: IPv4 inválido %q", n.IP)
	case a.IsLoopback() || a.IsMulticast() || a.IsUnspecified() || a == netip.AddrFrom4([4]byte{255, 255, 255, 255}):
		return fmt.Errorf("vizinho: endereço %s não é de uma máquina", n.IP)
	case n.MAC != "" && !macPattern.MatchString(n.MAC):
		return fmt.Errorf("vizinho: MAC inválido %q", n.MAC)
	case n.Name != "" && !hostPattern.MatchString(n.Name):
		return fmt.Errorf("vizinho: nome inválido %q", n.Name)
	case n.Source != NeighborARP && n.Source != NeighborSweep && n.Source != NeighborWatch:
		return fmt.Errorf("vizinho: fonte %q desconhecida", n.Source)
	case n.SeenAt.IsZero():
		return errors.New("vizinho: seen_at ausente")
	case len(n.Ports) > len(NeighborDetailPorts):
		return errors.New("vizinho: portas demais")
	}
	for _, p := range n.Ports {
		if !slices.Contains(NeighborDetailPorts, p) {
			return fmt.Errorf("vizinho: porta %d fora da lista", p)
		}
	}
	return errors.Join(n.Detail.Check(), n.Ping.Check())
}

// GuessOS: o palpite de sistema pelas portas que responderam ("windows", "ssh" ou "").
func GuessOS(ports []int) string {
	switch {
	case slices.Contains(ports, 445) || slices.Contains(ports, 3389) || slices.Contains(ports, 135) || slices.Contains(ports, 5986):
		return "windows"
	case slices.Contains(ports, 22):
		return "ssh"
	}
	return ""
}
