package api

import (
	"context"
	"slices"
	"strings"
	"time"

	ab "github.com/tasantiago/patchd/internal/integrations/applebusiness"
	"github.com/tasantiago/patchd/internal/protocol"
)

// Apple's institutional criteria participate in the existing fleet/detail/report
// paths. Hybrid devices retain the agent's CVEs and third-party findings.
type appleCompliance struct {
	base    ComplianceSource
	service *ab.Service
	now     func() time.Time
}

func (c appleCompliance) observations(ctx context.Context) (ab.Integration, map[string]ab.Device) {
	conf, err := c.service.Repo.Integration(ctx)
	if err != nil || !conf.Enabled || conf.Policy.MinimumVersion == "" {
		return conf, nil
	}
	snapshot, err := c.service.Repo.Snapshot(ctx)
	if err != nil {
		return conf, nil
	}
	out := map[string]ab.Device{}
	for _, d := range snapshot.Devices {
		if d.MachineID != "" && d.IsMac() {
			out[d.MachineID] = d
		}
	}
	return conf, out
}

func (c appleCompliance) merge(status protocol.ComplianceStatus, d ab.Device, conf ab.Integration) protocol.ComplianceStatus {
	e := ab.Evaluate(d, conf.Policy, c.now())
	state := "desconhecido"
	switch e.Status {
	case ab.StatusUpdated:
		state = "em_dia"
	case ab.StatusPending:
		state = "faltando"
	case ab.StatusStale:
		state = "sem_dado_recente"
	}
	reasons := append([]string{"Apple Business: política institucional macOS " + conf.Policy.MinimumVersion + " " + conf.Policy.MinimumBuild}, e.Reasons...)
	// Institutional requirements can add findings, never erase catalog CVEs or
	// upgrade an unknown catalog evaluation to conformant.
	status.Reasons = append(slices.Clone(status.Reasons), reasons...)
	status.Catalog += " + política Apple Business"
	if e.Evidence != nil && d.Agent == nil {
		status.Hostname = d.Name
		status.OS = "macOS " + e.Evidence.Version
		status.LastSeenAt = e.Evidence.ObservedAt
		status.InventoryCollectedAt = &e.Evidence.ObservedAt
	}
	if state != "em_dia" {
		if state == "faltando" {
			status.State = state
			status.Pending++
			status.PendingUnit = "itens"
		} else if status.State != "faltando" {
			status.State = state
		}
	}

	status.EvaluatedAt = e.At
	return status
}

func (c appleCompliance) Fleet(ctx context.Context) (protocol.ComplianceFleet, error) {
	f, err := c.base.Fleet(ctx)
	if err != nil {
		return f, err
	}
	conf, devices := c.observations(ctx)
	if devices == nil {
		return f, nil
	}
	f.Machines = slices.Clone(f.Machines)
	for i, m := range f.Machines {
		if d, ok := devices[m.MachineID]; ok {
			f.Machines[i] = c.merge(m, d, conf)
		}
	}
	f.Counts = map[string]int{"em_dia": 0, "faltando": 0, "reboot_pendente": 0, "sem_dado_recente": 0, "desconhecido": 0}
	for _, m := range f.Machines {
		f.Counts[m.State]++
	}
	return f, nil
}

func (c appleCompliance) Detail(ctx context.Context, id string) (protocol.ComplianceDetail, bool, error) {
	d, found, err := c.base.Detail(ctx, id)
	if err != nil || !found {
		return d, found, err
	}
	conf, devices := c.observations(ctx)
	if apple, ok := devices[id]; ok {
		d.ComplianceStatus = c.merge(d.ComplianceStatus, apple, conf)
		e := ab.Evaluate(apple, conf.Policy, c.now())
		if d.Target == "" {
			d.Target = conf.Policy.MinimumVersion
		}
		if e.Status == ab.StatusPending {
			d.Items = append(slices.Clone(d.Items), protocol.PendingItem{ID: "apple-business-institutional-policy", FixedIn: conf.Policy.MinimumVersion, Note: strings.Join(e.Reasons, "; ")})
		}
	}
	return d, found, err
}

func (c appleCompliance) Items(ctx context.Context) ([]protocol.MachineItems, error) {
	items, err := c.base.Items(ctx)
	if err != nil {
		return nil, err
	}
	conf, devices := c.observations(ctx)
	if len(devices) == 0 {
		return items, nil
	}
	items = slices.Clone(items)
	for i, m := range items {
		if apple, ok := devices[m.MachineID]; ok {
			e := ab.Evaluate(apple, conf.Policy, c.now())

			if e.Status == ab.StatusPending {
				items[i].Items = append(slices.Clone(items[i].Items), protocol.PendingItem{ID: "apple-business-institutional-policy", FixedIn: conf.Policy.MinimumVersion, Note: strings.Join(e.Reasons, "; ")})
			}
		}
	}
	return items, nil
}
