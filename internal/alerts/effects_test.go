package alerts

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/store"
)

// Uma atualização que deu certo e fez mal: um aviso só, com quem aprovou, os números e o que fazer.
func TestAvisoDoQueComecouDepoisDeUmaAtualizacao(t *testing.T) {
	ctx, st, cx, agora := t.Context(), store.NewMemory(), &caixa{}, time.Now().UTC().Truncate(time.Second)
	dias := func(n int) time.Time { return agora.AddDate(0, 0, n) }
	le := func(id string, at time.Time, crashes ...protocol.DiagCrash) {
		t.Helper()
		if err := st.SaveExperience(ctx, store.MachineExperience{MachineID: id, SeenAt: at, Data: protocol.Experience{CollectedAt: at, Crashes: crashes}}); err != nil {
			t.Fatal(err)
		}
	}
	for i := range 20 {
		id := fmt.Sprintf("60ef97e4-%04d", i)
		if _, err := st.SaveInventory(ctx, id, protocol.InventoryReport{SchemaVersion: 1, Hash: id, OS: protocol.OSInfo{Family: "windows", Hostname: fmt.Sprintf("PC-%d", i)}}); err != nil {
			t.Fatal(err)
		}
		le(id, dias(-10))
		if i < 10 {
			if err := st.SaveScan(ctx, id, protocol.PatchScanReport{SchemaVersion: 2, ScannedAt: agora, History: []protocol.UpdateHistoryEntry{
				{Date: dias(-4), Operation: "install", Result: "succeeded", Title: "2026-12 Atualização Cumulativa (KB5031234)", KBs: []string{"5031234"}},
				{Date: dias(-4), Operation: "install", Result: "succeeded", Title: "Security Intelligence Update (KB2267602)", KBs: []string{"2267602"}}}}); err != nil {
				t.Fatal(err)
			}
		}
		if i < 5 {
			le(id, dias(-1), protocol.DiagCrash{Kind: protocol.DiagCrashApp, Name: "Editor.exe", Version: "3.1", Count: 2, Last: dias(-2)})
		}
	}
	since := dias(-5)
	if _, err := st.ApprovePatch(ctx, store.PatchApproval{Item: "CVE-2026-1", FixedIn: "KB5031234", ApprovedBy: "ana.souza", ApprovedAt: since, DeliverSince: &since}); err != nil {
		t.Fatal(err)
	}
	w := &Watcher{Store: st, Mail: cx, Kinds: []string{KindCampaigns}, PublicURL: "https://patchd.exemplo.local", Now: func() time.Time { return agora }}
	if _, err := w.Step(ctx); err != nil {
		t.Fatal(err)
	}
	if len(cx.msgs) != 1 {
		t.Fatalf("%d avisos: %v", len(cx.msgs), cx.msgs)
	}
	m := fmt.Sprint(cx.msgs[0])
	for _, quer := range []string{"Uma atualização pode ter feito mal: 2026-12 Atualização Cumulativa (KB5031234)", "Editor.exe passou a fechar sozinho", "em 5 computadores", "(5 dos 10 que a receberam)",
		"nos mesmos computadores: 0. Nos 10 que não a receberam: 0.", "Quem aprovou: ana.souza", "Parar a entrega", "https://patchd.exemplo.local/painel/lentidao#depois"} {
		if !strings.Contains(m, quer) {
			t.Errorf("sem %q em\n%s", quer, m)
		}
	}
	if strings.Contains(m, "KB2267602") {
		t.Error("as definições do antivírus não são suspeitas")
	}
	agora = agora.Add(time.Hour)
	if _, err := w.Step(ctx); err != nil || len(cx.msgs) != 1 {
		t.Errorf("de novo: %d %v", len(cx.msgs), err)
	}
}
