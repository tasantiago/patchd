package panel

import "errors"

// AccountState: como está uma conta no AD (docs/contas-desativadas.md).
type AccountState string

const (
	AccountActive   AccountState = "ativa"
	AccountDisabled AccountState = "desativada"
	AccountExpired  AccountState = "vencida"   // a data de vencimento da conta passou (não a da senha)
	AccountMissing  AccountState = "apagada"   // não está na base de busca
	AccountUnknown  AccountState = "sem dados" // achada, mas a conta de leitura não enxerga a situação dela
)

// ErrAccountsOff: a conferência das contas não está configurada.
var ErrAccountsOff = errors.New("conferência das contas do AD desligada")
