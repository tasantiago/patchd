package protocol

import (
	"errors"
	"fmt"
	"net"
	"net/netip"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/tasantiago/patchd/internal/machinebox"
	"github.com/tasantiago/patchd/internal/texto"
)

// MachineState é o estado volátil da máquina (Aula 12.1): interfaces de rede e espaço em
// disco. Vai em todo check-in, e o servidor guarda só o último.
//
// Fica fora do inventário de propósito. O inventário é versionado pelo hash: um conteúdo
// novo vira uma linha nova em inventory_reports, guardada com histórico. O espaço livre
// muda a cada hora e o IP muda a cada DHCP; dentro do hash, cada check-in viraria um
// inventário novo, e a tabela que a retenção segura voltaria a crescer sem parar.
type MachineState struct {
	Services    *RunningServices `json:"services,omitempty"`
	CollectedAt time.Time        `json:"collected_at"`
	Interfaces  []NetInterface   `json:"interfaces"`
	Disks       []Disk           `json:"disks"`
	// Users: quem está conectado (Aula 15.6). null = o agente não coleta (anterior à 15.6
	// ou SO sem suporte); [] = ninguém conectado.
	Users  []LoggedUser `json:"users"`
	Errors []string     `json:"errors,omitempty"` // falhas parciais da coleta
	// AllowedSigners (Aula 20.5b): a lista de organizações que o agente aceita na assinatura
	// dos instaladores de terceiros (-allowed-signers). null = o agente não informa (anterior
	// à 20.5b, ou fora do Windows); [] = sem lista, qualquer assinatura.
	AllowedSigners []string `json:"allowed_signers"`
	// JobKeys e ReleaseKeys (Aula 20.7): as impressões (12 hexadecimais) das chaves que o
	// agente aceita, a atual e a seguinte. O painel conta a frota antes de uma troca de chave.
	// Ausentes: agente anterior à 20.7.
	JobKeys     []string `json:"job_keys,omitempty"`
	ReleaseKeys []string `json:"release_keys,omitempty"`
	// BoxKey (Aula 21.3): a chave pública da caixa desta máquina (machinebox, base64). O
	// servidor fecha para ela os segredos que só esta máquina pode abrir (a senha da BIOS).
	// Ausente: agente anterior à 21.3, ou a chave não pôde ser criada.
	BoxKey string `json:"box_key,omitempty"`
	// BIOSCopy (docs/bios-senha.md, seção 9): o agente guarda no Registro a cópia de emergência
	// que vem no job bios_password. Ausente: o servidor não manda a cópia (um agente anterior
	// recusaria o campo novo).
	BIOSCopy bool `json:"bios_copy,omitempty"`
	// BIOSLegacy (docs/bios-senha.md, seção 11): o Registro desta máquina tem o marcador do .bat
	// com a senha da BIOS em uso, e o agente sabe lê-la na hora do job bios_password (campo
	// current_from). Só o fato vai no estado; a senha não sai da máquina. Ausente: sem marcador,
	// ou agente anterior (que recusaria o campo novo).
	BIOSLegacy bool `json:"bios_legacy,omitempty"`
	// WakeRelay (docs/wake-on-lan.md, Aula 22.2): o agente manda o pacote mágico para outra
	// máquina da sub-rede (job wake_on_lan). Ausente: o servidor não o escolhe como repetidor.
	WakeRelay bool `json:"wake_relay,omitempty"`
	// (O campo remote_access, o RustDesk da máquina, saiu com o RustDesk: o servidor ignora o
	// que um agente anterior ainda mandar.)
	// Neighbors (neighbors.go, docs/vizinhos.md): as máquinas em volta. Ausente: o servidor
	// não pediu (desligado), ou o agente é anterior.
	Neighbors []Neighbor `json:"neighbors,omitempty"`
	// Posture (posture.go, docs/seguranca-dispositivos.md): a segurança da máquina. O servidor a
	// guarda à parte (não fica no estado). Ausente: agente anterior.
	Posture *Posture `json:"posture,omitempty"`
	// Isolation (isolate.go, docs/isolar.md): a máquina está isolada da rede. O servidor o guarda à
	// parte. Ausente: não está (ou o agente é anterior).
	Isolation *Isolation `json:"isolation,omitempty"`
	// Baits (bait.go, docs/isca.md): as iscas mexidas nas últimas 24 horas. O servidor as guarda à
	// parte. Ausente: nenhuma (ou o agente é anterior, ou está desligado).
	Baits []BaitHit `json:"baits,omitempty"`
	// Experience (diag.go, docs/lentidao.md): a demora para ligar e os programas que fecham sozinhos. O
	// servidor a guarda à parte. Ausente: ainda não lida (ou o agente é anterior).
	Experience *Experience `json:"experience,omitempty"`
	// TempAdmins (tempadmin.go, docs/admin-temporario.md): quem é administrador por tempo limitado agora. O
	// servidor o guarda à parte. Ausente: ninguém (ou o agente é anterior).
	TempAdmins []TempAdmin `json:"temp_admins,omitempty"`
	// USB (usb.go, docs/pen-drives.md): os discos USB vistos nas últimas 24 horas. O servidor os guarda à
	// parte. Ausente: nenhum (ou o agente é anterior, ou está desligado).
	USB []USBDevice `json:"usb,omitempty"`
	// Mac (mac.go, docs/macos.md): o que só existe num Mac: quem pode autorizar a atualização, as
	// preferências e o andamento da que a TI encomendou. Ausente: outro sistema, ou agente anterior.
	Mac *MacState `json:"mac,omitempty"`
	// Linux (linux.go, docs/linux.md): o que só existe num Linux: até quando a distribuição tem suporte, a área de trabalho, o domínio e
	// o que está quebrado no gerenciador de pacotes. Ausente: outro sistema, ou agente anterior.
	Linux *LinuxState `json:"linux,omitempty"`
	// Central (docs/antivirus.md): o arquivo da Central sumiu do computador. Fica no estado. Ausente: está no lugar, o computador não é Windows, a
	// Central está desligada, ou o agente é anterior.
	Central *CentralGone `json:"central,omitempty"`
	// Support (support.go, docs/admin-local.md): a conta de suporte de que o patchd cuida neste Linux, e o que alguém mudou nela por fora. Fica no
	// estado. Ausente: o patchd ainda não trocou a senha dela com este agente, não deu para conferir, ou o agente é anterior.
	Support *SupportAccess `json:"support,omitempty"`
}

