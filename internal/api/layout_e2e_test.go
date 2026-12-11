package api_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/api"
	"github.com/tasantiago/patchd/internal/identity"
	"github.com/tasantiago/patchd/internal/protocol"
)

// Com PATCHD_LAYOUT_NAVEGADOR apontando o scripts/e2e/layout-navegador.js, o Chromium abre as
// páginas principais com uma máquina de nome longo, sem espaço (255 caracteres), e confere que
// a página não rola de lado no celular nem no monitor. Sem a variável, o teste é pulado.
func TestLayoutComNomesLongos(t *testing.T) {
	script := os.Getenv("PATCHD_LAYOUT_NAVEGADOR")
	if script == "" {
		t.Skip("defina PATCHD_LAYOUT_NAVEGADOR (scripts/e2e/layout-navegador.js)")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	src := &complianceFalso{itens: map[string][]protocol.PendingItem{}}
	h, st, _ := ambientePaginas(t, api.WithCompliance(src))
	srv := httptest.NewServer(h)
	defer srv.Close()
	tok, hash := identity.NewSecret(identity.EnrollmentPrefix)
	_, _ = st.CreateEnrollmentToken(ctx, hash, "teste", time.Now().Add(time.Hour), 1)
	maq := registra(t, h, tok)
	longo := strings.Repeat("PREDIOTESTE", 23) + "XX" // 255, sem espaço
	agora := time.Now().UTC().Truncate(time.Second)
	inv := protocol.InventoryReport{SchemaVersion: protocol.InventorySchemaVersion, AgentVersion: "v-teste", CollectedAt: agora,
		OS:       protocol.OSInfo{Family: "windows", Name: "Windows 11 Pro", Version: "10.0.26100", Hostname: longo},
		Software: []protocol.Software{{Name: longo, Version: strings.Repeat("9", 60), Publisher: longo, Scope: "machine", Source: "registry"}}}
	inv.Hash, _ = inv.ContentHash()
	b, _ := json.Marshal(inv)
	if r := envia(h, "POST", "/api/v1/agent/inventory", maq.Credential, b); r.Code != http.StatusCreated {
		t.Fatalf("inventário: %d", r.Code)
	}
	b, _ = json.Marshal(protocol.CheckinRequest{AgentVersion: "v-teste", SentAt: agora, State: &protocol.MachineState{CollectedAt: agora,
		Interfaces: []protocol.NetInterface{{Name: longo[:200], MAC: "00:15:5d:01:02:03", IPv4: []string{"192.0.2.10/24"}, Up: true}},
		Disks:      []protocol.Disk{{Mount: longo[:250], FS: "ntfs", TotalBytes: 100, FreeBytes: 50}},
		Users:      []protocol.LoggedUser{{Account: `EXEMPLO\` + longo[:240], Session: protocol.SessionConsole}}}})
	if r := envia(h, "POST", "/api/v1/agent/checkin", maq.Credential, b); r.Code != http.StatusOK {
		t.Fatalf("check-in: %d", r.Code)
	}
	src.fleet = protocol.ComplianceFleet{EvaluatedAt: agora, Counts: map[string]int{"faltando": 1}, Machines: []protocol.ComplianceStatus{{
		MachineID: maq.MachineID, Hostname: longo, OS: "Windows 11 Pro", State: "faltando", Pending: 1, PendingUnit: "atualizações",
		Reasons: []string{longo}, LastSeenAt: agora, EvaluatedAt: agora}}}
	src.itens[maq.MachineID] = []protocol.PendingItem{{ID: longo, Severity: "high", Installed: longo[:60], FixedIn: longo[:60], Note: longo}}
	paginas := []string{"/painel/", "/painel/maquinas/" + maq.MachineID, "/painel/inventario", "/painel/descoberta", "/painel/jobs"}
	args := append([]string{script, srv.URL, sessaoAdmin}, paginas...)
	if d := os.Getenv("PATCHD_LAYOUT_FOTO"); d != "" { // a foto da página da máquina, para olhar
		args = []string{d, srv.URL, sessaoAdmin, paginas[1]}
	}
	out, err := exec.CommandContext(ctx, "node", args...).CombinedOutput() // #nosec G204 -- teste local, script informado por quem roda
	if err != nil {
		t.Fatalf("navegador: %v\n%s", err, out)
	}
	t.Logf("navegador: %s", strings.TrimSpace(string(out)))
}
