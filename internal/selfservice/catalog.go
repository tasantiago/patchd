// Package selfservice decide o que o usuário de uma máquina pode pedir sozinho no
// autoatendimento (Módulo 17): a "loja" com os programas homologados. A decisão junta a
// oferta do admin (Aula 17.1: o programa, atualizar e/ou instalar, para quais grupos do AD),
// a aprovação da versão (14.5) e o plano da máquina (14.3). O usuário nunca escolhe versão,
// arquivo ou argumento: só o programa, entre os que aparecem aqui.
package selfservice

import (
	"cmp"
	"fmt"
	"slices"
	"strings"

	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/store"
	"github.com/tasantiago/patchd/internal/thirdparty"
	"github.com/tasantiago/patchd/internal/tpinstall"
)

// Ações de um item.
const (
	ActionUpdate    = "atualizar"    // instalado, com versão aprovada mais nova
	ActionInstall   = "instalar"     // não instalado, e a oferta libera instalar
	ActionCurrent   = "em_dia"       // instalado na versão aprovada mais nova (ou acima)
	ActionInstalled = "instalado"    // instalado; a oferta não libera atualizar
	ActionBlocked   = "indisponivel" // liberado, mas o patchd não pode fazer nesta máquina
)

var actionOrder = []string{ActionUpdate, ActionInstall, ActionBlocked, ActionCurrent, ActionInstalled}

// Item é um programa como o usuário vê na máquina.
type Item struct {
	AppID, Name string
	Installed   string // versão instalada (vazia: não instalado)
	Target      string // a versão que o pedido levaria
	Action      string
	Reason      string // indisponível: por quê
	// NeedsApproval (Aula 18.3): a oferta exige que a TI aprove o pedido.
	NeedsApproval bool
	// Replaces: a atualização troca a instalação (tpinstall.Decision.Regularize).
	Replaces bool
	// Category: a categoria na loja (protocol.StoreCategories).
	Category string
	// PerUser: instala só no perfil de quem pede (thirdparty.App.PerUser).
	PerUser bool
	// Mac: o item é da loja do Mac (o job é o Installomator, MacCatalog).
	Mac bool
	// Linux: o item é da loja do Linux (o job é o instalar, LinuxCatalog).
	Linux bool
}

// StoreCategory: a categoria da oferta na loja, ou a padrão do programa.
func StoreCategory(o store.SelfServiceOffer) string {
	if o.Category != "" {
		return o.Category
	}
	return thirdparty.DefaultStoreCategory(o.AppID)
}

// Machine é o que o catálogo usa da máquina.
type Machine struct {
	Software []protocol.Software
	Arch     string // tpinstall.MachineArch
	// Options: o que o plano faz além da atualização do mesmo tipo (a regularização).
	Options tpinstall.Options
	// UserSID: o SID de quem vê a loja (os programas por usuário: as instalações dele);
	// CanUserInstall: o agente instala no perfil do usuário (protocol.CapabilityUserInstall).
	UserSID        string
	CanUserInstall bool
}

// Catalog monta a loja de um usuário numa máquina. member diz se o usuário está no grupo
// (Aula 17.2: o AD, com grupos aninhados; na prévia do painel, a lista digitada).
func Catalog(offers []store.SelfServiceOffer, member func(group string) bool, m Machine, manifest thirdparty.Manifest,
	pkgs []store.ThirdPartyPackage, approvals []store.ThirdPartyApproval) []Item {
	ok := map[string]bool{}
	for _, a := range approvals {
		ok[store.TPApprovalKey(a.AppID, a.Version)] = true
	}
	// Só o que está aprovado: a oferta libera o programa, nunca uma versão.
	var approved []store.ThirdPartyPackage
	for _, p := range pkgs {
		if ok[store.TPApprovalKey(p.AppID, p.Version)] {
			approved = append(approved, p)
		}
	}
	plan := tpinstall.PlanWith(m.Software, manifest, approved, m.Arch, m.Options)
	rules := manifest.For("windows")

	var out []Item
	for _, o := range offers {
		i := slices.IndexFunc(rules, func(a thirdparty.App) bool { return a.ID == o.AppID })
		if i < 0 || rules[i].Install == nil || !allowed(o, member) {
			continue
		}
		rule := rules[i]
		it := Item{AppID: rule.ID, Name: rule.Name, NeedsApproval: o.NeedsApproval, Category: StoreCategory(o)}
		if rule.PerUser() {
			it.PerUser = true
			if userItem(&it, o, rule, m, approved) {
				out = append(out, it)
			}
			continue
		}
		if j := slices.IndexFunc(plan, func(d tpinstall.Decision) bool { return d.App.ID == rule.ID }); j >= 0 {
			d := plan[j]
			it.Installed = d.Installed
			switch {
			case !o.CanUpdate:
				it.Action = ActionInstalled
			case d.State == tpinstall.StateUpdate:
				it.Action, it.Target, it.Replaces = ActionUpdate, d.Package.Version, d.Regularize != nil
			case d.State == tpinstall.StateCurrent && rule.NoVersion():
				it.Action = ActionInstalled // sem versão: instalado, e ele mesmo se atualiza
			case d.State == tpinstall.StateCurrent:
				it.Action = ActionCurrent
			case d.State == tpinstall.StateNoPackage:
				it.Action, it.Reason = ActionBlocked, noPackageReason(rule.ID, approved, d)
			default:
				it.Action, it.Reason = ActionBlocked, "fale com o suporte ("+strings.ToLower(tpinstall.Labels[d.State])+": "+d.Reason+")"
			}
			if it.Installed == "" && len(d.Entries) > 0 {
				it.Installed = d.Entries[0].Software.Version
			}
		} else {
			if !o.CanInstall {
				continue // não instalado e a oferta só atualiza: nada a mostrar
			}
			if p := tpinstall.ForNewInstall(rule, approved, m.Arch); p != nil {
				it.Action, it.Target = ActionInstall, p.Version
			} else {
				it.Action, it.Reason = ActionBlocked, noInstallerReason(rule.ID, approved)
			}
		}
		out = append(out, it)
	}
	slices.SortStableFunc(out, func(a, b Item) int {
		return cmp.Or(cmp.Compare(slices.Index(actionOrder, a.Action), slices.Index(actionOrder, b.Action)), strings.Compare(a.Name, b.Name))
	})
	return out
}