// CentralGone é o arquivo da Central que o agente pôs no computador e não está mais lá. Só um administrador ou o antivírus conseguem apagá-lo.
type CentralGone struct {
	Since  time.Time `json:"since"`            // desde quando o agente o vê faltar
	Reason string    `json:"reason,omitempty"` // o que o Windows disse, se o agente tentou pô-lo de volta e não conseguiu
}

// keyIDPattern: a impressão curta de uma chave (jobs.KeyID, release.KeyID).
var keyIDPattern = regexp.MustCompile(`^[0-9a-f]{12}$`)

// Limites da lista de organizações aceitas (Aula 20.5b) e das impressões de chave (20.7).
const (
	MaxKeyIDs         = 4
	MaxAllowedSigners = 32
	MaxSignerText     = 128
)

// LoggedUser é uma sessão de usuário aberta na máquina (Aula 15.6).
type LoggedUser struct {
	Account     string `json:"account"`                // DOMINIO\usuario (Windows) ou usuario (Linux)
	DisplayName string `json:"display_name,omitempty"` // nome de exibição: o do AD (Windows) ou o GECOS (Linux)
	Session     string `json:"session"`                // SessionConsole, SessionRDP, SessionSSH ou SessionTerminal
	Active      bool   `json:"active"`                 // false: sessão desconectada (Windows), aberta mas sem ninguém na tela
}

// Tipos de sessão do usuário.
const (
	SessionConsole  = "console"  // na frente da máquina (tela e teclado; a VM pelo console do hipervisor)
	SessionRDP      = "rdp"      // Área de Trabalho Remota
	SessionSSH      = "ssh"      // terminal remoto
	SessionTerminal = "terminal" // terminal local sem tela própria (pts sem host remoto)
)

// ValidSession diz se o tipo de sessão é conhecido.
func ValidSession(s string) bool {
	return s == SessionConsole || s == SessionRDP || s == SessionSSH || s == SessionTerminal
}

