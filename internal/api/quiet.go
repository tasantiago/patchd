package api

import (
	"context"
	"slices"

	"github.com/tasantiago/patchd/internal/protocol"
)

// QuietKey: o "não atrapalhar" das campanhas (docs/nao-atrapalhar.md): "0" ou "1".
const QuietKey = "PATCHD_NAO_ATRAPALHAR"

// QuietFor diz se o job de campanha desta máquina espera a reunião: o parâmetro ligado e o agente
// que sabe esperar (os anteriores recusariam o job).
func QuietFor(ctx context.Context, value string, st interface {
	MachineCapabilities(ctx context.Context, id string) ([]string, error)
}, machineID string) (bool, error) {
	if value != "1" {
		return false, nil
	}
	caps, err := st.MachineCapabilities(ctx, machineID)
	return slices.Contains(caps, protocol.CapabilityQuiet), err
}
