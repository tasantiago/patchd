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
	Account string    `json:"account"` // DOMINIO\usuario
	Since   time.Time `json:"since"`
	Until   time.Time `json:"until"`
	Problem string    `json:"problem,omitempty"` // o prazo acabou e o Windows recusou a retirada
}

var tempAdminAccount = regexp.MustCompile(`^[^\\/"\[\]:|<>+=;,?*@\x00-\x1f]{1,64}\\[^\\/"\[\]:|<>+=;,?*@\x00-\x1f]{1,63}$`)

// ValidTempAdmin: a conta de uma pessoa, com o domínio (ou o nome do computador). Os grupos e as contas do
// sistema o agente recusa pelo SID.
func ValidTempAdmin(account string) bool {
	return len(account) <= maxTempAdminAccount && tempAdminAccount.MatchString(account) && strings.TrimSpace(account) == account
}

// ClipTempAdmins corta o que vem do agente.
func ClipTempAdmins(l []TempAdmin) (out []TempAdmin) {
	for _, x := range clipList(l, MaxTempAdmins) {
		x.Account, x.Problem = diagLine(x.Account, maxTempAdminAccount), diagLine(x.Problem, maxDiagText)
		out = append(out, x)
	}
	return out
}