// NetInterface é uma interface de rede (sem a loopback).
type NetInterface struct {
	Name string   `json:"name"`
	MAC  string   `json:"mac,omitempty"`  // aa:bb:cc:dd:ee:ff
	IPv4 []string `json:"ipv4,omitempty"` // com o prefixo: 192.0.2.10/24
	IPv6 []string `json:"ipv6,omitempty"` // só os globais (os fe80:: de enlace ficam de fora)
	Up   bool     `json:"up"`
	// LocalMAC: MAC administrado localmente (bit 0x02 do primeiro byte). É o caso de
	// bridges, veth e VPNs, e do Wi-Fi com endereço aleatório. A placa de uma VM (Hyper-V,
	// VMware) usa MAC de fabricante e não é marcada: de dentro da VM, ela é a placa.
	LocalMAC bool `json:"local_mac,omitempty"`
}

// Disk é um volume local: partição montada (Linux, macOS) ou unidade fixa (Windows).
type Disk struct {
	Mount      string `json:"mount"`            // "/", "/home", "C:"
	FS         string `json:"fs,omitempty"`     // ext4, xfs, apfs, NTFS
	Device     string `json:"device,omitempty"` // /dev/sda2 (Linux e macOS)
	Model      string `json:"model,omitempty"`  // modelo do disco (Windows, Aula 12.1d)
	Bus        string `json:"bus,omitempty"`    // barramento: NVMe, SATA, USB... (Windows)
	TotalBytes uint64 `json:"total_bytes"`
	FreeBytes  uint64 `json:"free_bytes"` // disponível para um usuário comum
}

// Limites do estado. O agente corta antes de enviar; o servidor recusa o que passar.
const (
	MaxStateInterfaces = 64
	MaxStateAddrs      = 32 // por família, por interface
	MaxStateDisks      = 64
	MaxStateUsers      = 32
	MaxStateErrors     = 16
	maxStateText       = 256
	// MaxStateText: o maior texto de um campo do estado, em bytes (o agente corta nisso).
	MaxStateText = maxStateText
)

// IsLocalMAC diz se o MAC é administrado localmente.
func IsLocalMAC(mac net.HardwareAddr) bool { return len(mac) > 0 && mac[0]&0x02 != 0 }

// Check confere o estado recebido: tamanhos, MACs, endereços e espaço. O servidor descarta
// o estado inteiro (e mantém o check-in) quando ele não passa.
func (s MachineState) Check() error {
	if s.Services != nil {
		if err := s.Services.Check(); err != nil {
			return err
		}
	}
	switch {
	case s.CollectedAt.IsZero():
		return errors.New("collected_at ausente")
	case len(s.Interfaces) > MaxStateInterfaces:
		return fmt.Errorf("%d interfaces (máximo %d)", len(s.Interfaces), MaxStateInterfaces)
	case len(s.Disks) > MaxStateDisks:
		return fmt.Errorf("%d discos (máximo %d)", len(s.Disks), MaxStateDisks)
	case len(s.Users) > MaxStateUsers:
		return fmt.Errorf("%d usuários (máximo %d)", len(s.Users), MaxStateUsers)
	case len(s.Errors) > MaxStateErrors:
		return fmt.Errorf("%d erros (máximo %d)", len(s.Errors), MaxStateErrors)
	case len(s.AllowedSigners) > MaxAllowedSigners:
		return fmt.Errorf("%d organizações aceitas (máximo %d)", len(s.AllowedSigners), MaxAllowedSigners)
	case len(s.Neighbors) > MaxNeighbors:
		return fmt.Errorf("%d vizinhos (máximo %d)", len(s.Neighbors), MaxNeighbors)
	}
	for _, n := range s.Neighbors {
		if err := n.Check(); err != nil {
			return err
		}
	}
	for _, l := range [][]string{s.JobKeys, s.ReleaseKeys} {
		if len(l) > MaxKeyIDs {
			return fmt.Errorf("%d impressões de chave (máximo %d)", len(l), MaxKeyIDs)
		}
		for _, k := range l {
			if !keyIDPattern.MatchString(k) {
				return fmt.Errorf("impressão de chave fora do formato: %q", k)
			}
		}
	}
	if s.BoxKey != "" {
		if _, err := machinebox.ParsePublic(s.BoxKey); err != nil {
			return fmt.Errorf("chave da caixa: %w", err)
		}
	}
	for _, o := range s.AllowedSigners {
		if o == "" || len(o) > MaxSignerText || strings.ContainsFunc(o, func(r rune) bool { return r < 0x20 || r == 0x7f }) {
			return errors.New("organização aceita vazia, longa demais ou com caractere de controle")
		}
	}
	for i, n := range s.Interfaces {
		if err := n.check(); err != nil {
			return fmt.Errorf("interface %d: %w", i, err)
		}
	}
	for i, d := range s.Disks {
		if err := d.check(); err != nil {
			return fmt.Errorf("disco %d: %w", i, err)
		}
	}
	for i, u := range s.Users {
		if err := u.check(); err != nil {
			return fmt.Errorf("usuário %d: %w", i, err)
		}
	}
	for i, e := range s.Errors {
		if err := stateText("erro", e, false); err != nil {
			return fmt.Errorf("erro %d: %w", i, err)
		}
	}
	return nil
}

