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
	Names   []string // cada atualização uma vez: "KB5127648", "curl 8.5.0-2ubuntu10.6", "google-chrome 142.0"
}

// Ahead separa, das aprovações, o que a campanha levaria e já vai sozinho.
func Ahead(c campaign.Campaign, patches []store.PatchApproval, apps []store.ThirdPartyApproval) (l Lead) {
	add := func(name string) {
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
			_, name := fix(a.Item, a.FixedIn)
			add(name)
		}
	}
	base := func(app string) string { app, _ = tpinstall.MacOnly(app); return app }
	newest := map[string]string{} // de um programa com várias versões, vai a mais nova
	for _, a := range apps {
		takes := c.Type == campaign.TypeThirdPartyAll ||
			c.Type == jobs.TypeThirdParty && base(a.AppID) == base(c.App) && thirdparty.CompareVersions(a.Version, c.Version) >= 0
		if !takes || a.DeliverSince == nil {
			continue
		}
		l.Apps = append(l.Apps, a)
		if v, ok := newest[a.AppID]; !ok || thirdparty.CompareVersions(a.Version, v) > 0 {
			newest[a.AppID] = a.Version
		}
	}
	for app, version := range newest {
		name, mac := tpinstall.MacOnly(app)
		if name += " " + version; mac {
			name += " (Macs)"
		}
		add(name)
	}
	slices.Sort(l.Names)
	return l
}
