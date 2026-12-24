package selfservice

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"

	"github.com/tasantiago/patchd/internal/jobs"
	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/store"
	"github.com/tasantiago/patchd/internal/thirdparty"
)

// A loja do Linux (docs/linux.md): as mesmas ofertas do autoatendimento, para os programas da lista do Linux. A pessoa só instala: a versão é
// a da distribuição, e as atualizações chegam com as do sistema.

// LinuxCatalog monta a loja de um usuário num Linux. member diz se ele está no grupo da oferta.
func LinuxCatalog(offers []store.SelfServiceOffer, member func(group string) bool, sw []protocol.Software, manifest thirdparty.Manifest) []Item {
	rules := manifest.LinuxApps()
	manager, stores := "", map[string]bool{}
	for _, s := range sw {
		switch from, _ := s.Store(); {
		case from != "":
			stores[from] = true
		case s.Source == protocol.SourceDpkg:
			manager = "dpkg"
		case s.Source == protocol.SourceRPM:
			manager = "rpm"
		}
	}
	var out []Item
	for _, o := range offers {
		i := slices.IndexFunc(rules, func(a thirdparty.App) bool { return a.ID == o.AppID })
		if i < 0 || !allowed(o, member) {
			continue
		}
		rule := rules[i]
		it := Item{AppID: rule.ID, Name: rule.Name, NeedsApproval: o.NeedsApproval, Category: StoreCategory(o), Linux: true}
		l := *rule.Install.Linux
		switch s, have := rule.InstalledOn(sw); {
		case have:
			it.Action, it.Installed = ActionInstalled, s.Version
		case !o.CanInstall:
			continue // a oferta só atualiza, e no Linux quem atualiza é o sistema
		case len(l.For(manager)) == 0 && (l.Snap == "" || !stores["Snap"]) && (l.Flatpak == "" || !stores["Flatpak"]):
			it.Action, it.Reason = ActionBlocked, "não há de onde instalar neste computador"
		default:
			it.Action = ActionInstall
		}
		out = append(out, it)
	}
	slices.SortStableFunc(out, func(a, b Item) int {
		return cmp.Or(cmp.Compare(slices.Index(actionOrder, a.Action), slices.Index(actionOrder, b.Action)), strings.Compare(a.Name, b.Name))
	})
	return out
}

// linuxItems: a loja do Linux, só com um agente que instala; sem ele, vazia.
func (s *Service) linuxItems(ctx context.Context, machineID string, inv protocol.InventoryReport, u protocol.SelfServiceUser) ([]Item, error) {
	caps, err := s.Store.MachineCapabilities(ctx, machineID)
	if err != nil || !slices.Contains(caps, protocol.CapabilityLinuxInstall) {
		return nil, err
	}
	offers, err := s.Store.SelfServiceOffers(ctx)
	if err != nil {
		return nil, err
	}
	return LinuxCatalog(offers, TokenMember(u.Groups), inv.Software, s.Manifest.Get()), nil
}

// issueLinux cria o job que instala o programa, com a pessoa como autora. why: por que não.
func (s *Service) issueLinux(ctx context.Context, machineID string, it Item, account string) (rec jobs.Record, why string, err error) {
	rules := s.Manifest.Get().LinuxApps()
	i := slices.IndexFunc(rules, func(a thirdparty.App) bool { return a.ID == it.AppID })
	if i < 0 {
		return rec, "o programa saiu da lista do Linux", nil
	}
	p := jobs.InstallParams{App: rules[i].ID, Name: rules[i].Name, LinuxPackages: *rules[i].Install.Linux}
	if err := p.Validate(); err != nil {
		return rec, err.Error(), nil
	}
	raw, err := json.Marshal(p)
	if err != nil {
		return rec, "", err
	}
	rec, err = jobs.Issue(ctx, s.Store, s.Key, jobs.Request{MachineID: machineID, Type: jobs.TypeInstall, TTL: JobTTL, By: Author(account), Params: raw}, s.Now())
	if errors.Is(err, jobs.ErrMachineUnavailable) {
		return rec, "a máquina não está mais no parque", nil
	}
	return rec, "", err
}