func stateText(campo, v string, vazioOK bool) error {
	switch {
	case v == "" && !vazioOK:
		return fmt.Errorf("%s vazio", campo)
	case len(v) > maxStateText:
		return fmt.Errorf("%s com mais de %d bytes", campo, maxStateText)
	case strings.ContainsFunc(v, func(r rune) bool { return r < 0x20 || r == 0x7f }):
		return fmt.Errorf("%s com caractere de controle", campo)
	}
	return nil
}

func (n NetInterface) check() error {
	if err := stateText("nome da interface", n.Name, false); err != nil {
		return err
	}
	if n.MAC != "" {
		if _, err := net.ParseMAC(n.MAC); err != nil {
			return errors.New("MAC inválido")
		}
	}
	if len(n.IPv4) > MaxStateAddrs || len(n.IPv6) > MaxStateAddrs {
		return errors.New("endereços demais")
	}
	for _, a := range n.IPv4 {
		if p, err := netip.ParsePrefix(a); err != nil || !p.Addr().Is4() {
			return fmt.Errorf("IPv4 inválido %q", a)
		}
	}
	for _, a := range n.IPv6 {
		if p, err := netip.ParsePrefix(a); err != nil || !p.Addr().Is6() || p.Addr().Is4In6() {
			return fmt.Errorf("IPv6 inválido %q", a)
		}
	}
	return nil
}

func (d Disk) check() error {
	if err := stateText("ponto de montagem", d.Mount, false); err != nil {
		return err
	}
	for _, f := range [][2]string{{"sistema de arquivos", d.FS}, {"dispositivo", d.Device}, {"modelo", d.Model}, {"barramento", d.Bus}} {
		if err := stateText(f[0], f[1], true); err != nil {
			return err
		}
	}
	if d.FreeBytes > d.TotalBytes {
		return fmt.Errorf("livre (%d) maior que o total (%d)", d.FreeBytes, d.TotalBytes)
	}
	return nil
}

func (u LoggedUser) check() error {
	if err := stateText("conta", u.Account, false); err != nil {
		return err
	}
	if err := stateText("nome de exibição", u.DisplayName, true); err != nil {
		return err
	}
	if !ValidSession(u.Session) {
		return fmt.Errorf("tipo de sessão desconhecido %q", u.Session)
	}
	return nil
}

// DropBadItems tira do estado as interfaces, os discos, os usuários e os erros que não passam
// na conferência, e diz quantos saíram e o primeiro motivo. Um item com defeito (um tipo de
// sessão que um agente mais novo conhece e este servidor não, um disco sem ponto de montagem)
// não leva junto o resto do estado; o que é do estado inteiro (collected_at, chaves, limites)
// continua no Check.
func (s *MachineState) DropBadItems() (dropped int, why error) {
	bad := func(what string, err error) bool {
		if err == nil {
			return false
		}
		dropped++
		if why == nil {
			why = fmt.Errorf("%s: %w", what, err)
		}
		return true
	}
	s.Interfaces = slices.DeleteFunc(s.Interfaces, func(i NetInterface) bool { return bad("interface", i.check()) })
	s.Disks = slices.DeleteFunc(s.Disks, func(d Disk) bool { return bad("disco", d.check()) })
	s.Users = slices.DeleteFunc(s.Users, func(u LoggedUser) bool { return bad("usuário", u.check()) })
	s.Errors = slices.DeleteFunc(s.Errors, func(e string) bool { return bad("erro", stateText("erro", e, false)) })
	return dropped, why
}

