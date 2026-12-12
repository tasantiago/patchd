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

// Uma interface, um disco, um usuário ou um erro com defeito descartava o estado inteiro (a
// rede, os discos e quem está logado sumiam da página da máquina). O caso real: um agente mais
// novo com um tipo de sessão que este servidor ainda não conhece. Agora só o item ruim sai.
func TestEstadoComUmItemRuimFicaComOsOutros(t *testing.T) {
	ctx := context.Background()
	h, st, _ := ambientePaginas(t)
	tok, hash := identity.NewSecret(identity.EnrollmentPrefix)
	_, _ = st.CreateEnrollmentToken(ctx, hash, "teste", time.Now().Add(time.Hour), 1)
	m := registra(t, h, tok)
	agora := time.Now().UTC().Truncate(time.Second)
	corpo, _ := json.Marshal(protocol.CheckinRequest{AgentVersion: "v-nova", SentAt: agora, State: &protocol.MachineState{CollectedAt: agora,
		Interfaces: []protocol.NetInterface{
			{Name: "eth0", MAC: "00:15:5d:01:02:03", IPv4: []string{"198.51.100.10/24"}, Up: true},
			{Name: "eth1", IPv6: []string{"fe80::1%eth1/64"}, Up: true},
			{Name: "", IPv4: []string{"198.51.100.11/24"}},
		},
		Disks: []protocol.Disk{{Mount: "C:", TotalBytes: 100, FreeBytes: 50}, {Mount: "", TotalBytes: 10}},
		Users: []protocol.LoggedUser{
			{Account: `EXEMPLO\ana.souza`, Session: "console"},
			{Account: `EXEMPLO\bruno.lima`, Session: "tipo-do-futuro"},
		},
		Errors: []string{"discos: lento", ""},
	}})
	if r := envia(h, "POST", "/api/v1/agent/checkin", m.Credential, corpo); r.Code != http.StatusOK {
		t.Fatalf("check-in: %d", r.Code)
	}
	hs, ok, _ := st.HostState(ctx, m.MachineID)
	if !ok || hs.State == nil {
		t.Fatal("o estado inteiro foi descartado por causa de um item")
	}
	s := hs.State
	if len(s.Interfaces) != 1 || s.Interfaces[0].Name != "eth0" || len(s.Disks) != 1 || s.Disks[0].Mount != "C:" ||
		len(s.Users) != 1 || s.Users[0].Account != `EXEMPLO\ana.souza` || len(s.Errors) != 1 {
		t.Fatalf("estado guardado: %+v", s)
	}
}
