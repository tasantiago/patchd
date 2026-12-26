package api_test

import (
	"context"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/api"
	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/store"
)

// O que uma campanha manda a cada Mac: só o aprovado; e, quando não manda nada, o motivo que a página mostra.
func TestAtualizacoesDoMacNaCampanha(t *testing.T) {
	ctx, st := t.Context(), store.NewMemory()
	avalia := true
	item := protocol.PendingItem{ID: "macos-26", FixedIn: "26.7.2"}
	detalhe := func(context.Context, string) (protocol.ComplianceDetail, bool, error) {
		return protocol.ComplianceDetail{Items: []protocol.PendingItem{item}}, avalia, nil
	}
	confere := func(quando, motivo string, n int) {
		t.Helper()
		l, por, err := api.MacUpdatesFor(ctx, st, detalhe, "mac-1")
		if err != nil || por != motivo || len(l) != n {
			t.Errorf("%s: %+v %q %v", quando, l, por, err)
		}
	}
	if _, err := st.SaveInventory(ctx, "mac-1", protocol.InventoryReport{SchemaVersion: 1, Hash: "m", OS: protocol.OSInfo{Family: "darwin", Name: "macOS", Hostname: "mac-1"}}); err != nil {
		t.Fatal(err)
	}
	confere("antes da primeira busca", "sem busca", 0)
	busca := func(fonte string) {
		t.Helper()
		if err := st.SaveScan(ctx, "mac-1", protocol.PatchScanReport{SchemaVersion: 1, ScannedAt: time.Now().UTC(), Scans: []protocol.ScanResult{{Source: fonte,
			Missing: []protocol.MissingUpdate{{ID: "macOS Tahoe 26.7.2-25H222", Title: "macOS Tahoe 26.7.2", Package: "macOS", FixedVersion: "26.7.2", Source: fonte}}}}}); err != nil {
			t.Fatal(err)
		}
	}
	busca("wua")
	confere("não é um Mac", "sem correção que o patchd instale", 0)
	busca("softwareupdate")
	confere("agente antigo", "agente do Mac anterior (atualize o agente)", 0)
	if err := st.SetMachineCapabilities(ctx, "mac-1", []string{protocol.CapabilityMacUpdate}); err != nil {
		t.Fatal(err)
	}
	avalia = false
	confere("sem avaliação", "fora da avaliação", 0)
	avalia = true
	confere("sem aprovação", "espera a aprovação em Patch", 0)
	if _, err := st.ApprovePatch(ctx, store.PatchApproval{Item: item.ID, FixedIn: item.FixedIn, ApprovedBy: "ana", ApprovedAt: time.Now()}); err != nil {
		t.Fatal(err)
	}
	confere("aprovada", "", 1)
}
