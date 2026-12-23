package tpinstall

import (
	"cmp"
	"fmt"
	"slices"
	"strings"

	"github.com/tasantiago/patchd/internal/jobs"
	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/store"
	"github.com/tasantiago/patchd/internal/thirdparty"
	"github.com/tasantiago/patchd/internal/version"
)

// Programas de terceiros no macOS, pelo Installomator: a regra tem install.installomator (o
// rótulo), o servidor guarda o script (internal/installomator) e o job thirdparty leva o
// script e o rótulo. O Installomator instala a versão mais nova do fabricante; o job leva a
// versão aprovada como a mínima que o servidor confere no inventário de depois.

// macSuffix marca a aprovação que vale só para os Macs, como em thirdparty.App.Key. O fabricante não usa o mesmo número nos dois
// sistemas: gravada como a do Windows, a versão do Mac tiraria os Windows das campanhas, ou aprovaria neles um instalador que
// ninguém olhou.
const macSuffix = "/macos"

// MacApproval: sob que programa se grava a aprovação só dos Macs.
func MacApproval(app string) string { return app + macSuffix }

// MacOnly: "google-chrome/macos" → "google-chrome", true.
func MacOnly(app string) (string, bool) { return strings.CutSuffix(app, macSuffix) }

// MacTargets: a versão a alcançar em cada programa dos Macs. É a aprovada mais nova, só para os Macs ou para o programa todo (a do
// Windows vale para os dois), e nunca passa da que o fabricante publicou para o Mac: com um número maior só no Windows, o Mac que
// acabou de receber a mais nova contaria como falha.
func MacTargets(approvals []store.ThirdPartyApproval, refs []thirdparty.Ref) map[string]string {
	out := map[string]string{}
	for _, a := range approvals {
		app, _ := MacOnly(a.AppID)
		// thirdparty.CompareVersions: uma ordem (a primeira versão ilegível não fica presa).
		if cur, ok := out[app]; !ok || thirdparty.CompareVersions(a.Version, cur) > 0 {
			out[app] = a.Version
		}
	}
	for _, r := range refs {
		v, ok := thirdparty.Normalize(out[r.App])
		if ref, readable := thirdparty.Normalize(r.Version); r.OS == "macos" && ok && readable && version.CompareDigits(v, ref) > 0 {
			out[r.App] = r.Version
		}
	}
	return out
}

// MacScript: o Installomator do cache do servidor, já conferido.
type MacScript struct {
	SHA256 string
	Size   int64
}

// PlanMac decide os programas com install.installomator encontrados no inventário de um Mac.
// target devolve a versão a alcançar de cada programa (a aprovada); vazia: nenhuma.
func PlanMac(sw []protocol.Software, m thirdparty.Manifest, target func(app string) string) []Decision {
	return decideMacs(groupFor("macos", sw, m), target)
}

// PlanMacItems decide pelos programas que a avaliação do parque já reconheceu, sem comparar nomes de novo: o item não traz o nome do
// arquivo, e é por ele que alguns se reconhecem (thirdparty.App.MatchesSoftware).
func PlanMacItems(items []protocol.ThirdPartyItem, m thirdparty.Manifest, target func(app string) string) []Decision {
	rules := m.For("macos")
	by := map[string]*Decision{}
	var groups []*Decision
	for _, it := range items {
		i := slices.IndexFunc(rules, func(a thirdparty.App) bool { return a.ID == it.AppID && a.Install != nil })
		if i < 0 {
			continue
		}
		d := by[it.AppID]
		if d == nil {
			d = &Decision{App: rules[i]}
			by[it.AppID] = d
			groups = append(groups, d)
		}
		e := Entry{Software: protocol.Software{Name: it.Name, Version: it.Installed, Scope: it.Scope}, Kind: KindApp}
		e.Installed, _ = d.App.InstalledVersion(it.Name, it.Installed)
		if it.Scope == "user" {
			d.User = append(d.User, e)
		} else {
			d.Entries = append(d.Entries, e)
		}
	}
	return decideMacs(groups, target)
}

func decideMacs(groups []*Decision, target func(app string) string) []Decision {
	out := make([]Decision, 0, len(groups))
	for _, d := range groups {
		decideMac(d, target(d.App.ID))
		out = append(out, *d)
	}
	slices.SortStableFunc(out, func(a, b Decision) int {
		return cmp.Or(cmp.Compare(slices.Index(States, a.State), slices.Index(States, b.State)), strings.Compare(a.App.Name, b.App.Name))
	})
	return out
}

func decideMac(d *Decision, target string) {
	label := d.App.Install.Installomator
	switch {
	case len(d.Entries) == 0:
		d.State = StateUserOnly
		d.Reason = fmt.Sprintf("%d instalação(ões) na pasta do usuário: o Installomator atualiza a de /Applications", len(d.User))
		return
	case len(d.Entries) > 1:
		var parts []string
		for _, e := range d.Entries {
			parts = append(parts, cmp.Or(e.Software.Version, "?"))
		}
		d.State = StateDuplicate
		d.Reason = fmt.Sprintf("%d cópias do programa (%s): deixe uma", len(d.Entries), strings.Join(parts, ", "))
		return
	}
	e := d.Entries[0]
	d.Installed = e.Installed
	if e.Installed == "" {
		d.State = StateBadVersion
		d.Reason = fmt.Sprintf("versão instalada %q não se compara", e.Software.Version)
		return
	}
	t, ok := thirdparty.Normalize(target)
	if !ok {
		d.State = StateNoPackage
		d.Reason = "nenhuma versão aprovada: aprove em Computadores › Macs › Programas (o Installomator instala a mais nova do fabricante)"
		return
	}
	d.Target = target
	if c, err := version.CompareDotted(e.Installed, t); err == nil && c >= 0 {
		d.State = StateCurrent
		d.Reason = fmt.Sprintf("%s instalado; a aprovada é %s", e.Installed, target)
		return
	}
	d.State = StateUpdate
	d.Reason = fmt.Sprintf("%s → %s ou mais nova · Installomator (%s)", e.Installed, target, label)
}

// MacJobParams monta o job thirdparty do Mac a partir de uma decisão ATUALIZAR.
func MacJobParams(d Decision, s MacScript) (jobs.ThirdPartyParams, error) {
	if d.State != StateUpdate || d.Target == "" || d.App.Install == nil || d.App.Install.Installomator == "" {
		return jobs.ThirdPartyParams{}, fmt.Errorf("a decisão não é ATUALIZAR pelo Installomator")
	}
	p := jobs.ThirdPartyParams{App: d.App.ID, Version: d.Target, SHA256: s.SHA256, Size: s.Size,
		Installer: jobs.InstallerInstallomator, Args: []string{d.App.Install.Installomator}}
	return p, p.Validate()
}
