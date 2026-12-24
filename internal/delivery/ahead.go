package delivery

import (
	"slices"

	"github.com/tasantiago/patchd/internal/campaign"
	"github.com/tasantiago/patchd/internal/jobs"
	"github.com/tasantiago/patchd/internal/store"
	"github.com/tasantiago/patchd/internal/thirdparty"
	"github.com/tasantiago/patchd/internal/tpinstall"
)

// Lead é o que uma campanha levaria e já vai sozinho: quem precisa recebe sem esperar a campanha, nem o piloto dela.
type Lead struct {
	Patches []store.PatchApproval
	Apps    []store.ThirdPartyApproval
	Names   []string // cada atualização uma vez: "KB5127648", "curl 8.5.0-2ubuntu10.6", "google-chrome 142.0 (parou sozinha)"
}

// Ahead separa, das aprovações, o que a campanha levaria e já vai sozinho.
func Ahead(c campaign.Campaign, patches []store.PatchApproval, apps []store.ThirdPartyApproval) (l Lead) {
	add := func(name string, stop *store.DeliveryStop) {
		if stop != nil {
			name += " (parou sozinha)" // ainda volta, se alguém retomar
		}
		if !slices.Contains(l.Names, name) {
			l.Names = append(l.Names, name)
		}
	}
	for _, a := range patches {
		var takes bool
		switch c.Type {
		case campaign.TypeOSAll:
			takes = true
		case jobs.TypeUpdate:
			takes = slices.Contains(c.Sources, a.Item)
		case jobs.TypeWinUpdate:
			takes = TypeOf(a.Item, a.FixedIn) == jobs.TypeWinUpdate && Covers(a.Item, a.FixedIn, c.Sources)
		}
		if takes && a.DeliverSince != nil && a.FixedIn != "" {
			l.Patches = append(l.Patches, a)
			add(FixName(a.Item, a.FixedIn), a.Stop)
		}
	}
	base := func(app string) string { app, _ = tpinstall.MacOnly(app); return app }
	newest := map[string]store.ThirdPartyApproval{} // de um programa com várias versões, vai a mais nova
	for _, a := range apps {
		takes := c.Type == campaign.TypeThirdPartyAll ||
			c.Type == jobs.TypeThirdParty && base(a.AppID) == base(c.App) && thirdparty.CompareVersions(a.Version, c.Version) >= 0
		if !takes || a.DeliverSince == nil {
			continue
		}
		l.Apps = append(l.Apps, a)
		if n, ok := newest[a.AppID]; !ok || thirdparty.CompareVersions(a.Version, n.Version) > 0 {
			newest[a.AppID] = a
		}
	}
	for _, a := range newest {
		add(AppName(a.AppID, a.Version), a.Stop)
	}
	slices.Sort(l.Names)
	return l
}

// AppName: um programa numa versão, "google-chrome 142.0"; a aprovada só para os Macs diz isso.
func AppName(app, version string) string {
	name, mac := tpinstall.MacOnly(app)
	if name += " " + version; mac {
		name += " (Macs)"
	}
	return name
}
