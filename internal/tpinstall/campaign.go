package tpinstall

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/tasantiago/patchd/internal/campaign"
	"github.com/tasantiago/patchd/internal/installomator"
	"github.com/tasantiago/patchd/internal/jobs"
	"github.com/tasantiago/patchd/internal/pkgcache"
	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/store"
	"github.com/tasantiago/patchd/internal/thirdparty"
)

// CampaignStore é o que a campanha de terceiros lê do banco.
type CampaignStore interface {
	LatestInventory(ctx context.Context, id string) (protocol.InventoryReport, bool, error)
	ThirdPartyPackages(ctx context.Context) ([]store.ThirdPartyPackage, error)
	ThirdPartyApprovals(ctx context.Context) ([]store.ThirdPartyApproval, error)
	ThirdPartyVersions(ctx context.Context) ([]thirdparty.Ref, error)
	MachineCapabilities(ctx context.Context, id string) ([]string, error)
}

// Campaigner decide a campanha de terceiros (Aula 14.7): uma versão aprovada de um
// programa, levada pelas etapas. Cada máquina passa pelo mesmo plano do painel e do
// package plan, só que com os instaladores guardados daquela versão: quem já está nela
// (ou acima) fica "em dia"; duplicado, bundle e os outros casos ficam fora, com o motivo.
type Campaigner struct {
	Store    CampaignStore
	Manifest thirdparty.Manifest
	// Rules: as regras que valem agora (o programa incluído pelo painel entra na hora); nil:
	// vale Manifest.
	Rules *thirdparty.Live
	Dir   string // PATCHD_CONTENT_DIR/pacotes; vazio: o servidor não guarda instaladores
	// Installomator: a versão do script que vai aos Macs (internal/installomator); nil: os
	// Macs ficam fora das campanhas de terceiros.
	Installomator *installomator.Script
	// Regularize: o parâmetro da regularização (Options.Regularize), lido a cada máquina.
	// nil: desligada.
	Regularize func() bool
}

// options: as opções do plano da máquina (a regularização e se o agente dela remove a
// instalação antiga).
func (c Campaigner) options(ctx context.Context, machineID string) (Options, error) {
	o := Options{Regularize: c.Regularize != nil && c.Regularize()}
	if !o.Regularize && !NeedsCaps(c.rules()) {
		return o, nil
	}
	caps, err := c.Store.MachineCapabilities(ctx, machineID)
	o.CanReplace = slices.Contains(caps, protocol.CapabilityRegularize)
	o.CanTryOpen = slices.Contains(caps, protocol.CapabilityTryOpen)
	return o, err
}

// rules: o manifesto de agora.
func (c Campaigner) rules() thirdparty.Manifest {
	if c.Rules != nil {
		return c.Rules.Get()
	}
	return c.Manifest
}

// macRule: a regra do macOS do programa (também "google-chrome/macos"), com o rótulo do Installomator.
func (c Campaigner) macRule(app string) *thirdparty.App {
	app, _ = MacOnly(app)
	for _, r := range c.rules().For("macos") {
		if r.ID == app && r.Install != nil && r.Install.Installomator != "" {
			return &r
		}
	}
	return nil
}

// MacScript confere o Installomator no cache: o script e o motivo de não haver.
func (c Campaigner) MacScript() (*MacScript, string) {
	switch {
	case c.Installomator == nil:
		return nil, "o servidor está sem o Installomator configurado"
	case c.Dir == "":
		return nil, "o servidor não guarda instaladores (PATCHD_CONTENT_DIR)"
	}
	n, err := installomator.Check(c.Dir, *c.Installomator)
	if err != nil {
		return nil, fmt.Sprintf("o Installomator %s não está no cache ou não confere (%v): catalog sync -source terceiros", c.Installomator.Version, err)
	}
	return &MacScript{SHA256: c.Installomator.SHA256, Size: n}, ""
}

