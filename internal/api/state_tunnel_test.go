package api_test

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/identity"
	"github.com/tasantiago/patchd/internal/protocol"
)

// O agente anterior mandava o "MAC" de 4 bytes dos túneis do Linux (sit0) e, às vezes, um
// disco com espaço livre maior que o total (FUSE): o servidor descartava o estado inteiro.
// Agora o servidor limpa os dois antes de conferir, e o resto do estado fica.
func TestEstadoComTunelDoLinuxDoAgenteAnterior(t *testing.T) {
	ctx := context.Background()
	h, st, _ := ambientePaginas(t)
	tok, hash := identity.NewSecret(identity.EnrollmentPrefix)
	_, _ = st.CreateEnrollmentToken(ctx, hash, "teste", time.Now().Add(time.Hour), 1)
	m := registra(t, h, tok)
	agora := time.Now().UTC().Truncate(time.Second)
	corpo, _ := json.Marshal(protocol.CheckinRequest{AgentVersion: "v-anterior", SentAt: agora, State: &protocol.MachineState{CollectedAt: agora,
		Interfaces: []protocol.NetInterface{
			{Name: "eth0", MAC: "00:15:5d:01:02:03", IPv4: []string{"198.51.100.10/24"}, Up: true},
			{Name: "sit0", MAC: "00:00:00:00"},
		},
		Disks: []protocol.Disk{{Mount: "/mnt/rede", FS: "fuse.exemplo", TotalBytes: 100, FreeBytes: 250}}}})
	if r := envia(h, "POST", "/api/v1/agent/checkin", m.Credential, corpo); r.Code != http.StatusOK {
		t.Fatalf("check-in: %d", r.Code)
	}
	hs, ok, _ := st.HostState(ctx, m.MachineID)
	if !ok || hs.State == nil || len(hs.State.Interfaces) != 2 || len(hs.State.Disks) != 1 {
		t.Fatalf("o estado do agente anterior foi descartado: %+v", hs.State)
	}
	if hs.State.Interfaces[0].MAC != "00:15:5d:01:02:03" || hs.State.Interfaces[1].MAC != "" || hs.State.Disks[0].FreeBytes != 100 {
		t.Errorf("estado guardado: %+v %+v", hs.State.Interfaces, hs.State.Disks)
	}
}
