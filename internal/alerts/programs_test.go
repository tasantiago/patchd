package alerts

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/softpolicy"
	"github.com/tasantiago/patchd/internal/store"
)

// O programa não autorizado que apareceu: um aviso só, por programa, com o motivo; o que já
// estava lá na regra nova, o velho e o que tem exceção não avisam; não repete.
func TestAvisoDosProgramas(t *testing.T) {
	ctx := context.Background()
	st, cx, agora := store.NewMemory(), &caixa{}, time.Now().UTC()
	w := &Watcher{Store: st, Mail: cx, Kinds: []string{KindPrograms}, Now: func() time.Time { return agora }}
	regra := func(n string) int64 {
		id, err := st.AddSoftwareRule(ctx, store.SoftwareRule{Rule: softpolicy.Rule{Name: n, Reason: "motivo do " + n}, CreatedAt: agora})
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	remoto, torrent := regra("AnyDesk"), regra("BitTorrent*")
	poe := func(id string, r int64, nome string, at time.Time, atRule bool, scope string) {
		t.Helper()
		if _, err := st.SaveInventory(ctx, id, protocol.InventoryReport{SchemaVersion: 1, Hash: id, OS: protocol.OSInfo{Hostname: "PC-" + id}}); err != nil {
			t.Fatal(err)
		}
		if _, err := st.SaveSoftwareFindings(ctx, id, []store.SoftwareFinding{{MachineID: id, RuleID: r, AtRule: atRule, Software: protocol.Software{Name: nome, Version: "8.0", Scope: scope}}}, at); err != nil {
			t.Fatal(err)
		}
	}
	for i := range 10 {
		poe(fmt.Sprintf("m%02d", i), remoto, "AnyDesk", agora, false, "machine")
	}
	poe("t1", torrent, "BitTorrent\nWeb", agora, false, "user")
	poe("ja", torrent, "BitTorrent", agora, true, "machine")
	poe("velho", torrent, "BitTorrent", agora.Add(-48*time.Hour), false, "machine")
	poe("pode", torrent, "BitTorrent", agora, false, "machine")
	if _, err := st.SetSoftwareException(ctx, torrent, "pode", true, "ana", agora); err != nil {
		t.Fatal(err)
	}
	if n, err := w.Step(ctx); n != 1 || err != nil {
		t.Fatalf("%d %v", n, err)
	}
	m := cx.msgs[0]
	for _, quer := range []string{"Programa não autorizado em 11 computador(es)", "AnyDesk (10)", "… e mais 2", "BitTorrent* (1)", "PC-t1 · BitTorrent Web 8.0 (só para um usuário)", "Motivo: motivo do AnyDesk", "Nada foi removido"} {
		if !strings.Contains(m, quer) {
			t.Errorf("sem %q:\n%s", quer, m)
		}
	}
	for _, nao := range []string{"PC-ja", "PC-velho", "PC-pode"} {
		if strings.Contains(m, nao) {
			t.Errorf("com %q", nao)
		}
	}
	if n, _ := w.Step(ctx); n != 0 {
		t.Error("repetiu")
	}
	if !slices.Contains(TelegramDefaultKinds, KindPrograms) || slices.Contains(DefaultKinds, KindPrograms) {
		t.Error("no canal por padrão; no e-mail, não")
	}
}