func (c Campaigner) rule(app string) *thirdparty.App {
	for _, r := range c.rules().For("windows") {
		if r.ID == app && r.Install != nil {
			return &r
		}
	}
	return nil
}

// versionPackages: os instaladores guardados de uma versão do programa (um por tipo e
// arquitetura).
func versionPackages(all []store.ThirdPartyPackage, app, version string) []store.ThirdPartyPackage {
	var out []store.ThirdPartyPackage
	for _, p := range all {
		if p.AppID == app && p.Version == version {
			out = append(out, p)
		}
	}
	return out
}

// Ready confere a versão antes de cada etapa: regra com install, aprovação em vigor, ao
// menos um instalador guardado, cada um conferindo pelo SHA-256 no cache e cabendo num job.
// reason vazio: pronta. err é falha de leitura (o laço tenta de novo no minuto seguinte).
func (c Campaigner) Ready(ctx context.Context, app, version string) (string, error) {
	rule := c.rule(app)
	mac := c.macRule(app)
	if rule == nil && mac == nil {
		return fmt.Sprintf("o programa %q não tem \"install\" nas regras", app), nil
	}
	approvals, err := c.Store.ThirdPartyApprovals(ctx)
	if err != nil {
		return "", err
	}
	approved := false
	for _, a := range approvals {
		approved = approved || a.AppID == app && a.Version == version
	}
	if !approved {
		return fmt.Sprintf("%s %s não está aprovado (a aprovação pode ter sido revogada)", app, version), nil
	}
	if rule == nil { // só Mac: vale o Installomator no cache
		_, why := c.MacScript()
		return why, nil
	}
	all, err := c.Store.ThirdPartyPackages(ctx)
	if err != nil {
		return "", err
	}
	pkgs := versionPackages(all, app, version)
	if len(pkgs) == 0 && mac != nil && !slices.ContainsFunc(all, func(p store.ThirdPartyPackage) bool { return p.AppID == app }) {
		// Sem nenhum instalador do Windows guardado, o programa só é cuidado nos Macs: a campanha anda por eles (os do Windows
		// ficam "sem pacote"), se o Installomator estiver no cache.
		_, why := c.MacScript()
		return why, nil
	}
	switch {
	case len(pkgs) == 0 && mac != nil:
		// Guarda o de outra versão: faltou baixar o desta. Sem parar aqui, a campanha pularia todos os Windows em silêncio.
		return fmt.Sprintf("nenhum instalador de %s %s guardado (package fetch); para levar só aos Macs, aprove em Macs › Programas", app, version), nil
	case len(pkgs) == 0:
		return fmt.Sprintf("nenhum instalador de %s %s guardado (package fetch)", app, version), nil
	case c.Dir == "":
		return "o servidor não guarda instaladores (PATCHD_CONTENT_DIR)", nil
	}
	for i := range pkgs {
		pk := &pkgs[i]
		if _, err := pkgcache.Check(c.Dir, pk.SHA256, pk.MSI()); err != nil {
			return fmt.Sprintf("o instalador %s/%s de %s %s não confere no cache (%v): package fetch -app %s", pk.Type, pk.Architecture, app, version, err, app), nil
		}
		if _, err := JobParams(Decision{App: *rule, State: StateUpdate, Package: pk}); err != nil {
			return fmt.Sprintf("o instalador %s/%s de %s %s não cabe num job: %v", pk.Type, pk.Architecture, app, version, err), nil
		}
	}
	return "", nil
}

