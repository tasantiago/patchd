package api

import (
	"context"
	"net/http"
	"slices"
	"strings"

	"github.com/tasantiago/patchd/internal/campaign"
	"github.com/tasantiago/patchd/internal/jobs"
	"github.com/tasantiago/patchd/internal/store"
	"github.com/tasantiago/patchd/internal/tpinstall"
)

// Campanha de terceiros pelo painel (Aula 14.8): o formulário de Campanhas ganha o tipo
// "instalar programa de terceiros", com as versões aprovadas e guardadas; a página do
// programa leva para ele já preenchido; a conferência mostra, etapa a etapa, o que cada um
// receberia agora. A criação passa pela mesma conferência da linha de comando
// (Campaigner.Ready), e o motor confere de novo a cada etapa.

// campaigner: o planejador das campanhas de terceiros com o banco e a pasta deste servidor.
// Sem as regras, Ready responde o motivo (nada é criado).
func (a *api) campaigner() campaign.ThirdPartyPlanner {
	if a.tpManifest == nil {
		return noRules{}
	}
	return tpinstall.Campaigner{Store: a.store, Manifest: a.tpManifest.Get(), Dir: a.packagesDir(), Installomator: a.installomator,
		Regularize: func() bool { return Regularize(a.params) }}
}

type noRules struct{}

func (noRules) Ready(context.Context, string, string) (string, error) {
	return "o servidor está sem as regras de terceiros", nil
}

func (noRules) Job(context.Context, string, string, string) (*jobs.ThirdPartyParams, string, error) {
	return nil, "servidor sem as regras de terceiros", nil
}

// programChoices preenche as versões que podem virar campanha: aprovadas, com instalador
// guardado e regra com install, e as aprovadas só para os Macs. A escolhida (f.Program) fica
// marcada.
func (a *api) programChoices(r *http.Request, f *campaignForm) error {
	f.TPOn = a.tpManifest != nil
	if !f.TPOn {
		return nil
	}
	f.LinuxApps = nil
	for _, r := range a.linuxApps() {
		f.LinuxApps = append(f.LinuxApps, programOption{Value: r.ID, Label: r.Name, Selected: r.ID == f.Linux})
	}
	approvals, err := a.store.ThirdPartyApprovals(r.Context())
	if err != nil {
		return err
	}
	pkgs, err := a.store.ThirdPartyPackages(r.Context())
	if err != nil {
		return err
	}
	f.Programs = nil
	macs := a.macRules()
	for _, ap := range approvals {
		app, _ := tpinstall.MacOnly(ap.AppID)
		rule, label := a.installRule(ap.AppID), ""
		switch {
		case rule == nil && macs[app].ID != "":
			label = macs[app].Name + " " + ap.Version + " (só nos Macs)"
		case rule == nil || !slices.ContainsFunc(pkgs, func(p store.ThirdPartyPackage) bool { return p.AppID == ap.AppID && p.Version == ap.Version }):
			continue
		default:
			label = rule.Name + " " + ap.Version
		}
		v := ap.AppID + " " + ap.Version
		f.Programs = append(f.Programs, programOption{Value: v, Label: label, Selected: v == f.Program})
	}
	slices.SortFunc(f.Programs, func(x, y programOption) int { return strings.Compare(x.Label, y.Label) })
	return nil
}

// thirdPartyPreview: por etapa, o que a campanha faria agora ("1 job(s); fora: 1 sem
// inventário do Windows"). groups: as máquinas de cada etapa.
func (a *api) thirdPartyPreview(r *http.Request, c campaign.Campaign, groups map[int][]string) (map[int]string, error) {
	tp := a.campaigner()
	out := map[int]string{}
	for idx, ids := range groups {
		created, skipped := 0, map[string]int{}
		for _, id := range ids {
			p, skip, err := tp.Job(r.Context(), id, c.App, c.Version)
			if err != nil {
				return nil, err
			}
			if p == nil {
				skipped[skip]++
				continue
			}
			created++
		}
		out[idx] = strings.TrimPrefix(campaign.StageNote("", created, skipped), ": ")
	}
	return out, nil
}
