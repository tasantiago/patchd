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

// Pelo relé, o servidor vê o endereço do relé no túnel (10.99.0.1), o mesmo para todo notebook
// fora da rede: ele era gravado como o endereço da máquina e entrava no vínculo do Vision One
// (a máquina do relé, com o agente da Trend, ligada ao notebook) e na descoberta de rede, e o
// Resumo mostrava "há NAT, proxy ou VPN no caminho". Pelo relé, o endereço fica vazio (o de
// dentro, antigo, também sai: o DHCP já pode tê-lo dado a outra máquina).
func TestCheckinPeloReleNaoGravaOEnderecoDoRele(t *testing.T) {
	ctx := context.Background()
	h, st, _ := ambientePaginas(t)
	tok, hash := identity.NewSecret(identity.EnrollmentPrefix)
	_, _ = st.CreateEnrollmentToken(ctx, hash, "t", time.Now().Add(time.Hour), 1)
	m := registra(t, h, tok)
	rele := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r.RemoteAddr = "10.99.0.1:40000"
		h.ServeHTTP(w, r.WithContext(api.ViaRelay(r.Context())))
	})
	agora := time.Now().UTC()
	corpo, _ := json.Marshal(protocol.CheckinRequest{AgentVersion: "v", SentAt: agora,
		State: &protocol.MachineState{CollectedAt: agora, Interfaces: []protocol.NetInterface{{Name: "eth0", IPv4: []string{"192.0.2.1/24"}, Up: true}}}})
	endereco := func() string {
		hs, _, _ := st.HostState(ctx, m.MachineID)
		return hs.CheckinAddr
	}
	envia(h, "POST", "/api/v1/agent/checkin", m.Credential, corpo)
	if a := endereco(); a != "192.0.2.1" {
		t.Fatalf("de dentro: %q", a)
	}
	envia(rele, "POST", "/api/v1/agent/checkin", m.Credential, corpo)
	if a := endereco(); a != "" {
		t.Errorf("pelo relé: %q (queria vazio)", a)
	}
	list, _ := st.InventoryList(ctx)
	for _, r := range list {
		if r.ID == m.MachineID && r.CheckinAddr != "" {
			t.Errorf("lista do parque pelo relé: %q", r.CheckinAddr)
		}
	}
	envia(h, "POST", "/api/v1/agent/checkin", m.Credential, corpo)
	if a := endereco(); a != "192.0.2.1" {
		t.Errorf("de volta para dentro: %q", a)
	}
}