// Job decide a máquina: os parâmetros do job, ou por que ela fica fora.
func (c Campaigner) Job(ctx context.Context, machineID, app, version string) (*jobs.ThirdPartyParams, string, error) {
	inv, found, err := c.Store.LatestInventory(ctx, machineID)
	switch {
	case err != nil:
		return nil, "", err
	case found && inv.OS.ID == "macos":
		return c.macJob(ctx, machineID, inv, app)
	case !found || inv.OS.ID != "windows":
		return nil, campaign.SkipNoInventory, nil
	}
	arch, ok := MachineArch(inv.OS.Arch)
	if !ok {
		return nil, campaign.SkipNoArch, nil
	}
	all, err := c.Store.ThirdPartyPackages(ctx)
	if err != nil {
		return nil, "", err
	}
	opts, err := c.options(ctx, machineID)
	if err != nil {
		return nil, "", err
	}
	for _, d := range PlanWith(inv.Software, c.rules(), versionPackages(all, app, version), arch, opts) {
		if d.App.ID != app {
			continue
		}
		if d.State != StateUpdate {
			return nil, strings.ToLower(Labels[d.State]), nil
		}
		p, err := JobParams(d)
		if err != nil {
			return nil, "instalador fora do job", nil
		}
		return &p, "", nil
	}
	return nil, campaign.SkipNoProgram, nil
}

// macJob decide um Mac: o job do Installomator, ou por que ele fica fora. O Installomator instala sempre a mais nova do
// fabricante: o que se confere depois é a versão a alcançar nos Macs (MacTargets), e não a da campanha, que pode ser a do Windows.
func (c Campaigner) macJob(ctx context.Context, machineID string, inv protocol.InventoryReport, app string) (*jobs.ThirdPartyParams, string, error) {
	if c.macRule(app) == nil {
		return nil, campaign.SkipNoMacRule, nil
	}
	app, _ = MacOnly(app)
	caps, err := c.Store.MachineCapabilities(ctx, machineID)
	if err != nil {
		return nil, "", err
	}
	if !slices.Contains(caps, protocol.CapabilityInstallomator) {
		return nil, "agente do Mac sem o Installomator (atualize o agente)", nil
	}
	script, why := c.MacScript()
	if script == nil {
		return nil, why, nil
	}
	approvals, err := c.Store.ThirdPartyApprovals(ctx)
	if err != nil {
		return nil, "", err
	}
	refs, err := c.Store.ThirdPartyVersions(ctx)
	if err != nil {
		return nil, "", err
	}
	targets := MacTargets(approvals, refs)
	for _, d := range PlanMac(inv.Software, c.rules(), func(app string) string { return targets[app] }) {
		if d.App.ID != app {
			continue
		}
		if d.State != StateUpdate {
			return nil, strings.ToLower(Labels[d.State]), nil
		}
		p, err := MacJobParams(d, *script)
		if err != nil {
			return nil, "job do Installomator inválido", nil
		}
		return &p, "", nil
	}
	return nil, campaign.SkipNoProgram, nil
}

// Approved lista, para a campanha de todos os programas aprovados, a versão aprovada mais nova
// de cada programa que tem "install" nas regras (implementa campaign.ThirdPartyCatalog). Se a
// versão está pronta, quem decide é o Ready, a cada etapa. O programa vem antes da aprovação só
// dos Macs ("google-chrome" antes de "google-chrome/macos").
func (c Campaigner) Approved(ctx context.Context) ([]campaign.AppVersion, error) {
	approvals, err := c.Store.ThirdPartyApprovals(ctx)
	if err != nil {
		return nil, err
	}
	best := map[string]string{}
	for _, a := range approvals {
		if c.rule(a.AppID) == nil && c.macRule(a.AppID) == nil {
			continue
		}
		// thirdparty.CompareVersions: uma ordem (antes, número e texto misturados: a escolhida
		// dependia da ordem das aprovações).
		if cur, ok := best[a.AppID]; !ok || thirdparty.CompareVersions(a.Version, cur) > 0 {
			best[a.AppID] = a.Version
		}
	}
	out := make([]campaign.AppVersion, 0, len(best))
	for _, app := range slices.Sorted(maps.Keys(best)) {
		out = append(out, campaign.AppVersion{App: app, Version: best[app]})
	}
	return out, nil
}
