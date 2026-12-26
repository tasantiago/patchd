package identity

import (
	"time"

	"github.com/tasantiago/patchd/internal/protocol"
)

// WaitEnrollFlag é a opção do install do agente que o deixa instalado, à espera do registro. O nome está no executável de quem a tem, e é por ele
// que o servidor sabe se pode usá-la no instalador que monta: o agente publicado pode ser anterior a ela.
const WaitEnrollFlag = "wait-enroll"

// NewMachine é o que o servidor grava ao registrar uma máquina.
type NewMachine struct {
	ID             string
	CredentialHash []byte
	AgentVersion   string
	Evidence       protocol.IdentityEvidence // como a máquina declarou (guardado cru)
	Keys           Keys                      // normalizadas (as que são comparadas)
}

// EnrollmentToken descreve um token de enrollment (nunca o segredo, que não é guardado). Ele vale dentro da rede e fora dela, pelo relé.
type EnrollmentToken struct {
	ID        int64
	Note      string
	CreatedAt time.Time
	ExpiresAt time.Time
	MaxUses   int
	Uses      int
	RevokedAt *time.Time
	RenewedAt *time.Time // quando ganhou o prazo de agora; nil: é o de quando foi criado
	LastUseAt *time.Time // quando o último computador entrou com ele
	Order     int64      // a ficha de provisionamento de que ele é (docs/provisionamento.md); 0: nenhuma
}

// Status resume o token para exibição.
func (t EnrollmentToken) Status(now time.Time) string {
	switch {
	case t.RevokedAt != nil:
		return RefusedRevoked
	case !t.ExpiresAt.IsZero() && !now.Before(t.ExpiresAt):
		return RefusedExpired
	case t.MaxUses > 0 && t.Uses >= t.MaxUses:
		return RefusedUsedUp
	default:
		return tokenValid
	}
}
