package visionone

import (
	"net/netip"
	"regexp"
	"slices"
	"strings"
	"time"
)

// Config é a integração: ligada, a região, o token selado (fora do JSON e da tela), o
// intervalo e o pedido de sincronização.
type Config struct {
	Enabled       bool
	Region        string
	SealedToken   []byte
	HasToken      bool
	IntervalHours int
	UpdatedBy     string
	UpdatedAt     time.Time
	SyncRequested *time.Time
	LastSync      *time.Time
	Status        Status
}

// DefaultConfig: desligada, nos Estados Unidos, a cada 6 horas.
func DefaultConfig() Config { return Config{Region: "us", IntervalHours: 6} }

// Status: o resultado da última sincronização, por seção (uma seção sem permissão ou sem
// créditos não apaga as outras).
type Status struct {
	Started   time.Time `json:"started"`
	Finished  time.Time `json:"finished"`
	Error     string    `json:"error,omitempty"` // a sincronização nem começou (token, chave, parque)
	Endpoints Section   `json:"endpoints"`
	CVEs      Section   `json:"cves"`
	Risk      Section   `json:"risk"`
}

// Section: deu certo (Count itens) ou o motivo da falha.
type Section struct {
	OK      bool   `json:"ok"`
	Count   int    `json:"count"`
	Matched int    `json:"matched"`
	Error   string `json:"error,omitempty"`
}

// Machine é uma máquina do patchd para o vínculo: o nome (do inventário) e os IPs.
type Machine struct {
	ID, Hostname string
	IPs          []string
}

// Via: como o dispositivo do Vision One foi ligado à máquina do patchd.
const (
	ViaName = "nome"
	ViaIP   = "ip"
)

// Matcher liga um dispositivo do Vision One a uma máquina do patchd: pelo nome curto (sem
// domínio, sem maiúsculas) quando só uma máquina tem esse nome; senão, pelo IP, quando só uma
// máquina tem algum dos IPs. Não funde identidades: só diz de qual máquina é a informação.
type Matcher struct {
	byName map[string][]string
	byIP   map[string][]string
	// foreign: quantos endpoints do Vision One têm cada nome curto (CountNames). Nome repetido
	// lá não identifica um computador: não liga pelo nome.
	foreign map[string]int
	// named: as máquinas que já têm o seu endpoint, pelo nome. Outro endpoint com o mesmo IP é outro computador: o endereço da casa de cada um
	// (192.168.0.x) se repete, e o do DHCP muda de dono.
	named map[string]bool
}

// CountNames conta os nomes da lista de endpoints do Vision One (a lista inteira, antes do
// vínculo): o nome só liga quando é único também lá.
func (m *Matcher) CountNames(names []string) {
	m.foreign, m.named = map[string]int{}, map[string]bool{}
	for _, n := range names {
		if k := ShortName(n); k != "" {
			m.foreign[k]++
		}
	}
	for k := range m.foreign {
		if id := m.nameOf(k); id != "" {
			m.named[id] = true
		}
	}
}

// nameOf: a única máquina com este nome curto, que também é único no Vision One.
func (m *Matcher) nameOf(short string) string {
	if ids := m.byName[short]; len(ids) == 1 && short != "localhost" && m.foreign[short] <= 1 {
		return ids[0]
	}
	return ""
}

// ShortName: o nome sem domínio, em minúsculas ("EQ1001.exemplo.local" → "eq1001").
func ShortName(n string) string {
	n = strings.ToLower(strings.TrimSpace(n))
	if i := strings.IndexByte(n, '.'); i > 0 {
		if _, err := netip.ParseAddr(n); err != nil { // um IP não é nome
			n = n[:i]
		}
	}
	return n
}

// sharedIPs: os gateways padrão das redes virtuais, iguais em todo computador que as tem.
var sharedIPs = map[netip.Addr]bool{
	netip.MustParseAddr("172.17.0.1"):    true, // docker0
	netip.MustParseAddr("192.168.122.1"): true, // virbr0 do libvirt
	netip.MustParseAddr("192.168.56.1"):  true, // host-only do VirtualBox
}

