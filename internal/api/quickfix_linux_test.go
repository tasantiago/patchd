package api_test

import (
	"context"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/api"
	"github.com/tasantiago/patchd/internal/jobs"
	"github.com/tasantiago/patchd/internal/protocol"
)

// docs/correcoes-rapidas.md: as correções do Linux só aparecem num Linux, e só a quem as conhece.
func TestCorrecoesDoLinuxNoPainel(t *testing.T) {
	pub, priv, _ := jobs.GenerateKey()
	h, st, _ := ambientePaginas(t, api.WithJobKey(priv))
	ctx := context.Background()
	const id = "60ef97e4-0001"
	const maq = "/painel/maquinas/" + id
	inventario := func(os protocol.OSInfo) {
		_, _ = st.SaveInventory(ctx, id, protocol.InventoryReport{SchemaVersion: 1, Hash: os.ID, OS: os})
	}
	tela := func(caps ...string) string {
		t.Helper()
		if err := st.SetMachineCapabilities(ctx, id, append(caps, protocol.CapabilityDiagnose, protocol.CapabilityQuickFix)); err != nil {
			t.Fatal(err)
		}
		return pagina(h, "GET", maq+"?aba=diagnostico", sessaoAdmin, nil).Body.String()
	}
	pede := func(fix string) string {
		return local(pagina(h, "POST", maq+"/corrigir", sessaoAdmin, url.Values{"correcao": {fix}}))
	}
	inventario(protocol.OSInfo{ID: "ubuntu", Family: "linux", Name: "Ubuntu", Version: "24.04", Hostname: "pc-ana"})
	b := tela()
	for _, id := range jobs.LinuxFixes {
		q, _ := jobs.QuickFixByID(id)
		if strings.Contains(b, q.Label) {
			t.Errorf("agente anterior, com %q", q.Label)
		}
		if l := pede(id); !strings.Contains(l, "erro=correcao") {
			t.Errorf("agente anterior aceitou %s: %s", id, l)
		}
	}
	if !strings.Contains(b, "Destravar a impressão") {
		t.Error("agente anterior, sem as de sempre")
	}
	b = tela(protocol.CapabilityLinuxFixes)
	if !strings.Contains(b, `value="pacotes-linux"`) {
		t.Error("sem o botão")
	}
	for _, id := range jobs.LinuxFixes {
		if q, ok := jobs.QuickFixByID(id); !ok || !strings.Contains(b, q.Label) {
			t.Errorf("faltou %q", id)
		}
	}
	if strings.Contains(b, "Destravar o Bluetooth") || strings.Contains(b, "Reparar o Windows Update") {
		t.Error("correção de outro sistema num Linux")
	}
	if l := pede(jobs.QuickFixPackages); strings.Contains(l, "erro") {
		t.Errorf("pedir: %s", l)
	}
	env, _ := st.DeliverJobs(ctx, id, time.Now().UTC())
	if len(env) != 1 {
		t.Fatalf("jobs: %d", len(env))
	}
	if j, err := jobs.Verify(pub, env[0], id, time.Now().UTC(), 0); err != nil || j.Type != jobs.TypeQuickFix || string(j.Params) != `{"fix":"pacotes-linux"}` {
		t.Errorf("job: %+v %v", j, err)
	}
	// Num Windows, mesmo que um agente anunciasse, elas não existem.
	inventario(protocol.OSInfo{ID: "windows", Family: "windows", Name: "Windows 11 Pro", Hostname: "pc"})
	if b = tela(protocol.CapabilityLinuxFixes); strings.Contains(b, `value="pacotes-linux"`) {
		t.Error("correção do Linux num Windows")
	}
}