// PrimaryIPv4 escolhe o IPv4 que representa a máquina nas listas (sem o prefixo).
//
//  1. O endereço de onde veio o check-in, se a máquina o tem numa interface: é por ele que
//     ela fala com o servidor.
//  2. Senão (NAT, proxy, VPN no caminho), o primeiro IPv4 de uma interface ativa com MAC
//     de fabricante, fora do 169.254/16 (sem DHCP).
//  3. Senão, o primeiro IPv4 de uma interface ativa.
//
// "" quando a máquina não tem IPv4.
func (s MachineState) PrimaryIPv4(checkinAddr string) string {
	seen, _ := netip.ParseAddr(checkinAddr)
	seen = seen.Unmap()
	var fallback, best string
	for _, n := range s.Interfaces {
		for _, a := range n.IPv4 {
			p, err := netip.ParsePrefix(a)
			if err != nil {
				continue
			}
			ip := p.Addr()
			if seen.IsValid() && ip == seen {
				return ip.String()
			}
			if !n.Up || ip.IsLinkLocalUnicast() || ip.IsLoopback() {
				continue
			}
			if fallback == "" {
				fallback = ip.String()
			}
			if best == "" && !n.LocalMAC {
				best = ip.String()
			}
		}
	}
	if best != "" {
		return best
	}
	return fallback
}

// HasAddr diz se o IP (sem prefixo) está em alguma interface da máquina.
func (s MachineState) HasAddr(addr string) bool {
	ip, err := netip.ParseAddr(addr)
	if err != nil {
		return false
	}
	ip = ip.Unmap()
	for _, n := range s.Interfaces {
		for _, a := range append(append([]string{}, n.IPv4...), n.IPv6...) {
			if p, err := netip.ParsePrefix(a); err == nil && p.Addr() == ip {
				return true
			}
		}
	}
	return false
}

// NormalizeTexts deixa os textos do estado no que a conferência aceita: numa linha (controle
// vira espaço) e com no máximo MaxStateText bytes, sem partir um caractere. O agente chama
// antes de mandar, e o servidor antes de conferir (o agente anterior não cortava): uma
// mensagem de erro com a saída de um comando (várias linhas), ou um nome longo com acentos,
// fazia o servidor descartar o estado inteiro.
//
// Do mesmo jeito, os dois valores que a coleta não garante: o MAC fora do formato (os túneis
// do Linux, como o sit0, têm endereço de 4 ou 16 bytes, que net.ParseMAC recusa) fica vazio,
// e o espaço livre maior que o total (sistema de arquivos FUSE com conta errada) fica igual
// ao total.
func (s *MachineState) NormalizeTexts() {
	for i := range s.Interfaces {
		n := &s.Interfaces[i]
		n.Name = oneLine(n.Name)
		if n.MAC != "" {
			if _, err := net.ParseMAC(n.MAC); err != nil {
				n.MAC, n.LocalMAC = "", false
			}
		}
	}
	for i := range s.Disks {
		d := &s.Disks[i]
		d.Mount, d.FS, d.Device, d.Model, d.Bus = oneLine(d.Mount), oneLine(d.FS), oneLine(d.Device), oneLine(d.Model), oneLine(d.Bus)
		if d.FreeBytes > d.TotalBytes {
			d.FreeBytes = d.TotalBytes
		}
	}
	for i := range s.Users {
		s.Users[i].Account, s.Users[i].DisplayName = oneLine(s.Users[i].Account), oneLine(s.Users[i].DisplayName)
	}
	for i := range s.Errors {
		s.Errors[i] = oneLine(s.Errors[i])
	}
	s.Mac.normalize()
	s.Linux.normalize()
	s.Support = s.Support.normalize()
	if s.Central != nil {
		s.Central.Reason = oneLine(s.Central.Reason)
	}
}

func oneLine(v string) string {
	v = strings.Map(func(r rune) rune {
		if r < 0x20 || r == 0x7f {
			return ' '
		}
		return r
	}, v)
	return texto.Clip(v, MaxStateText)
}
