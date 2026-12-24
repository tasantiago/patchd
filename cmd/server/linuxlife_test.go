package main

import (
	"context"
	"io"
	"log/slog"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/protocol"
)

// O Linux que não recebe mais correções está faltando, mesmo sem nada pendente e mesmo fora do catálogo: é certo que elas não chegam. Com o
// Ubuntu Pro ligado, elas chegam.
func TestLinuxSemSuporteNaoEstaEmDia(t *testing.T) {
	agora := time.Date(2026, 12, 24, 12, 0, 0, 0, time.UTC)
	sim, nao := true, false
	b := &bancoFrota{bancoComplianceFalso: &bancoComplianceFalso{inv: map[string]protocol.InventoryReport{}, estados: map[string]*protocol.MachineState{
		"focal-pro": {Linux: &protocol.LinuxState{Pro: &sim}}, "focal": {Linux: &protocol.LinuxState{Pro: &nao}}, "nova": {Linux: &protocol.LinuxState{SupportEnd: "2026-01-31"}}}}}
	for id, so := range map[string][3]string{"focal": {"ubuntu", "Ubuntu", "20.04"}, "focal-pro": {"ubuntu", "Ubuntu", "20.04"}, "noble": {"ubuntu", "Ubuntu", "24.04"}, "f43": {"fedora", "Fedora Linux", "43"},
		"nova": {"nova", "Distribuição Nova", "1"}} {
		b.inv[id] = protocol.InventoryReport{SchemaVersion: 1, CollectedAt: agora, Hash: "h-" + id, OS: protocol.OSInfo{ID: so[0], Family: "linux", Name: so[1], Version: so[2], Arch: "amd64", Hostname: id}}
		b.maquinas = append(b.maquinas, protocol.MachineSummary{ID: id, Hostname: id, OSName: so[1], OSVersion: so[2], LastSeenAt: agora, InventoryHash: "h-" + id})
	}
	s := newComplianceService(b, slog.New(slog.NewTextHandler(io.Discard, nil)))
	s.now = func() time.Time { return agora }
	fleet, err := s.fleet(context.Background(), modeWarm)
	if err != nil {
		t.Fatal(err)
	}
	for id, quer := range map[string][2]string{
		"focal":     {"faltando", "a distribuição não recebe correções desde 29/05/2025; o Ubuntu Pro as estende até 23/04/2030"},
		"focal-pro": {"desconhecido", "sem avaliação: Ubuntu 20.04 não está no catálogo"},
		"noble":     {"em_dia", ""},
		"f43":       {"faltando", "a distribuição não recebe correções desde 02/12/2026"},
		"nova":      {"faltando", "a distribuição não recebe correções desde 31/01/2026"},
	} {
		i := slices.IndexFunc(fleet.Machines, func(m protocol.ComplianceStatus) bool { return m.MachineID == id })
		if i < 0 {
			t.Fatalf("%s fora do parque", id)
		}
		if m := fleet.Machines[i]; m.State != quer[0] || !strings.Contains(strings.Join(m.Reasons, "|"), quer[1]) {
			t.Errorf("%s: %s %q; quero %s %q", id, m.State, m.Reasons, quer[0], quer[1])
		}
	}
}
