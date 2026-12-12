package api_test

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/api"
	"github.com/tasantiago/patchd/internal/identity"
	"github.com/tasantiago/patchd/internal/protocol"
)

// Pelo relé, a máquina está fora da rede (em casa, num hotel): os vizinhos que o agente
// anterior manda (a TV, os celulares, o roteador da casa de alguém) não são guardados. O
// resto do estado fica; pela rede da instituição, os vizinhos ficam como sempre.
func TestVizinhosPeloReleNaoFicam(t *testing.T) {
	ctx := context.Background()
	h, st, _ := ambientePaginas(t)
	tok, hash := identity.NewSecret(identity.EnrollmentPrefix)
	_, _ = st.CreateEnrollmentToken(ctx, hash, "teste", time.Now().Add(time.Hour), 1)
	m := registra(t, h, tok)
	rele := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { h.ServeHTTP(w, r.WithContext(api.ViaRelay(r.Context()))) })

	agora := time.Now().UTC().Truncate(time.Second)
	corpo, _ := json.Marshal(protocol.CheckinRequest{AgentVersion: "v-anterior", SentAt: agora, State: &protocol.MachineState{CollectedAt: agora,
		Interfaces: []protocol.NetInterface{{Name: "wlan0", IPv4: []string{"192.168.1.10/24"}, Up: true}}, Disks: []protocol.Disk{},
		Neighbors: []protocol.Neighbor{{IP: "192.168.1.1", MAC: "02:00:00:00:00:01", Source: protocol.NeighborARP, SeenAt: agora}}}})

	if r := envia(rele, "POST", "/api/v1/agent/checkin", m.Credential, corpo); r.Code != http.StatusOK {
		t.Fatalf("check-in pelo relé: %d", r.Code)
	}
	hs, ok, _ := st.HostState(ctx, m.MachineID)
	if !ok || hs.State == nil || len(hs.State.Interfaces) != 1 {
		t.Fatalf("o estado pelo relé não ficou: %+v", hs.State)
	}
	if len(hs.State.Neighbors) != 0 {
		t.Errorf("vizinhos de fora da rede guardados: %+v", hs.State.Neighbors)
	}

	if r := envia(h, "POST", "/api/v1/agent/checkin", m.Credential, corpo); r.Code != http.StatusOK {
		t.Fatalf("check-in pela rede: %d", r.Code)
	}
	if hs, _, _ = st.HostState(ctx, m.MachineID); hs.State == nil || len(hs.State.Neighbors) != 1 {
		t.Errorf("pela rede, os vizinhos ficam: %+v", hs.State)
	}
}
