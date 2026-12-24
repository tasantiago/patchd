package alerts

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/store"
)

// Quem aprovou o quê sai uma vez, junto por pessoa: as CVEs de uma correção são uma linha, e o que foi desfeito vem da trilha.
func TestQuemAprovouOQue(t *testing.T) {
	ctx := context.Background()
	st, cx := store.NewMemory(), &caixa{}
	agora := time.Date(2026, 12, 24, 14, 0, 0, 0, time.UTC)
	st.SetClock(func() time.Time { return agora })
	w := &Watcher{Store: st, Mail: cx, Kinds: []string{KindApprovals}, PublicURL: "https://patchd.exemplo.local:8443", Now: func() time.Time { return agora }}
	passo := func(quer int) {
		t.Helper()
		cx.msgs = nil
		if n, err := w.Step(ctx); n != quer || err != nil {
			t.Fatalf("saíram %d avisos, e não %d (%v): %q", n, quer, err, cx.msgs)
		}
	}
	aprova := func(by, note string, goes bool, itens ...string) {
		var l []store.PatchApproval
		for _, x := range itens {
			item, fix, _ := strings.Cut(x, " ")
			a := store.PatchApproval{Item: item, FixedIn: fix, ApprovedBy: by, Note: note}
			if goes {
				a.DeliverSince = &agora
			}
			l = append(l, a)
		}
		if n, err := st.ApprovePatches(ctx, l); err != nil || len(n) != len(itens) {
			t.Fatal(len(n), err)
		}
	}
	aprova("velha.guarda", "", false, "bash 5.1")
	agora = agora.Add(DecisionRecent + time.Minute) // o de ontem não é novidade
	passo(0)

	// Uma pessoa, uma correção de três CVEs, que vai sozinha.
	aprova("ana.souza", "chamado 1234", true, "CVE-2026-1 26300.9711 (KB5127648)", "CVE-2026-2 26300.9711 (KB5127648)", "CVE-2026-3 26300.9711 (KB5127648)")
	passo(1)
	if m := cx.msgs[0]; !strings.HasPrefix(m, "ana.souza aprovou KB5127648 (3 CVEs)\n") || !strings.Contains(m, "ana.souza, pelo painel, em 25/12 14:01 UTC: aprovou KB5127648 (3 CVEs)\nNota: chamado 1234\nVai sozinha a cada computador que precisa.") ||
		!strings.HasSuffix(m, "https://patchd.exemplo.local:8443/painel/patch?status=aprovados") {
		t.Errorf("uma correção: %q", m)
	}
	passo(0) // uma vez só

	// Várias pessoas, por vários caminhos, e o que foi desfeito.
	agora = agora.Add(time.Minute)
	aprova("rui.lima", "via Telegram", false, "curl 8.5.0-2ubuntu10.6", "openssl 3.0.13-0ubuntu3.6")
	_, _ = st.ApproveThirdParty(ctx, store.ThirdPartyApproval{AppID: "google-chrome", Version: "142.0", ApprovedBy: "root (linha de comando)"})
	_, _ = st.ApproveThirdParty(ctx, store.ThirdPartyApproval{AppID: "zoom/macos", Version: "6.5", ApprovedBy: "linha de comando"})
	_, _ = st.SaveInventory(ctx, "60ef97e4-0001", protocol.InventoryReport{SchemaVersion: 1, Hash: "x", OS: protocol.OSInfo{Hostname: "PC-42"}})
	pedido := func(state, by, note string) int64 {
		id, err := st.CreateSelfServiceRequest(ctx, store.SelfServiceRequest{MachineID: "60ef97e4-0001", Account: `EXEMPLO\bia`, AppID: "vlc", Version: "3.0.21", Action: "instalar"})
		if err == nil {
			err = st.DecideSelfServiceRequest(ctx, id, state, by, note, 0, agora)
		}
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	pedido(store.RequestApproved, "ana.souza", "")
	recusado := pedido(store.RequestRefused, "rui.lima", "já há outro programa para isso")
	pedido(store.RequestExpired, "patchd-server", "")
	trilha := func(e store.AuditEvent) {
		if err := st.RecordAudit(ctx, e); err != nil {
			t.Fatal(err)
		}
	}
	trilha(store.AuditEvent{Username: "rui.lima", Action: "autoatendimento.reprovar", Remote: "telegram", Detail: fmt.Sprintf("pedido %d · vlc 3.0.21 · instalar", recusado)})
	trilha(store.AuditEvent{Username: "ana.souza", Action: "patch.revogar", Target: "CVE-2026-1", Detail: "correção 26300.9711 (KB5127648)"})
	trilha(store.AuditEvent{Username: "ana.souza", Action: "terceiros.revogar", Target: "7zip", Detail: "26.01"})
	trilha(store.AuditEvent{Username: "ana.souza", Action: "terceiros.revogar", Target: "7zip", Detail: "26.00 · substituída pelo instalador 7z.exe"}) // não é notícia
	trilha(store.AuditEvent{Username: "ana.souza", Action: "patch.entrega", Target: "curl", Detail: "correção 8.5.0-2ubuntu10.6 · ligada"})
	trilha(store.AuditEvent{Username: "ana.souza", Action: "patch.entrega", Detail: "KB1, KB2 · parada, para ir por campanha"})
	trilha(store.AuditEvent{Username: "ana.souza", Action: "patch.aprovar", Target: "curl", Detail: "correção 8.5.0-2ubuntu10.6"}) // já veio da aprovação
	trilha(store.AuditEvent{Username: "root", Source: "linha de comando", Action: "cli.package.revoke", Detail: "-app zoom -version 6.4 → ok"})
	trilha(store.AuditEvent{Username: "root", Source: "linha de comando", Action: "cli.package.revoke", Detail: "-app zoom -version 6.3 → falhou (código 1)"})
	passo(1)
	m := cx.msgs[0]
	for _, quer := range []string{
		"11 decisões de 4 pessoa(s)\n",
		"rui.lima, pelo robô do Telegram, em 25/12 14:02 UTC: aprovou 2 atualizações\n- curl 8.5.0-2ubuntu10.6\n- openssl 3.0.13-0ubuntu3.6",
		"root, pela linha de comando, em 25/12 14:02 UTC: aprovou google-chrome 142.0",
		"alguém da TI, pela linha de comando, em 25/12 14:02 UTC: aprovou zoom 6.5 (Macs)",
		`ana.souza, pelo painel, em 25/12 14:02 UTC: aprovou o pedido nº 1: instalar vlc 3.0.21, de EXEMPLO\bia em PC-42`,
		"rui.lima, pelo robô do Telegram, em 25/12 14:02 UTC: recusou o pedido nº 2: instalar vlc 3.0.21, de EXEMPLO\\bia em PC-42\n  Motivo: já há outro programa para isso",
		"revogou a aprovação de 2 atualizações\n- 7zip 26.01\n- KB5127648 (CVE-2026-1)",
		"ligou a entrega de curl 8.5.0-2ubuntu10.6",
		"parou a entrega de KB1, KB2\nNota: para ir por campanha",
		"root, pela linha de comando, em 25/12 14:02 UTC: revogou a aprovação de zoom 6.4",
	} {
		if !strings.Contains(m, quer) {
			t.Errorf("sem %q em:\n%s", quer, m)
		}
	}
	for _, sobra := range []string{"substituída", "6.3", "nº 3", "Vai sozinha", "via Telegram"} {
		if strings.Contains(m, sobra) {
			t.Errorf("com %q em:\n%s", sobra, m)
		}
	}
	passo(0)

	// Desligado, ou só com o que o robô manda, este canal não diz nada.
	aprova("ana.souza", "", false, "nano 8.0")
	w.Kinds = []string{}
	passo(0)
	w.Kinds = nil // o padrão do e-mail não tem este aviso
	passo(0)
}
