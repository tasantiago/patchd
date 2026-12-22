package jobs

import (
	"encoding/json"
	"errors"
	"fmt"
)

// Não atrapalhar (docs/nao-atrapalhar.md): o job de campanha com quiet=true espera a reunião ou
// a apresentação de quem está no computador acabar. O agente devolve "adiado" e avisa quando a
// pessoa terminar, pelo mesmo caminho do "tentar assim que fechar". O campo só vai a agentes que
// anunciam protocol.CapabilityQuiet: os anteriores recusam o job com ele.

// ErrBusy: o job foi adiado porque o computador está em reunião ou apresentação. O texto não diz
// o programa nem quem está na chamada: isso não sai do computador.
var ErrBusy = errors.New("computador em reunião ou apresentação")

// MaxQuietAttempts: depois de tantos jobs de uma máquina na etapa, a campanha para de pedir que o
// agente espere. Fica bem abaixo do limite de tentativas da campanha: esperar uma reunião nunca
// vira falha nem pausa a campanha.
const MaxQuietAttempts = 8

// CanQuiet diz se o tipo de job sabe esperar a reunião: os que fecham programa, pesam na máquina
// ou reiniciam.
func CanQuiet(typ string) bool {
	return typ == TypeThirdParty || typ == TypeWinUpdate || typ == TypeReboot
}

// WithQuiet liga o "não atrapalhar" nos parâmetros de um job que sabe esperar.
func WithQuiet(typ string, params json.RawMessage) (json.RawMessage, error) {
	set := func(p any, on *bool) (json.RawMessage, error) {
		if err := json.Unmarshal(params, p); err != nil {
			return nil, fmt.Errorf("não atrapalhar: %w", err)
		}
		*on = true
		return json.Marshal(p)
	}
	switch typ {
	case TypeThirdParty:
		var p ThirdPartyParams
		return set(&p, &p.Quiet)
	case TypeWinUpdate:
		var p WinUpdateParams
		return set(&p, &p.Quiet)
	case TypeReboot:
		var p RebootParams
		return set(&p, &p.Quiet)
	}
	return params, nil
}
