package protocol

import (
	"regexp"
	"slices"
)

// CapabilityLocalAdmin (docs/admin-local.md): o agente troca a senha do administrador de fábrica do
// Windows. Não anuncia o controlador de domínio, nem quem já tem o LAPS da Microsoft cuidando disso.
const CapabilityLocalAdmin = "admin-local-v1"

// CapabilityLocalAdminMac (docs/admin-local.md): o agente do macOS cria a conta de suporte que a TI escolheu e troca a senha
// dela. Os outros recusam o job com a conta.
const CapabilityLocalAdminMac = "admin-local-macos-v1"

// CapabilityMacTakeOver (docs/admin-local.md): o agente do macOS assume a conta de suporte com a senha que ela tem hoje, escolhida por
// uma pessoa. Os anteriores só aceitam as do sorteio, e recusam o job com outra.
const CapabilityMacTakeOver = "admin-local-assumir-v1"

var macSupportAccount = regexp.MustCompile(`^[a-z][a-z0-9_-]{1,30}$`)

// ValidMacSupport: o nome curto que a conta de suporte dos Macs pode ter: o que o macOS aceita, sem as contas do sistema.
func ValidMacSupport(name string) bool {
	return macSupportAccount.MatchString(name) && !slices.Contains([]string{"root", "daemon", "nobody", "guest"}, name)
}