// userItem: o item do programa por usuário, pelas instalações de quem vê a loja (as do perfil
// dele, pelo SID). false: nada a mostrar (não instalado e a oferta só atualiza).
func userItem(it *Item, o store.SelfServiceOffer, rule thirdparty.App, m Machine, approved []store.ThirdPartyPackage) bool {
	for _, s := range m.Software {
		if s.Scope == "user" && m.UserSID != "" && strings.EqualFold(s.User, m.UserSID) && !s.SystemComponent && rule.Matches(s.Name, s.Publisher) &&
			(it.Installed == "" || newerVersion(s.Version, it.Installed)) {
			it.Installed = s.Version
		}
	}
	if rule.NoVersion() {
		for _, s := range m.Software {
			if s.Scope == "user" && m.UserSID != "" && strings.EqualFold(s.User, m.UserSID) && !s.SystemComponent && rule.Matches(s.Name, s.Publisher) {
				it.Installed = s.Version
			}
		}
	}
	pk := tpinstall.ForUserInstall(rule, approved, m.Arch)
	switch {
	case it.Installed == "" && !o.CanInstall:
		return false
	case it.Installed != "" && rule.NoVersion():
		it.Action = ActionInstalled
	case it.Installed != "" && !o.CanUpdate:
		it.Action = ActionInstalled
	case !m.CanUserInstall:
		it.Action, it.Reason = ActionBlocked, "o patchd desta máquina ainda não instala no seu perfil: aguarde a atualização do agente"
	case pk == nil:
		it.Action, it.Reason = ActionBlocked, noInstallerReason(rule.ID, approved)
	case it.Installed == "":
		it.Action, it.Target = ActionInstall, pk.Version
	case newerVersion(pk.Version, it.Installed):
		it.Action, it.Target = ActionUpdate, pk.Version
	default:
		it.Action = ActionCurrent
	}
	return true
}

// noPackageReason: por que a atualização não sai. Com versão aprovada, o que falta é o
// instalador do tipo desta instalação (a instalada pelo .exe não é atualizada pelo MSI).
func noPackageReason(app string, approved []store.ThirdPartyPackage, d tpinstall.Decision) string {
	if noInstallerReason(app, approved) == "nenhuma versão aprovada para esta máquina" || len(d.Entries) == 0 {
		return "nenhuma versão aprovada para esta instalação"
	}
	var newest string
	for _, p := range approved {
		if p.AppID == app && (newest == "" || newerVersion(p.Version, newest)) {
			newest = p.Version
		}
	}
	return fmt.Sprintf("a versão aprovada (%s) ainda não tem, no servidor, o instalador do tipo desta instalação (%s): fale com a TI",
		newest, tpinstall.KindLabel(d.Entries[0].Kind))
}

// noInstallerReason: por que a instalação nova não sai. Com versão aprovada, o que falta é o
// instalador do tipo da regra (ou da arquitetura da máquina) no servidor, e não a aprovação.
func noInstallerReason(app string, approved []store.ThirdPartyPackage) string {
	var newest string
	for _, p := range approved {
		if p.AppID == app && (newest == "" || newerVersion(p.Version, newest)) {
			newest = p.Version
		}
	}
	if newest == "" {
		return "nenhuma versão aprovada para esta máquina"
	}
	return "a versão aprovada (" + newest + ") ainda não tem o instalador para esta máquina no servidor: fale com a TI"
}

// newerVersion: x é mais nova que y (thirdparty.CompareVersions: a legível por número, acima da
// ilegível; sem entender nenhuma, pelo texto).
func newerVersion(x, y string) bool { return thirdparty.CompareVersions(x, y) > 0 }

// allowed: oferta sem grupo vale para qualquer usuário; com grupos, basta um.
func allowed(o store.SelfServiceOffer, member func(string) bool) bool {
	if len(o.Groups) == 0 {
		return true
	}
	return slices.ContainsFunc(o.Groups, member)
}

// ListMember: o teste de grupo da prévia, pela lista digitada (sem diferenciar maiúsculas).
func ListMember(groups []string) func(string) bool {
	return func(g string) bool {
		return slices.ContainsFunc(groups, func(x string) bool { return strings.EqualFold(strings.TrimSpace(x), g) })
	}
}
