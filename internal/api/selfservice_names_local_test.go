package api_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/store"
)

// O nome de exibição vinha só pela conta, do parque inteiro: no Mac e no Linux a conta não
// tem domínio, e duas pessoas com a conta local "ana" em computadores diferentes (Ana Souza e
// Ana Lima) apareciam com o mesmo nome no Autoatendimento, o de quem fez check-in por último.
// A conta sem domínio usa o nome visto naquela máquina; a de domínio, o do parque.
func TestNomeDaContaLocalVemDaMaquina(t *testing.T) {
	h, st, _ := ambientePaginas(t)
	ctx := context.Background()
	agora := time.Now().UTC()
	for _, m := range []struct{ id, host, nome string }{{"mac-a", "mac-a", "Ana Souza"}, {"mac-b", "mac-b", "Ana Lima"}} {
		_, _ = st.SaveInventory(ctx, m.id, protocol.InventoryReport{SchemaVersion: 1, Hash: m.id, OS: protocol.OSInfo{ID: "macos", Hostname: m.host}})
		if err := st.SaveHostState(ctx, m.id, &protocol.MachineState{CollectedAt: agora, Users: []protocol.LoggedUser{
			{Account: "ana", DisplayName: m.nome, Session: protocol.SessionConsole, Active: true},
			{Account: `EXEMPLO\bia`, DisplayName: "Bia Rocha", Session: protocol.SessionSSH, Active: true},
		}}, ""); err != nil {
			t.Fatal(err)
		}
		agora = agora.Add(time.Minute)
	}
	_, _ = st.CreateSelfServiceSuggestion(ctx, store.SelfServiceSuggestion{MachineID: "mac-a", Account: "ana", Name: "Programa da Souza"})
	_, _ = st.CreateSelfServiceSuggestion(ctx, store.SelfServiceSuggestion{MachineID: "mac-b", Account: "ana", Name: "Programa da Lima"})
	_, _ = st.CreateSelfServiceSuggestion(ctx, store.SelfServiceSuggestion{MachineID: "mac-a", Account: `EXEMPLO\bia`, Name: "Programa da Bia"})
	pg := pagina(h, "GET", "/painel/autoatendimento", sessaoAdmin, nil).Body.String()
	linha := func(programa string) string {
		i := strings.Index(pg, programa)
		if i < 0 {
			t.Fatalf("página sem %q", programa)
		}
		ini := strings.LastIndex(pg[:i], "<tr>")
		return pg[ini:i]
	}
	if l := linha("Programa da Souza"); !strings.Contains(l, "Ana Souza") {
		t.Errorf("linha da ana do mac-a sem Ana Souza: %s", l)
	}
	if l := linha("Programa da Lima"); !strings.Contains(l, "Ana Lima") || strings.Contains(l, "Ana Souza") {
		t.Errorf("linha da ana do mac-b sem Ana Lima: %s", l)
	}
	if l := linha("Programa da Bia"); !strings.Contains(l, "Bia Rocha") {
		t.Errorf("linha da bia sem o nome: %s", l)
	}
}
