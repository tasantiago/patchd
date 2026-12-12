package api_test

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/protocol"
)

// Um programa com nome enorme, de várias linhas ou com caracteres de controle não
// pode derrubar o inventário inteiro: o servidor guarda o relatório e os outros
// programas continuam lá (ao contrário do estado do check-in, o inventário não tem
// limite de tamanho por texto).
func TestInventarioComTextosEstranhos(t *testing.T) {
	h, tok := ambiente(t)
	m := registra(t, h, tok)

	longo := strings.Repeat("Programa de Teste com acentuação ", 300) // ~10 KB
	rep := protocol.InventoryReport{
		SchemaVersion: protocol.InventorySchemaVersion,
		AgentVersion:  "v0.4.0-teste",
		CollectedAt:   time.Now().UTC(),
		OS:            protocol.OSInfo{Family: "windows", Name: "Windows 11", Version: "10.0.26100", Hostname: "PREDIO-TESTE-01"},
		Software: []protocol.Software{
			{Name: longo, Version: "1.0", Scope: "machine", Source: "registry"},
			{Name: "linha um\nlinha dois\r\n\ttabulada\x00nulo\x1b[31m", Version: "2.0\n", Publisher: "EXEMPLO\x07", Scope: "machine", Source: "registry"},
			{Name: "libcares2", Version: "1.34.6-1", Scope: "machine", Source: "registry"},
		},
		Errors: []string{"software: " + strings.Repeat("falha\n", 2000)},
	}
	hash, err := rep.ContentHash()
	if err != nil {
		t.Fatal(err)
	}
	rep.Hash = hash
	corpo, _ := json.Marshal(rep)

	r := envia(h, "POST", "/api/v1/agent/inventory", m.Credential, corpo)
	if r.Code != http.StatusCreated {
		t.Fatalf("inventário com textos estranhos recusado: %d %s", r.Code, r.Body)
	}
	r = le(h, "/api/v1/machines/"+m.MachineID+"/inventory")
	if r.Code != http.StatusOK {
		t.Fatalf("leitura: %d %s", r.Code, r.Body)
	}
	var lido protocol.InventoryReport
	if err := json.Unmarshal(r.Body.Bytes(), &lido); err != nil {
		t.Fatalf("leitura não é JSON: %v", err)
	}
	if len(lido.Software) != 3 {
		t.Fatalf("programas guardados: %d, quer 3", len(lido.Software))
	}
	nomes := map[string]bool{}
	for _, s := range lido.Software {
		nomes[s.Name] = true
	}
	if !nomes["libcares2"] || !nomes[longo] {
		t.Errorf("faltou programa depois da leitura: %d nomes", len(nomes))
	}
}
