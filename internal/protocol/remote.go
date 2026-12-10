package protocol

import (
	"encoding/base64"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// Acesso remoto pelo RustDesk (docs/acesso-remoto.md). O servidor do RustDesk (hbbs e hbbr)
// roda à parte; o patchd só diz ao cliente RustDesk de cada máquina qual servidor usar, com
// que chave, e que toda conexão precisa ser aceita por quem está na frente da máquina. O
// agente devolve o ID do RustDesk, que o painel usa para abrir o cliente do técnico.

// CapabilityRemoteAccess: o agente configura o RustDesk instalado e informa o ID.
const CapabilityRemoteAccess = "acesso-remoto-rustdesk-v1"

// CapabilityRemoteAccessUnattended: o agente executa o job acesso_remoto (a senha temporária
// para o acesso sem ninguém na máquina; precisa da caixa de cifragem da máquina).
const CapabilityRemoteAccessUnattended = "acesso-remoto-senha-v1"

// RemoteAccess vai no check-in quando o servidor tem o RustDesk configurado (Configuração ›
// Parâmetros). Ausente: o agente não mexe no RustDesk nem informa nada.
type RemoteAccess struct {
	// Server: o endereço do hbbs que as máquinas alcançam (host ou host:porta).
	Server string `json:"server"`
	// Key: a chave pública do servidor (o id_ed25519.pub do hbbs), em base64.
	Key string `json:"key"`
	// Relay: o endereço do mesmo servidor pelo relé na nuvem (docs/rele.md, seção 8), para a
	// máquina fora da rede: o IP (ou nome) público do relé, com a porta só se não for a 21116.
	// Vazio: fora da rede, o RustDesk não alcança o servidor.
	Relay string `json:"relay,omitempty"`
}

var (
	rustDeskHost = regexp.MustCompile(`^[A-Za-z0-9]([A-Za-z0-9-]{0,62})(\.[A-Za-z0-9]([A-Za-z0-9-]{0,62}))*$`)
	// O ID do RustDesk: os números que ele mostra, ou um ID trocado (--set-id): letras,
	// números, _ e -, de 6 a 16 (as regras do próprio RustDesk).
	rustDeskID = regexp.MustCompile(`^[A-Za-z0-9_-]{6,16}$`)
)

// ValidRustDeskServer confere o endereço do hbbs: um nome DNS ou IPv4, com a porta opcional.
func ValidRustDeskServer(s string) error {
	host, port, hasPort := strings.Cut(s, ":")
	switch {
	case s == "":
		return errors.New("vazio")
	case len(s) > 253:
		return errors.New("longo demais")
	case !rustDeskHost.MatchString(host):
		return fmt.Errorf("%q não é um nome de host ou IPv4", host)
	}
	if hasPort {
		n, err := strconv.Atoi(port)
		if err != nil || n < 1 || n > 65535 || strconv.Itoa(n) != port {
			return fmt.Errorf("porta %q inválida", port)
		}
	}
	return nil
}

// ValidRustDeskKey confere a chave pública: 32 bytes (ed25519) em base64.
func ValidRustDeskKey(k string) error {
	b, err := base64.StdEncoding.Strict().DecodeString(k)
	if err != nil || len(b) != 32 {
		return errors.New("a chave pública do RustDesk tem 44 caracteres em base64 (o conteúdo do id_ed25519.pub do hbbs)")
	}
	return nil
}

// ValidRustDeskID confere o ID do RustDesk de uma máquina.
func ValidRustDeskID(id string) bool { return rustDeskID.MatchString(id) }

// Check confere a configuração (o agente recusa a que não passa: ela vira argumento de um
// programa rodado como SYSTEM).
func (r RemoteAccess) Check() error {
	if err := ValidRustDeskServer(r.Server); err != nil {
		return fmt.Errorf("servidor do RustDesk: %w", err)
	}
	if r.Relay != "" {
		if err := ValidRustDeskServer(r.Relay); err != nil {
			return fmt.Errorf("servidor do RustDesk pelo relé: %w", err)
		}
		// O hbbr fica na porta seguinte à do encontro (o agente deriva: 21116 → 21117).
		if _, port, ok := strings.Cut(r.Relay, ":"); ok && port == "65535" {
			return errors.New("servidor do RustDesk pelo relé: a porta 65535 não deixa a seguinte para o relé (hbbr)")
		}
	}
	return ValidRustDeskKey(r.Key)
}

// RemoteAccessState vai no estado da máquina: o RustDesk dela. Ausente: o servidor não
// anunciou o RustDesk, a máquina não é Windows, ou o agente é anterior.
type RemoteAccessState struct {
	Installed bool `json:"installed"`
	// ID: o ID do RustDesk desta máquina ("" se ainda não leu).
	ID string `json:"id,omitempty"`
	// Configured: o RustDesk usa o servidor e a chave anunciados e só aceita conexão com
	// a aprovação de quem está na máquina.
	Configured bool `json:"configured"`
	// Server: o servidor que o RustDesk estava usando na última conferência (o anunciado,
	// quando Configured).
	Server string `json:"server,omitempty"`
	// ViaRelay: a máquina está fora da rede, e o RustDesk dela usa o servidor pelo relé.
	ViaRelay bool `json:"via_relay,omitempty"`
	// UnattendedUntil: há uma senha temporária valendo até esta hora (job acesso_remoto): a
	// conexão com ela entra sem o aceite na tela. Ausente: só com aprovação na tela.
	UnattendedUntil *time.Time `json:"unattended_until,omitempty"`
	Error           string     `json:"error,omitempty"`
	CheckedAt       time.Time  `json:"checked_at"`
}

// Check confere o estado recebido.
func (s RemoteAccessState) Check() error {
	switch {
	case s.ID != "" && !ValidRustDeskID(s.ID):
		return errors.New("acesso remoto: ID do RustDesk inválido")
	case s.Server != "" && ValidRustDeskServer(s.Server) != nil:
		return errors.New("acesso remoto: servidor inválido")
	case len(s.Error) > maxStateText:
		return errors.New("acesso remoto: erro longo demais")
	case s.CheckedAt.IsZero():
		return errors.New("acesso remoto: checked_at ausente")
	}
	return nil
}
