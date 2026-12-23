package protocol

import (
	"regexp"
	"strings"
	"time"
)

// O administrador por tempo limitado (docs/admin-temporario.md): a pessoa entra no grupo de administradores
// do próprio computador e o agente a tira na hora marcada, mesmo sem contato com o servidor.
const (
	CapabilityTempAdmin = "admin-tempo-v1"
	MaxTempAdminMinutes = 8 * 60
	MaxTempAdmins       = 8
	maxTempAdminAccount = 128
)

// TempAdmin é uma pessoa que é administradora agora, no estado do check-in.
type TempAdmin struct {
	Account string    `json:"account"` // DOMINIO\usuario; no Mac, o nome curto da conta
	Since   time.Time `json:"since"`
	Until   time.Time `json:"until"`
	Problem string    `json:"problem,omitempty"` // o prazo acabou e o sistema recusou a retirada
}

var (
	tempAdminAccount    = regexp.MustCompile(`^[^\\/"\[\]:|<>+=;,?*@\x00-\x1f]{1,64}\\[^\\/"\[\]:|<>+=;,?*@\x00-\x1f]{1,63}$`)
	tempAdminMacAccount = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.+-]{0,62}$`)
)

// ValidTempAdmin: a conta de uma pessoa, com o domínio (ou o nome do computador); no Mac, só o nome curto. Os grupos e as
// contas do sistema quem recusa é o agente, pelo SID ou pelo número.
func ValidTempAdmin(account string) bool {
	return len(account) <= maxTempAdminAccount && strings.TrimSpace(account) == account &&
		(tempAdminAccount.MatchString(account) || tempAdminMacAccount.MatchString(account))
}

// ClipTempAdmins corta o que vem do agente.
func ClipTempAdmins(l []TempAdmin) (out []TempAdmin) {
	for _, x := range clipList(l, MaxTempAdmins) {
		x.Account, x.Problem = diagLine(x.Account, maxTempAdminAccount), diagLine(x.Problem, maxDiagText)
		out = append(out, x)
	}
	return out
}
