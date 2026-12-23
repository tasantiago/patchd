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

// docs/correcoes-rapidas.md: as correções do Mac só aparecem num Mac, e só a quem as conhece.
func TestCorrecoesDoMacNoPainel(t *testing.T) {
	pub, priv, _ := jobs.GenerateKey()
	h, st, _ := ambientePaginas(t, api.WithJobKey(priv))
	ctx := context.Background()
	const id = "60ef97e4-0001"
	const maq = "/painel/maquinas/" + id
	_, _ = st.SaveInventory(ctx, id, protocol.InventoryReport{SchemaVersion: 1, Hash: "mac", OS: protocol.OSInfo{ID: "macos", Family: "darwin", Name: "macOS", Version: "26.7.3", Hostname: "mac-ana"}})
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
	novas := []string{"Destravar o som", "Destravar o Bluetooth", "Destravar o Finder, o Dock e a barra de menus", "Reparar a Atualização de Software", "Ligar as proteções automáticas da Apple"}
	// O agente anterior continua com as de sempre.
	b := tela()
	for _, n := range append(novas, "Bloquear a tela") {
		if strings.Contains(b, n) {
			t.Errorf("agente anterior, com %q", n)
		}
	}
	if !strings.Contains(b, "Destravar a impressão") {
		t.Error("agente anterior, sem as de sempre")
	}
	if l := pede(jobs.QuickFixMacSound); !strings.Contains(l, "erro=correcao") {
		t.Errorf("agente anterior aceitou: %s", l)
	}
	b = tela(protocol.CapabilityMacFixes, protocol.CapabilityLockScreen)
	for _, n := range append(novas, "Bloquear a tela") {
		if !strings.Contains(b, n) {
			t.Errorf("faltou %q", n)
		}
	}
	if strings.Contains(b, "Reparar o Windows Update") {
		t.Error("correção do Windows num Mac")
	}
	if l := pede(jobs.QuickFixMacSound); strings.Contains(l, "erro") {
		t.Errorf("pedir: %s", l)
	}
	env, _ := st.DeliverJobs(ctx, id, time.Now().UTC())
	if len(env) != 1 {
		t.Fatalf("jobs: %d", len(env))
	}
	if j, err := jobs.Verify(pub, env[0], id, time.Now().UTC(), 0); err != nil || j.Type != jobs.TypeQuickFix || string(j.Params) != `{"fix":"som-mac"}` {
		t.Errorf("job: %+v %v", j, err)
	}
	// Num Windows, mesmo que um agente anunciasse, elas não existem.
	_, _ = st.SaveInventory(ctx, id, protocol.InventoryReport{SchemaVersion: 1, Hash: "win", OS: protocol.OSInfo{ID: "windows", Family: "windows", Name: "Windows 11 Pro", Hostname: "pc"}})
	if b = tela(protocol.CapabilityMacFixes); strings.Contains(b, "Destravar o Bluetooth") {
		t.Error("correção do Mac num Windows")
	}
}
