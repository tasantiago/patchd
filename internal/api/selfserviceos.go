package api

import (
	"cmp"
	"context"
	"slices"

	"github.com/tasantiago/patchd/internal/jobs"
	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/selfservice"
	"github.com/tasantiago/patchd/internal/store"
)

// As atualizações do sistema do Linux pela Central (docs/linux.md): a pessoa instala, quando quiser, o que a TI já aprovou em Patch e a busca do
// computador dela mostra pendente. O mesmo parâmetro das do Windows liga e desliga. O job nunca reinicia: o reinício é o da aba Reinício.

// selfServiceOS monta a seção e o job (nil: desligado, outro sistema, servidor ou sem busca).
func (a *api) selfServiceOS(ctx context.Context, id string) (*selfservice.OSPlan, error) {
	if !a.selfServiceWindowsOn() || a.compliance == nil {
		return nil, nil
	}
	inv, found, err := a.store.LatestInventory(ctx, id)
	if err != nil || !found || inv.OS.Family != "linux" {
		return nil, err
	}
	h, found, err := a.store.HostState(ctx, id)
	if err != nil || !found || !selfservice.LinuxDesktop(h) {
		return nil, err // sem área de trabalho é um servidor: a atualização fica com a TI
	}
	rep, found, err := a.store.LatestScan(ctx, id)
	if err != nil || !found {
		return nil, err
	}
	d, found, err := a.compliance.Detail(ctx, id)
	if err != nil || !found {
		return nil, err
	}
	approvals, err := a.store.PatchApprovals(ctx)
	if err != nil {
		return nil, err
	}
	// Só o que tem versão que corrige e pacote instalado: o resto não é a máquina que resolve.
	pending := slices.DeleteFunc(slices.Clone(d.Items), func(it protocol.PendingItem) bool { return it.FixedIn == "" || len(it.Packages) == 0 })
	approved := store.ApprovedOnly(pending, approvals)
	slices.SortStableFunc(approved, func(x, y protocol.PendingItem) int { return cmp.Compare(exploitedRank(x), exploitedRank(y)) })
	at := rep.ScannedAt
	plan := &selfservice.OSPlan{Params: jobs.ParamsFromPendingAll(approved),
		State: protocol.SelfServiceOSState{Updates: []protocol.SelfServiceOSUpdate{}, Waiting: len(pending) - len(approved), ScanAt: &at}}
	plan.Params.Packages = plan.Params.Packages[:min(len(plan.Params.Packages), jobs.MaxPackages)] // o resto vai no pedido seguinte
	for _, it := range approved {
		plan.State.Updates = append(plan.State.Updates, protocol.SelfServiceOSUpdate{Name: it.ID, Installed: it.Installed, Target: it.FixedIn, Exploited: it.Exploited})
	}
	if h.State.Linux.Packages != nil {
		plan.State.Problem = "quebrado"
	}
	return plan, nil
}

func exploitedRank(it protocol.PendingItem) int {
	if it.Exploited {
		return 0
	}
	return 1
}
