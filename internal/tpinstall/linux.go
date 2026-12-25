package tpinstall

import (
	"context"
	"slices"

	"github.com/tasantiago/patchd/internal/jobs"
	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/thirdparty"
)

// Programas novos nos computadores com Linux (docs/linux.md): a campanha e a previsão dela.

// LinuxDecision diz o que um computador recebe ao pedir um programa da lista: o job, ou por que ele fica fora.
func LinuxDecision(rule thirdparty.App, inv protocol.InventoryReport, caps []string) (*jobs.InstallParams, string) {
	from := jobs.SourcesOf(inv.Software)
	switch {
	case inv.OS.Family != "linux":
		return nil, "não é Linux"
	case !slices.Contains(caps, protocol.CapabilityLinuxInstall):
		return nil, "agente sem a instalação (atualize o agente)"
	case rule.Install.Linux.Complete(inv.Software):
		return nil, "já instalado"
	case !rule.Install.Linux.From(from):
		return nil, "sem de onde instalar"
	}
	return &jobs.InstallParams{App: rule.ID, Name: rule.Name, LinuxPackages: rule.Install.Linux.To(from)}, ""
}

func (c Campaigner) linuxRule(app string) (thirdparty.App, bool) {
	rules := c.rules().LinuxApps()
	i := slices.IndexFunc(rules, func(r thirdparty.App) bool { return r.ID == app })
	if i < 0 {
		return thirdparty.App{}, false
	}
	return rules[i], true
}

// LinuxReady: a campanha pode levar o programa (reason vazio).
func (c Campaigner) LinuxReady(app string) (reason string) {
	if _, ok := c.linuxRule(app); !ok {
		return "o programa " + app + " saiu da lista do Linux"
	}
	return ""
}

// LinuxJob decide a máquina.
func (c Campaigner) LinuxJob(ctx context.Context, machineID, app string) (*jobs.InstallParams, string, error) {
	rule, ok := c.linuxRule(app)
	if !ok {
		return nil, "o programa saiu da lista do Linux", nil
	}
	inv, found, err := c.Store.LatestInventory(ctx, machineID)
	if err != nil || !found {
		return nil, "sem inventário", err
	}
	caps, err := c.Store.MachineCapabilities(ctx, machineID)
	if err != nil {
		return nil, "", err
	}
	p, skip := LinuxDecision(rule, inv, caps)
	return p, skip, nil
}
