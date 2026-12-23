package api

import (
	"context"

	"github.com/tasantiago/patchd/internal/tpinstall"
)

// macTargets: a versão a alcançar em cada programa dos Macs.
func (a *api) macTargets(ctx context.Context) (map[string]string, error) {
	approvals, err := a.store.ThirdPartyApprovals(ctx)
	if err != nil {
		return nil, err
	}
	refs, err := a.store.ThirdPartyVersions(ctx)
	if err != nil {
		return nil, err
	}
	return tpinstall.MacTargets(approvals, refs), nil
}
