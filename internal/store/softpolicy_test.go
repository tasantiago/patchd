package store

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/softpolicy"
)

type contratoNaoAutorizados interface {
	SaveInventory(ctx context.Context, id string, rep protocol.InventoryReport) (bool, error)
	RetireMachine(ctx context.Context, id, reason, by string) (bool, error)
	SoftwareRules(ctx context.Context) ([]SoftwareRule, error)
	AddSoftwareRule(ctx context.Context, r SoftwareRule) (int64, error)
	DeleteSoftwareRule(ctx context.Context, id int64) (SoftwareRule, bool, error)
	SetSoftwareException(ctx context.Context, ruleID int64, machineID string, allow bool, by string, at time.Time) (bool, error)
	SaveSoftwareFindings(ctx context.Context, machineID string, list []SoftwareFinding, at time.Time) (int, error)
	SoftwareFindings(ctx context.Context, f SoftwareFindingFilter) ([]SoftwareFinding, error)
}

// A lista sem repetição; o achado mantém a data em que apareceu, some quando sai, e a troca de
// uma máquina não mexe nas outras; a exceção marca; tirar a regra leva os achados.
func testarNaoAutorizados(t *testing.T, st contratoNaoAutorizados) {
	ctx := context.Background()
	agora := time.Now().UTC().Truncate(time.Microsecond)
	for _, m := range []string{"prog-a", "prog-b"} {
		if _, err := st.SaveInventory(ctx, m, protocol.InventoryReport{SchemaVersion: 1, Hash: m, OS: protocol.OSInfo{Family: "windows", Hostname: "PC-" + m}}); err != nil {
			t.Fatal(err)
		}
	}
	regra := func(n, pub string) (int64, error) {
		return st.AddSoftwareRule(ctx, SoftwareRule{Rule: softpolicy.Rule{Name: n, Publisher: pub, Reason: "teste\x00"}, CreatedBy: "ana", CreatedAt: agora})
	}
	r1, err := regra("Zeta", "")
	if err != nil || r1 == 0 {
		t.Fatal(r1, err)
	}
	r2, err := regra("alfa", "Exemplo")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := regra("ZETA", ""); !errors.Is(err, ErrRuleExists) {
		t.Errorf("repetida: %v", err)
	}
	if l, err := st.SoftwareRules(ctx); err != nil || len(l) != 2 || l[0].ID != r2 || l[1].Reason != "teste\uFFFD" || l[1].CreatedBy != "ana" || !l[1].CreatedAt.Equal(agora) {
		t.Errorf("lista: %+v %v", l, err)
	}
	acha := func(m string, r int64, name string) SoftwareFinding {
		return SoftwareFinding{MachineID: m, RuleID: r, Software: protocol.Software{Name: name, Version: "1", Source: "hklm:" + name, Scope: "machine", Uninstall: "msi", ProductCode: "{x}", User: "u", Publisher: "p"}}
	}
	salva := func(m string, at time.Time, quer int, l ...SoftwareFinding) {
		t.Helper()
		if n, err := st.SaveSoftwareFindings(ctx, m, l, at); err != nil || n != quer {
			t.Fatalf("novos: %d (era %d) %v", n, quer, err)
		}
	}
	antiga := acha("prog-b", r1, "Zeta")
	antiga.AtRule = true
	// Regra e máquina que não existem mais são ignoradas.
	salva("", agora, 2, acha("prog-a", r1, "Zeta"), antiga, acha("prog-a", 9999, "x"), acha("sumiu", r1, "x"))
	nova := acha("prog-a", r1, "Zeta")
	nova.Software.Version = "2"
	salva("prog-a", agora.Add(time.Hour), 1, nova, acha("prog-a", r2, "alfa"))
	l, err := st.SoftwareFindings(ctx, SoftwareFindingFilter{})
	if err != nil || len(l) != 3 || l[0].RuleID != r2 || l[0].Hostname != "PC-prog-a" || l[0].Software != acha("prog-a", r2, "alfa").Software {
		t.Fatalf("achados: %+v %v", l, err)
	}
	if l, _ := st.SoftwareFindings(ctx, SoftwareFindingFilter{MachineID: "prog-a", RuleID: r1}); len(l) != 1 || l[0].Software.Version != "2" || !l[0].FirstSeen.Equal(agora) || !l[0].LastSeen.Equal(agora.Add(time.Hour)) {
		t.Errorf("mantém a data: %+v", l)
	}
	// Novidade: o que já estava na regra nova não conta.
	if l, _ := st.SoftwareFindings(ctx, SoftwareFindingFilter{Since: agora}); len(l) != 2 {
		t.Errorf("novidades: %+v", l)
	}
	if ok, err := st.SetSoftwareException(ctx, r1, "prog-b", true, "ana", agora); !ok || err != nil {
		t.Fatal(ok, err)
	}
	if ok, _ := st.SetSoftwareException(ctx, r1, "sumiu", true, "ana", agora); ok {
		t.Error("exceção para máquina que não existe")
	}
	if l, _ := st.SoftwareFindings(ctx, SoftwareFindingFilter{MachineID: "prog-b"}); len(l) != 1 || !l[0].Allowed || !l[0].AtRule {
		t.Errorf("exceção: %+v", l)
	}
	if ok, _ := st.SetSoftwareException(ctx, r1, "prog-b", false, "ana", agora); !ok {
		t.Error("tirar a exceção")
	}
	if l, _ := st.SoftwareFindings(ctx, SoftwareFindingFilter{MachineID: "prog-b"}); l[0].Allowed {
		t.Error("exceção tirada")
	}
	// O programa saiu da máquina A; a B não muda.
	salva("prog-a", agora.Add(2*time.Hour), 0, acha("prog-a", r2, "alfa"))
	if l, _ := st.SoftwareFindings(ctx, SoftwareFindingFilter{RuleID: r1}); len(l) != 1 || l[0].MachineID != "prog-b" {
		t.Errorf("saiu: %+v", l)
	}
	// Uma comparação do parque que começou antes não apaga o que chegou depois.
	salva("", agora.Add(time.Hour), 0, acha("prog-b", r1, "Zeta"))
	if l, _ := st.SoftwareFindings(ctx, SoftwareFindingFilter{}); len(l) != 2 {
		t.Errorf("comparação atrasada: %+v", l)
	}
	if ok, err := st.RetireMachine(ctx, "prog-b", "aposentada no teste", "ana"); !ok || err != nil {
		t.Fatal(ok, err)
	}
	if l, _ := st.SoftwareFindings(ctx, SoftwareFindingFilter{}); len(l) != 1 {
		t.Errorf("aposentada: %+v", l)
	}
	if r, ok, err := st.DeleteSoftwareRule(ctx, r2); !ok || err != nil || r.Name != "alfa" {
		t.Error(r, ok, err)
	}
	if _, ok, _ := st.DeleteSoftwareRule(ctx, r2); ok {
		t.Error("tirar de novo")
	}
	if l, _ := st.SoftwareFindings(ctx, SoftwareFindingFilter{}); len(l) != 0 {
		t.Errorf("achados da regra tirada: %+v", l)
	}
}

func TestNaoAutorizadosMemoria(t *testing.T) { testarNaoAutorizados(t, NewMemory()) }

func TestNaoAutorizadosPostgres(t *testing.T) {
	pool := bancoDeTeste(t)
	if err := Migrate(context.Background(), pool, silencioso()); err != nil {
		t.Fatal(err)
	}
	testarNaoAutorizados(t, NewPostgres(pool))
}
