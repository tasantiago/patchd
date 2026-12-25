package api_test

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/api"
	"github.com/tasantiago/patchd/internal/protocol"
)

// Quem copia um instalador registra um computador com o nome do da diretoria. Quem abre a página de qualquer um dos dois fica sabendo do outro.
func TestOutroComputadorComOMesmoNome(t *testing.T) {
	conf := &complianceFalso{}
	h, st, _ := ambientePaginas(t, api.WithCompliance(conf))
	tok := novoToken(t, st)
	entra := func(i int, nome, serial string) string {
		req := maquinaFalsa(i)
		req.Evidence.Hostname = nome
		w := registro(h, tok, "192.0.2.10", false, req)
		var e protocol.EnrollResponse
		if err := json.Unmarshal(w.Body.Bytes(), &e); err != nil || w.Code != http.StatusCreated {
			t.Fatal(w.Code, w.Body)
		}
		if _, err := st.SaveInventory(t.Context(), e.MachineID, protocol.InventoryReport{SchemaVersion: 1, Hash: nome + serial, CollectedAt: time.Now(),
			OS: protocol.OSInfo{ID: "windows", Name: "Windows 11 Pro", Hostname: nome}, Hardware: &protocol.Hardware{SerialNumber: serial}}); err != nil {
			t.Fatal(err)
		}
		conf.fleet.Machines = append(conf.fleet.Machines, protocol.ComplianceStatus{MachineID: e.MachineID, Hostname: nome, State: "em_dia", Reasons: []string{}, LastSeenAt: time.Now(), EvaluatedAt: time.Now()})
		return e.MachineID
	}
	aviso := func(id, aba string) string {
		r := pagina(h, "GET", "/painel/maquinas/"+id+aba, sessaoTeste, nil)
		if r.Code != http.StatusOK {
			t.Fatalf("a página: %d", r.Code)
		}
		_, b, ok := strings.Cut(r.Body.String(), "também tem este nome")
		if !ok {
			return ""
		}
		b, _, _ = strings.Cut(b, "</div>")
		return b
	}
	verdadeiro := entra(1, "PC-DIRETORIA", "ABC123")
	outro := entra(2, "PC-RECEPCAO", "DEF456")
	if b := aviso(verdadeiro, ""); b != "" {
		t.Errorf("um só, e avisou: %s", b)
	}
	falso := entra(3, "pc-diretoria", "To be filled by O.E.M.")
	if b := aviso(verdadeiro, "?aba=seguranca"); !strings.Contains(b, falso) || !strings.Contains(b, "(depois deste)") || strings.Contains(b, "serial To be") {
		t.Errorf("na página do verdadeiro: %q", b)
	}
	if b := aviso(falso, ""); !strings.Contains(b, verdadeiro) || !strings.Contains(b, "serial ABC123") || strings.Contains(b, "(depois deste)") {
		t.Errorf("na do falso: %q", b)
	}
	if b := aviso(outro, ""); b != "" {
		t.Errorf("no que tem outro nome: %s", b)
	}
	if _, err := st.RetireMachine(t.Context(), verdadeiro, "reinstalado", "ana"); err != nil {
		t.Fatal(err)
	}
	if b := aviso(falso, ""); b != "" {
		t.Errorf("o antigo saiu do parque: %s", b)
	}
}
