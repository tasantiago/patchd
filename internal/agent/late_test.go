package agent

import (
	"context"
	"io"
	"slices"
	"sync/atomic"
	"testing"

	"github.com/tasantiago/patchd/internal/protocol"
)

// O zenity instalado depois do agente: a Tela remota passa a ser anunciada no contato seguinte, sem reiniciar o serviço, e some se ele sair.
func TestCapacidadeQueChegaDepoisDoAgente(t *testing.T) {
	srv, id, cred := novoServidor(t)
	var buscas atomic.Int32
	a := agenteDeTeste(t, srv, cred, &buscas, io.Discard)
	a.Client.Capabilities = append(a.Client.Capabilities, protocol.CapabilityTerminal)
	tem := false
	a.Client.Late = []LateCapability{{Name: protocol.CapabilityScreen, Ready: func() bool { return tem }}}
	ctx := context.Background()
	for _, tem = range []bool{false, true, true, false} {
		if out := a.CheckIn(ctx); out != outcomeOK {
			t.Fatalf("contato: %v", out)
		}
		caps, err := srv.st.MachineCapabilities(ctx, id)
		if err != nil || slices.Contains(caps, protocol.CapabilityScreen) != tem || !slices.Contains(caps, protocol.CapabilityTerminal) || !slices.Contains(caps, protocol.CapabilityJobs) {
			t.Errorf("com o zenity %v: %v %v", tem, caps, err)
		}
	}
	if len(a.Client.Capabilities) != 2 {
		t.Errorf("a lista fixa mudou: %v", a.Client.Capabilities)
	}
}
