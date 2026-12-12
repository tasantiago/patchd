package api_test

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/store"
)

// O cartão mostra as 100 sugestões abertas mais novas, e o "Sugestões novas" era contado só
// sobre elas: com 101, o cartão dizia 100 (o menu, que conta até 500, dizia 101) e a mais antiga
// sumia da tela sem aviso.
func TestSugestoesAcimaDoLimiteDoCartao(t *testing.T) {
	h, st, _ := ambientePaginas(t)
	ctx := context.Background()
	_, _ = st.SaveInventory(ctx, "maq-1", protocol.InventoryReport{SchemaVersion: 1, Hash: "a", OS: protocol.OSInfo{ID: "windows", Hostname: "pc-01"}})
	for i := 0; i < 101; i++ {
		_, _ = st.CreateSelfServiceSuggestion(ctx, store.SelfServiceSuggestion{MachineID: "maq-1", Account: fmt.Sprintf(`EXEMPLO\u%03d`, i), Name: fmt.Sprintf("Programa %03d", i)})
	}
	pg := pagina(h, "GET", "/painel/autoatendimento", sessaoAdmin, nil).Body.String()
	i := strings.Index(pg, "Sugestões novas")
	if i < 0 {
		t.Fatal("sem o cartão Sugestões novas")
	}
	cartao := pg[i:min(len(pg), i+200)]
	if !strings.Contains(cartao, ">101<") {
		t.Errorf("o cartão não conta as 101: %s", cartao)
	}
	if !strings.Contains(pg, "e mais 1 esperando a resposta") {
		t.Error("a lista não avisa da sugestão que ficou fora")
	}
}
