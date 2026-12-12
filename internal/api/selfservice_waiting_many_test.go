package api_test

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/store"
)

// Como nas sugestões: "Aguardando a TI" contava só os 100 pedidos mostrados (o menu conta até
// 500), e os mais antigos sumiam da lista sem aviso, perto de expirar.
func TestPedidosAguardandoAcimaDoLimiteDoCartao(t *testing.T) {
	h, st, _ := ambientePaginas(t)
	ctx := context.Background()
	_, _ = st.SaveInventory(ctx, "maq-1", protocol.InventoryReport{SchemaVersion: 1, Hash: "a", OS: protocol.OSInfo{ID: "windows", Hostname: "pc-01"}})
	for i := 0; i < 101; i++ {
		_, _ = st.CreateSelfServiceRequest(ctx, store.SelfServiceRequest{MachineID: "maq-1", Account: fmt.Sprintf(`EXEMPLO\u%03d`, i), AppID: "7zip",
			Action: protocol.SelfServiceInstall, Version: "26.04"})
	}
	pg := pagina(h, "GET", "/painel/autoatendimento", sessaoAdmin, nil).Body.String()
	i := strings.Index(pg, "Aguardando a TI</span>")
	if i < 0 {
		t.Fatal("sem o cartão Aguardando a TI")
	}
	if c := pg[i:min(len(pg), i+200)]; !strings.Contains(c, ">101<") {
		t.Errorf("o cartão não conta os 101: %s", c)
	}
	if !strings.Contains(pg, "e mais 1 aguardando") {
		t.Error("a lista não avisa do pedido que ficou fora")
	}
}
