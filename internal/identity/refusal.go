package identity

import (
	"cmp"
	"fmt"
	"time"
)

// Por que o servidor recusou um registro.
const (
	RefusedUnknown = "desconhecido" // o servidor não conhece o token: é de outro servidor, ou foi digitado errado
	RefusedExpired = "expirado"
	RefusedUsedUp  = "esgotado"
	RefusedRevoked = "revogado"
	RefusedPort    = "porta" // o token é do relé e o computador veio direto, ou o contrário
)

// tokenValid é a situação do token que ainda registra.
const tokenValid = "válido"

// RefusedError é a recusa de um registro, com o token e o motivo. O errors.Is a reconhece como ErrEnrollmentRejected.
type RefusedError struct {
	TokenID int64 // zero: o servidor não conhece o token
	Reason  string
	detail  string
}

func (e *RefusedError) Error() string {
	if e.TokenID == 0 {
		return ErrEnrollmentRejected.Error() + ": token " + e.Reason
	}
	return fmt.Sprintf("%v: token %d %s", ErrEnrollmentRejected, e.TokenID, cmp.Or(e.detail, e.Reason))
}

func (e *RefusedError) Is(target error) bool { return target == ErrEnrollmentRejected }

// UnknownToken é a recusa do token que o servidor não conhece.
func UnknownToken() error { return &RefusedError{Reason: RefusedUnknown} }

// Refuses diz por que o token não registra um computador agora. nil: registra.
func (t EnrollmentToken) Refuses(now time.Time, viaRelay bool) error {
	if st := t.Status(now); st != tokenValid {
		return &RefusedError{TokenID: t.ID, Reason: st}
	}
	if why := t.RelayMismatch(viaRelay); why != "" {
		return &RefusedError{TokenID: t.ID, Reason: RefusedPort, detail: why}
	}
	return nil
}

// Renewable: o token aceita prazo novo. O revogado não volta, e o do relé já usado também não: serve a um computador só.
func (t EnrollmentToken) Renewable() bool { return t.RevokedAt == nil && (!t.Relay || t.Uses == 0) }

// Soon diz se o token que ainda registra computadores está para vencer: falta uma semana ou, no de prazo curto, um quarto dele. Só vale para o
// que já registrou alguém e serve a mais de um: é o do instalador que ficou na rede. O de menos de três dias vence quando quem o criou espera.
func (t EnrollmentToken) Soon(now time.Time) bool {
	start := t.CreatedAt
	if t.RenewedAt != nil {
		start = *t.RenewedAt
	}
	term := t.ExpiresAt.Sub(start)
	return !t.ExpiresAt.IsZero() && t.Status(now) == tokenValid && t.Uses > 0 && t.MaxUses != 1 && term >= 3*24*time.Hour &&
		t.ExpiresAt.Sub(now) <= min(7*24*time.Hour, term/4)
}

// RefusedEnrollment é um computador que tentou se registrar e não pôde. Ele não provou quem é: tudo aqui é o que ele disse de si.
type RefusedEnrollment struct {
	ID              int64
	Computer        string // Keys.Computer: um computador, uma linha
	TokenID         int64  // zero: o servidor não conhece o token
	Reason          string
	Hostname        string
	OSFamily        string
	AgentVersion    string
	Address         string // vazio pelo relé, que mostraria o endereço dele
	ViaRelay        bool
	Tries           int
	FirstAt, LastAt time.Time
}

// Computer é a chave de um computador que ainda não tem ID: o hardware ou, sem ele, a instalação.
func (k Keys) Computer() string {
	switch {
	case k.HardwareKey != "":
		return "hw:" + k.HardwareKey
	case k.InstallID != "":
		return "so:" + k.InstallID
	}
	return ""
}
