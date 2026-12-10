package jobs

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"time"
)

// TypeRemoteAccess (docs/acesso-remoto.md, seção 6): a senha temporária do RustDesk, para o
// acesso a uma máquina sem ninguém na frente. "liberar" leva a senha fechada para a caixa da
// máquina (o servidor não a guarda: mostra uma vez ao admin e esquece) e o fim da janela; o
// agente define a senha no RustDesk, aceita conexão por senha até o fim e, então, volta à
// aprovação na tela com uma senha aleatória que ninguém conhece. "encerrar" volta já.
const TypeRemoteAccess = "acesso_remoto"

// Ações do job.
const (
	RemoteAccessGrant = "liberar"
	RemoteAccessEnd   = "encerrar"
)

// MaxRemoteAccessWindow: a janela mais longa de acesso sem aprovação.
const MaxRemoteAccessWindow = 4 * time.Hour

// RemoteAccessParams são os parâmetros do job.
type RemoteAccessParams struct {
	Action string `json:"action"`
	// Until: o fim da janela (liberar). O agente recusa a que já passou ou que vai além de
	// MaxRemoteAccessWindow a partir de agora.
	Until time.Time `json:"until,omitempty"`
	// BoxKey: a impressão da chave da caixa que fechou a senha (liberar).
	BoxKey string `json:"box_key,omitempty"`
	// Sealed: a senha, fechada para a caixa da máquina (machinebox, PurposeRemoteAccess), em
	// base64 (liberar). Nunca em claro.
	Sealed string `json:"sealed,omitempty"`
}

// ParseRemoteAccessParams lê e confere os parâmetros (sem o relógio: o prazo é do agente).
func ParseRemoteAccessParams(raw json.RawMessage) (RemoteAccessParams, error) {
	var p RemoteAccessParams
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&p); err != nil {
		return p, fmt.Errorf("parâmetros do acesso_remoto ilegíveis: %w", err)
	}
	switch p.Action {
	case RemoteAccessGrant:
		if p.Until.IsZero() {
			return p, fmt.Errorf("liberar sem o fim da janela")
		}
		if !boxKeyIDPattern.MatchString(p.BoxKey) {
			return p, fmt.Errorf("impressão da caixa inválida")
		}
		b, err := base64.StdEncoding.DecodeString(p.Sealed)
		if err != nil || len(b) == 0 || len(b) > 8192 {
			return p, fmt.Errorf("senha fechada ilegível")
		}
	case RemoteAccessEnd:
		if !p.Until.IsZero() || p.BoxKey != "" || p.Sealed != "" {
			return p, fmt.Errorf("encerrar não leva senha nem prazo")
		}
	default:
		return p, fmt.Errorf("ação %q desconhecida (liberar ou encerrar)", p.Action)
	}
	return p, nil
}

// CheckWindow confere o fim da janela contra o relógio de quem executa.
func (p RemoteAccessParams) CheckWindow(now time.Time) error {
	switch {
	case !p.Until.After(now):
		return fmt.Errorf("a janela já terminou (%s)", p.Until.UTC().Format(time.RFC3339))
	case p.Until.Sub(now) > MaxRemoteAccessWindow+5*time.Minute: // folga para relógios diferentes
		return fmt.Errorf("janela de mais de %s", MaxRemoteAccessWindow)
	}
	return nil
}
