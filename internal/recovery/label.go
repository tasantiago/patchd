package recovery

import "github.com/tasantiago/patchd/internal/protocol"

var labels = map[string]string{
	protocol.RecoveryStopped:   "o serviço foi parado",
	protocol.RecoveryDisabled:  "o serviço foi desativado",
	protocol.RecoveryNoService: "o serviço foi apagado",
	protocol.RecoveryNoProgram: "o programa sumiu do computador",
	protocol.RecoveryHung:      "o agente travou",
	protocol.RecoveryBlocked:   "o serviço foi bloqueado de propósito",
	protocol.RecoveryUpdate:    "a versão nova não ficou de pé",
}

// Label diz o que houve, para as telas e os avisos.
func Label(problem string) string {
	if l := labels[problem]; l != "" {
		return l
	}
	return "o agente parou"
}
