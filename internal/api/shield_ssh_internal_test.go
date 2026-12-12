package api

import (
	"context"
	"log/slog"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/shield"
)

// docs/shield.md: presença é "sessão ativa (console ou área de trabalho remota)". O SSH e o
// terminal local também contavam: quem entra por SSH para a manutenção "usava a máquina no dia",
// e um alerta dela quebrava a sequência dessa pessoa.
func TestShieldPresencaSoConsoleOuRDP(t *testing.T) {
	st, pool := shieldPG(t)
	ctx := context.Background()
	agora := time.Date(2026, 11, 24, 15, 0, 0, 0, time.UTC) // uma terça
	users := `{"users":[{"account":"EXEMPLO\\ana.souza","session":"console","active":true},
		{"account":"EXEMPLO\\bia","session":"rdp","active":true},
		{"account":"EXEMPLO\\suporte.ti","session":"ssh","active":true},
		{"account":"EXEMPLO\\caio","session":"terminal","active":true}]}`
	if _, err := pool.Exec(ctx, `INSERT INTO machines (id, state, last_seen_at) VALUES ('m-a', $1::jsonb, $2)`, users, agora.Add(-time.Minute)); err != nil {
		t.Fatal(err)
	}
	var invID int64
	if err := pool.QueryRow(ctx, `INSERT INTO inventory_reports (machine_id, hash, schema_version, collected_at, hostname, report) VALUES ('m-a', 'h', 1, $1, 'srv-lab', '{}') RETURNING id`,
		agora.Add(-time.Hour)).Scan(&invID); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `UPDATE machines SET current_inventory_id = $1 WHERE id = 'm-a'`, invID); err != nil {
		t.Fatal(err)
	}
	inv := agora.Add(-time.Hour)
	cs := &complianceShield{status: []protocol.ComplianceStatus{{MachineID: "m-a", State: "em_dia", InventoryCollectedAt: &inv, Catalog: "x"}}}
	pol := shield.Default()
	pol.Enabled = true
	if _, err := st.SaveShieldPolicy(ctx, pol, "", "admin"); err != nil {
		t.Fatal(err)
	}
	a := &api{store: st, compliance: cs, logger: slog.New(slog.DiscardHandler), now: func() time.Time { return agora }}
	if err := a.shieldRun(ctx, st, agora); err != nil {
		t.Fatal(err)
	}
	on, err := st.ShieldPresentOn(ctx, dateOf(agora, pol.Location(time.UTC)))
	if err != nil {
		t.Fatal(err)
	}
	ids := on["m-a"]
	quem := map[string]bool{}
	for _, acc := range []string{`exemplo\ana.souza`, `exemplo\bia`, `exemplo\suporte.ti`, `exemplo\caio`} {
		pl, ok, _ := st.ShieldPlayerByAccount(ctx, acc)
		for _, id := range ids {
			if ok && id == pl.ID {
				quem[acc] = true
			}
		}
	}
	if !quem[`exemplo\ana.souza`] || !quem[`exemplo\bia`] || quem[`exemplo\suporte.ti`] || quem[`exemplo\caio`] {
		t.Fatalf("presença: %v (queria só a do console e a do RDP)", quem)
	}
}