// identifyingIP: o endereço serve para o vínculo, isto é, identifica um computador. Ficam de
// fora o loopback, o não especificado, o multicast, o link-local (169.254.x.x, que o Windows
// põe nas placas desconectadas, e fe80::) e os gateways padrão das redes virtuais: eles se
// repetem em computadores diferentes, e o vínculo ligaria o dispositivo à máquina errada.
func identifyingIP(s string) (netip.Addr, bool) {
	a, err := netip.ParseAddr(strings.TrimSpace(s))
	if err != nil {
		return a, false
	}
	a = a.Unmap().WithZone("")
	ok := !a.IsLoopback() && !a.IsUnspecified() && !a.IsMulticast() && !a.IsLinkLocalUnicast() && !sharedIPs[a]
	return a, ok
}

// IdentifyingIP devolve o primeiro endereço que identifica um computador; vazio: nenhum.
func IdentifyingIP(ips []string) string {
	for _, ip := range ips {
		if a, ok := identifyingIP(ip); ok {
			return a.String()
		}
	}
	return ""
}

// NewMatcher indexa as máquinas.
func NewMatcher(ms []Machine) *Matcher {
	m := &Matcher{byName: map[string][]string{}, byIP: map[string][]string{}}
	for _, x := range ms {
		if n := ShortName(x.Hostname); n != "" {
			m.byName[n] = append(m.byName[n], x.ID)
		}
		seen := map[string]bool{}
		for _, ip := range x.IPs {
			if a, ok := identifyingIP(ip); ok && !seen[a.String()] {
				seen[a.String()] = true
				m.byIP[a.String()] = append(m.byIP[a.String()], x.ID)
			}
		}
	}
	return m
}

// Match: a máquina e como (vazio: nenhuma, ou mais de uma possível).
func (m *Matcher) Match(name string, ips []string) (string, string) {
	if id := m.nameOf(ShortName(name)); id != "" {
		return id, ViaName
	}
	var found []string
	for _, ip := range ips {
		a, ok := identifyingIP(ip)
		if !ok {
			continue
		}
		for _, id := range m.byIP[a.String()] {
			if !m.named[id] && !slices.Contains(found, id) {
				found = append(found, id)
			}
		}
	}
	if len(found) == 1 {
		return found[0], ViaIP
	}
	return "", ""
}

// EndpointRow é o endpoint guardado: o essencial para a segurança, e o vínculo.
type EndpointRow struct {
	AgentGUID, Name, Type, OSName, OSPlatform string
	IPs                                       []string
	Isolation                                 string
	EPPStatus, EPPVersion, EPPComponent       string
	EPPProducts, EPPPolicy                    string
	EPPLastConnected, EPPLastScanned          *time.Time
	EDRConnectivity, EDRStatus                string
	EDRLastConnected                          *time.Time
	MachineID, Via                            string
}

func ptr(t Time) *time.Time {
	if t.IsZero() {
		return nil
	}
	v := t.Time
	return &v
}

// RowOf: a linha do endpoint (sem o último usuário: não serve à segurança e é dado pessoal).
func RowOf(e Endpoint) EndpointRow {
	r := EndpointRow{AgentGUID: e.AgentGUID, Name: e.EndpointName, Type: e.Type, OSName: e.OSName, OSPlatform: e.OSPlatform, Isolation: e.IsolationStatus}
	if r.Name == "" {
		r.Name = e.DisplayName
	}
	r.IPs = append(r.IPs, e.IPAddresses...)
	if e.LastUsedIP != "" && !slices.Contains(r.IPs, e.LastUsedIP) {
		r.IPs = append(r.IPs, e.LastUsedIP)
	}
	if a := e.EPPAgent; a != nil {
		r.EPPStatus, r.EPPVersion, r.EPPComponent, r.EPPPolicy = a.Status, a.Version, a.ComponentVersion, a.PolicyName
		r.EPPProducts = strings.Join(a.ProductNames, ", ")
		r.EPPLastConnected, r.EPPLastScanned = ptr(a.LastConnected), ptr(a.LastScanned)
	}
	if s := e.EDRSensor; s != nil {
		r.EDRConnectivity, r.EDRStatus, r.EDRLastConnected = s.Connectivity, s.Status, ptr(s.LastConnected)
	}
	return r
}

