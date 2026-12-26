package alerts

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/delivery"
	"github.com/tasantiago/patchd/internal/jobs"
	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/store"
)

// A entrega automática que para sozinha avisa uma vez; retomada, e parada de novo, avisa outra.
func TestAvisoDaEntregaParada(t *testing.T) {
	ctx := context.Background()
	st, cx := store.NewMemory(), &caixa{}
	agora := time.Date(2026, 12, 24, 14, 0, 0, 0, time.UTC)
	st.SetClock(func() time.Time { return agora })
	w := &Watcher{Store: st, Mail: cx, PublicURL: "https://patchd.exemplo.local:8443", Now: func() time.Time { return agora }}
	desde := agora.Add(-time.Hour)
	for _, cve := range []string{"CVE-2026-1", "CVE-2026-2"} { // duas CVEs da mesma atualização: um aviso só
		_, _ = st.ApprovePatch(ctx, store.PatchApproval{Item: cve, FixedIn: "26300.9711 (KB5127648)", ApprovedBy: "rui.lima", DeliverSince: &desde})
	}
	tipo := jobs.TypeWinUpdate
	raw, _ := json.Marshal(jobs.WinUpdateParams{Updates: []jobs.WinUpdate{{ID: "0b9b6f0c-1d2e-4f3a-9b8c-7d6e5f4a3b2c", KB: "5127648"}}})
	maq := 0
	falha := func(n int) { // em n computadores que ainda não tinham recebido
		t.Helper()
		for range n {
			maq++
			id := fmt.Sprintf("m%d", maq)
			_, _ = st.SaveInventory(ctx, id, protocol.InventoryReport{SchemaVersion: 1, Hash: id})
			job, _ := st.NextJobID(ctx)
			p, _ := json.Marshal(jobs.Job{ID: job, MachineID: id, Type: tipo, Params: raw})
			if err := st.CreateJob(ctx, store.NewJob{ID: job, MachineID: id, Type: tipo, Signed: protocol.SignedJob{Payload: string(p)}, CreatedBy: store.DeliveryAuthor, NotAfter: agora.Add(time.Hour)}); err != nil {
				t.Fatal(err)
			}
			_, _ = st.FinishJob(ctx, job, jobs.StateFailed, "o agente informou falha: 0x80070643", agora)
		}
	}
	falha(4)
	if n, err := w.Step(ctx); n != 0 || err != nil {
		t.Fatalf("quatro falhas não param: %d %v %v", n, err, cx.msgs)
	}
	falha(2)
	if n, err := w.Step(ctx); n != 1 || err != nil {
		t.Fatalf("parada: %d %v %v", n, err, cx.msgs)
	}
	ch := &Watcher{Store: Prefixed{Store: st, Prefix: "telegram:"}}
	cards, err := ch.deliveries(ctx, agora)
	if err != nil || len(cards) != 1 {
		t.Fatalf("aviso ao canal: %v, %v", cards, err)
	}
	card := cards[0].card
	if card.Title != "Entrega automática pausada" || !strings.Contains(card.Summary, "6 dos últimos 6") ||
		len(card.Lines) != 3 || card.Lines[0].Code != "KB5127648" || !strings.Contains(card.Lines[1].Detail, "0x80070643") ||
		card.Lines[2].Text != "rui.lima" || !card.Lines[2].At.Equal(agora) || !strings.HasPrefix(card.Path, "/painel/patch/item?fix=") ||
		!strings.Contains(card.Path, "&id=CVE-2026-") || card.Hint == "" {
		t.Errorf("cartão com dados incorretos: %+v", card)
	}
	m := cx.achar("Entrega parada: KB5127648")
	if len(m) != 1 || !strings.Contains(m[0], "6 dos últimos 6 computadores não conseguiram instalar") || !strings.Contains(m[0], "0x80070643") || !strings.Contains(m[0], "Quem aprovou: rui.lima, em 24/12 14:00 UTC.") || !strings.Contains(m[0], "https://patchd.exemplo.local:8443/painel/patch/item?fix=") {
		t.Fatalf("o aviso: %q", m)
	}
	if n, _ := w.Step(ctx); n != 0 {
		t.Errorf("repetiu: %v", cx.msgs)
	}
	// Retomada: as falhas de antes não contam; se parar de novo, avisa de novo.
	agora = agora.Add(time.Minute)
	depois := agora
	if n, _ := st.SetPatchDelivery(ctx, []store.PatchApproval{{Item: "CVE-2026-1", FixedIn: "26300.9711 (KB5127648)"}, {Item: "CVE-2026-2", FixedIn: "26300.9711 (KB5127648)"}}, &depois, true); n != 2 {
		t.Fatal(n)
	}
	if n, _ := w.Step(ctx); n != 0 {
		t.Errorf("retomada: %v", cx.msgs)
	}
	falha(5)
	if n, _ := w.Step(ctx); n != 1 || len(cx.achar("Entrega parada")) != 2 {
		t.Errorf("parou de novo: %d %v", n, cx.msgs)
	}
	// As que foram nos mesmos pedidos param juntas, e vão num aviso só.
	agora = agora.Add(time.Hour)
	desde = agora
	for i, p := range []string{"curl", "bash", "openssl"} {
		_, _ = st.ApprovePatch(ctx, store.PatchApproval{Item: p, FixedIn: fmt.Sprintf("1.%d", i), ApprovedBy: []string{"rui.lima", "ana.souza", "rui.lima"}[i], DeliverSince: &desde})
	}
	raw, _ = json.Marshal(jobs.UpdateParams{Packages: []jobs.Package{{Name: "curl", MinVersion: "1.0"}, {Name: "bash", MinVersion: "1.1"}, {Name: "openssl", MinVersion: "1.2"}}})
	tipo = jobs.TypeUpdate
	falha(5)
	if n, err := w.Step(ctx); n != 1 || err != nil {
		t.Fatalf("três juntas: %d %v %v", n, err, cx.msgs)
	}
	cards, err = ch.deliveries(ctx, agora)
	if err != nil {
		t.Fatal(err)
	}
	var group Card
	for _, m := range cards {
		if len(m.keys) == 3 {
			group = m.card
		}
	}
	if group.Path != "/painel/patch" || len(group.Lines) != 6 || group.Lines[0].Code != "3 atualizações" ||
		group.Lines[2].Text != "ana.souza, rui.lima" || group.Lines[3].Code != "bash 1.1" || group.Lines[5].Code != "openssl 1.2" {
		t.Errorf("cartão de lote: %+v", group)
	}
	if m := cx.achar("Entrega parada: 3 atualizações"); len(m) != 1 || !strings.Contains(m[0], "A entrega automática de 3 atualizações parou sozinha: 5 dos últimos 5") || !strings.Contains(m[0], "uma só pode ter segurado as outras:\nbash 1.1\ncurl 1.0\nopenssl 1.2\n\nQuem aprovou: ana.souza, rui.lima, em 24/12 15:01 UTC.\n\nOs outros computadores não recebem até alguém retomar, na lista de Patch. Se os que já estavam com elas conseguirem, a entrega volta sozinha.") ||
		!strings.HasSuffix(m[0], "https://patchd.exemplo.local:8443/painel/patch") {
		t.Errorf("o aviso das três: %q", cx.msgs)
	}
	if n, _ := w.Step(ctx); n != 0 {
		t.Errorf("repetiu: %v", cx.msgs)
	}
	// Sem o tipo "campanhas", não sai.
	w.Kinds = []string{KindPerf}
	cx.msgs = nil
	if n, _ := w.Step(ctx); n != 0 {
		t.Errorf("desligado: %v", cx.msgs)
	}
	for s, quer := range map[delivery.Stopped]string{
		{App: "google-chrome", Version: "142.0"}: "/painel/patch/programa?app=google-chrome",
		{App: "zoom/macos", Version: "6.5"}:      "/painel/macs/programas?q=zoom",
		{Item: "curl", FixedIn: "8.5"}:           "/painel/patch/item?fix=8.5&id=curl",
	} {
		if got := DeliveryPath(s); got != quer {
			t.Errorf("%+v: %s", s, got)
		}
	}
}
