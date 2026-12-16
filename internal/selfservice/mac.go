package selfservice

import (
	"cmp"
	"context"
	"slices"
	"strings"

	"github.com/tasantiago/patchd/internal/jobs"
	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/store"
	"github.com/tasantiago/patchd/internal/thirdparty"
	"github.com/tasantiago/patchd/internal/tpinstall"
)

// A loja do Mac (docs/operacao.md, "Loja no Mac, pelo Installomator"): as mesmas ofertas do autoatendimento
// (a oferta é por programa, e o manifesto tem uma regra por sistema), para os programas com
// a etiqueta do Installomator no manifesto do macOS. A versão é a aprovada mais nova do
// programa, como no painel (tpPlanMac): o Installomator instala a do fabricante, e o servidor
// confere depois. O job é o do botão Atualizar do painel (tpinstall.MacJobParams).

// MacCatalog monta a loja de um usuário num Mac, pelo inventário dele e pelas versões
// aprovadas. member diz se o usuário está no grupo da oferta.
func MacCatalog(offers []store.SelfServiceOffer, member func(group string) bool, sw []protocol.Software, manifest thirdparty.Manifest,
	approvals []store.ThirdPartyApproval) []Item {
	newest := map[string]string{}
	for _, ap := range approvals {
		if cur, ok := newest[ap.AppID]; !ok || thirdparty.CompareVersions(ap.Version, cur) > 0 {
			newest[ap.AppID] = ap.Version
		}
	}
	plan := tpinstall.PlanMac(sw, manifest, func(app string) string { return newest[app] })
	rules := manifest.For("macos")
	var out []Item
	for _, o := range offers {
		i := slices.IndexFunc(rules, func(a thirdparty.App) bool { return a.ID == o.AppID })
		if i < 0 || rules[i].Install == nil || rules[i].Install.Installomator == "" || !allowed(o, member) {
			continue
		}
		rule := rules[i]
		it := Item{AppID: rule.ID, Name: rule.Name, NeedsApproval: o.NeedsApproval, Category: StoreCategory(o), Mac: true}
		if j := slices.IndexFunc(plan, func(d tpinstall.Decision) bool { return d.App.ID == rule.ID }); j >= 0 {
			d := plan[j]
			it.Installed = d.Installed
			if it.Installed == "" && len(d.Entries) > 0 {
				it.Installed = d.Entries[0].Software.Version
			}
			switch {
			case d.State == tpinstall.StateUserOnly && o.CanInstall && newest[rule.ID] != "":
				// Só na pasta do usuário: o Installomator instala a de /Applications (também na
				// oferta que só instala).
				it.Action, it.Target = ActionInstall, newest[rule.ID]
			case !o.CanUpdate:
				it.Action = ActionInstalled
			case d.State == tpinstall.StateUpdate:
				it.Action, it.Target = ActionUpdate, d.Target
			case d.State == tpinstall.StateCurrent:
				it.Action = ActionCurrent
			case d.State == tpinstall.StateNoPackage:
				it.Action, it.Reason = ActionBlocked, "nenhuma versão aprovada para esta máquina"
			default:
				it.Action, it.Reason = ActionBlocked, "fale com o suporte ("+strings.ToLower(tpinstall.Labels[d.State])+": "+d.Reason+")"
			}
		} else {
			if !o.CanInstall {
				continue // não instalado e a oferta só atualiza: nada a mostrar
			}
			if v := newest[rule.ID]; v != "" {
				it.Action, it.Target = ActionInstall, v
			} else {
				it.Action, it.Reason = ActionBlocked, "nenhuma versão aprovada para esta máquina"
			}
		}
		out = append(out, it)
	}
	slices.SortStableFunc(out, func(a, b Item) int {
		return cmp.Or(cmp.Compare(slices.Index(actionOrder, a.Action), slices.Index(actionOrder, b.Action)), strings.Compare(a.Name, b.Name))
	})
	return out
}

// macItems: a loja do Mac, só com o Installomator pronto (o agente anuncia e o servidor tem
// o script); sem ele, vazia (como a loja de uma máquina sem inventário).
func (s *Service) macItems(ctx context.Context, machineID string, inv protocol.InventoryReport, u protocol.SelfServiceUser) ([]Item, error) {
	if s.MacReady == nil || s.MacScript == nil {
		return nil, nil
	}
	why, err := s.MacReady(ctx, machineID)
	if err != nil || why != "" {
		return nil, err
	}
	offers, err := s.Store.SelfServiceOffers(ctx)
	if err != nil {
		return nil, err
	}
	approvals, err := s.Store.ThirdPartyApprovals(ctx)
	if err != nil {
		return nil, err
	}
	return MacCatalog(offers, TokenMember(u.Groups), inv.Software, s.Manifest.Get(), approvals), nil
}

// macParams: o job do Installomator, com o script conferido no servidor.
func (s *Service) macParams(ctx context.Context, machineID string, it Item) (jobs.ThirdPartyParams, string, error) {
	if s.MacReady == nil || s.MacScript == nil {
		return jobs.ThirdPartyParams{}, "o servidor não instala no Mac", nil
	}
	if why, err := s.MacReady(ctx, machineID); err != nil || why != "" {
		return jobs.ThirdPartyParams{}, why, err
	}
	script, why := s.MacScript()
	if script == nil {
		return jobs.ThirdPartyParams{}, "Installomator indisponível no servidor: " + why, nil
	}
	var rule *thirdparty.App
	for _, r := range s.Manifest.For("macos") {
		if r.ID == it.AppID {
			rule = &r
		}
	}
	if rule == nil {
		return jobs.ThirdPartyParams{}, "o programa não tem mais regra do macOS", nil
	}
	p, err := tpinstall.MacJobParams(tpinstall.Decision{App: *rule, State: tpinstall.StateUpdate, Target: it.Target}, *script)
	if err != nil {
		return jobs.ThirdPartyParams{}, "parâmetros do Installomator: " + err.Error(), nil
	}
	return p, "", nil
}