// CVERow é uma CVE num dispositivo, com o vínculo.
type CVERow struct {
	DeviceID, DeviceName, CVE          string
	CVSS                               float64
	ExploitActivity, EventRisk, Status string
	ExploitAttempts                    int
	Published                          *time.Time
	KBs                                []string
	Linux                              []LinuxRemediation
	MachineID, Via                     string
}

// RiskRow: o risco de um dispositivo.
type RiskRow struct {
	DeviceID, DeviceName, OS string
	Score                    int
	MachineID, Via           string
}

// Limites do que se guarda de cada dispositivo: as CVEs mais exploradas primeiro.
const (
	maxKBs           = 20
	maxLinux         = 20
	MaxCVEsPerDevice = 500
)

// exploitRank: a ordem da exploração no mundo.
func exploitRank(l string) int {
	switch l {
	case "high":
		return 3
	case "medium":
		return 2
	case "low":
		return 1
	}
	return 0
}

// vulnIDPattern: um identificador de vulnerabilidade curto (CVE-2026-1234, ou o de um
// fabricante ou de outra base): letras, números e . _ : -. A mesma regra do banco (0093).
var vulnIDPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._:-]{0,63}$`)

// VulnID: o identificador como o patchd guarda (o CVE em maiúsculas); "" se não serve (o
// registro é ignorado, sem derrubar a gravação dos outros).
func VulnID(id string) string {
	id = strings.TrimSpace(id)
	if strings.HasPrefix(strings.ToUpper(id), "CVE-") {
		id = strings.ToUpper(id)
	}
	if !vulnIDPattern.MatchString(id) {
		return ""
	}
	return id
}

// CVERowsOf: as linhas das CVEs dos dispositivos, ligadas às máquinas.
func CVERowsOf(devs []VulnerableDevice, m *Matcher) []CVERow {
	var out []CVERow
	for _, d := range devs {
		id, via := m.Match(d.DeviceName, d.IP)
		seen := map[string]bool{}
		cves := slices.Clone(d.CVEs)
		slices.SortStableFunc(cves, func(a, b CVERecord) int {
			if r := exploitRank(b.ExploitActivity) - exploitRank(a.ExploitActivity); r != 0 {
				return r
			}
			if a.ExploitAttempts != b.ExploitAttempts {
				return b.ExploitAttempts - a.ExploitAttempts
			}
			switch {
			case a.CVSS > b.CVSS:
				return -1
			case a.CVSS < b.CVSS:
				return 1
			}
			return 0
		})
		kept := 0
		for _, c := range cves {
			if kept >= MaxCVEsPerDevice {
				break
			}
			cve := VulnID(c.ID)
			if cve == "" || seen[cve] || d.ID == "" {
				continue
			}
			seen[cve] = true
			kept++
			kbs := c.KBs()
			if len(kbs) > maxKBs {
				kbs = kbs[:maxKBs]
			}
			lin := c.Mitigation.Linux
			if len(lin) > maxLinux {
				lin = lin[:maxLinux]
			}
			out = append(out, CVERow{DeviceID: d.ID, DeviceName: d.DeviceName, CVE: cve, CVSS: c.CVSS, ExploitActivity: c.ExploitActivity,
				EventRisk: c.EventRisk, Status: c.MitigationStatus, ExploitAttempts: c.ExploitAttempts, Published: ptr(c.Published),
				KBs: kbs, Linux: lin, MachineID: id, Via: via})
		}
	}
	return out
}

// SyncResult é o resultado de uma sincronização: o estado e as seções que deram certo (nil:
// a seção falhou e fica como estava).
type SyncResult struct {
	Status    Status
	Endpoints []EndpointRow
	CVEs      []CVERow
	Risk      []RiskRow
}
