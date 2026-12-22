package api

import "github.com/tasantiago/patchd/internal/protocol"

// "Meu computador" (docs/meu-computador.md): a aba da Central que diz à pessoa o que está para
// atrapalhar o trabalho dela. O servidor só diz se ela aparece e se o ícone avisa: o que o agente lê
// ali responde à própria pessoa e não vem para cá.

// MyComputerKey: "0" (desligada), protocol.MyComputerOn ou protocol.MyComputerBalloon.
const MyComputerKey = "PATCHD_MEU_COMPUTADOR"

// MyComputerDefault: a aba aparece; os balões, só quando o administrador liga.
const MyComputerDefault = protocol.MyComputerOn

func (a *api) myComputerMode() string {
	if a.params == nil {
		return ""
	}
	switch v := a.params.Value(MyComputerKey); v {
	case protocol.MyComputerOn, protocol.MyComputerBalloon:
		return v
	}
	return ""
}
