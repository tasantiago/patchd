package delivery

import (
	"strings"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/campaign"
	"github.com/tasantiago/patchd/internal/jobs"
	"github.com/tasantiago/patchd/internal/store"
)

// O que uma campanha levaria e já vai sozinho: só o aprovado com a entrega ligada, e só o que é dela.
func TestOQueACampanhaNaoSegura(t *testing.T) {
	desde := time.Date(2026, 12, 24, 12, 0, 0, 0, time.UTC)
	correcao := func(item, fix string, vai bool) store.PatchApproval {
		a := store.PatchApproval{Item: item, FixedIn: fix}
		if vai {
			a.DeliverSince = &desde
		}
		return a
	}
	programa := func(app, versao string, vai bool) store.ThirdPartyApproval {
		a := store.ThirdPartyApproval{AppID: app, Version: versao}
		if vai {
			a.DeliverSince = &desde
		}
		return a
	}
	patches := []store.PatchApproval{
		correcao("CVE-2026-1", "10.0.26200.7462 (KB5127648)", true), correcao("CVE-2026-2", "10.0.26200.7462 (KB5127648)", true),
		correcao("CVE-2026-3", "10.0.26200.7500 (KB5130001)", false), correcao("CVE-2026-4", "26.2", true),
		correcao("curl", "8.5.0-2ubuntu10.7", true), correcao("bash", "5.2-3", false), correcao("openssl", "", true),
		correcao("CVE-2026-5", "27", true), // do macOS: os mesmos dígitos estão no número do KB, e nem por isso é dele
	}
	apps := []store.ThirdPartyApproval{
		programa("google-chrome", "141.0", true), programa("google-chrome", "142.0", true), programa("google-chrome/macos", "142.1", true),
		programa("vlc", "3.0.21", false), programa("7zip", "24.09", true),
	}
	patches[4].Stop, apps[4].Stop = &store.DeliveryStop{Failed: 5, Total: 5}, &store.DeliveryStop{Failed: 5, Total: 5}
	for nome, c := range map[string]struct {
		c             campaign.Campaign
		nomes         string
		patches, apps int
	}{
		"todas do sistema":    {campaign.Campaign{Type: campaign.TypeOSAll}, "KB5127648; curl 8.5.0-2ubuntu10.7 (parou sozinha); macOS 26.2; macOS 27", 5, 0},
		"o KB":                {campaign.Campaign{Type: jobs.TypeWinUpdate, Sources: []string{"KB5127648", "KB5130001"}}, "KB5127648", 2, 0},
		"o KB só aprovado":    {campaign.Campaign{Type: jobs.TypeWinUpdate, Sources: []string{"KB5130001"}}, "", 0, 0},
		"os pacotes":          {campaign.Campaign{Type: jobs.TypeUpdate, Sources: []string{"curl", "bash"}}, "curl 8.5.0-2ubuntu10.7 (parou sozinha)", 1, 0},
		"todos os programas":  {campaign.Campaign{Type: campaign.TypeThirdPartyAll}, "7zip 24.09 (parou sozinha); google-chrome 142.0; google-chrome 142.1 (Macs)", 0, 4},
		"o programa":          {campaign.Campaign{Type: jobs.TypeThirdParty, App: "google-chrome", Version: "142.0"}, "google-chrome 142.0; google-chrome 142.1 (Macs)", 0, 2},
		"o programa dos Macs": {campaign.Campaign{Type: jobs.TypeThirdParty, App: "google-chrome/macos", Version: "142.1"}, "google-chrome 142.1 (Macs)", 0, 1},
		"versão mais nova":    {campaign.Campaign{Type: jobs.TypeThirdParty, App: "7zip", Version: "25.00"}, "", 0, 0}, // a que vai sozinha é outra, anterior
		"só aprovado":         {campaign.Campaign{Type: jobs.TypeThirdParty, App: "vlc", Version: "3.0.21"}, "", 0, 0},
		"reiniciar":           {campaign.Campaign{Type: jobs.TypeReboot}, "", 0, 0},
		"buscar":              {campaign.Campaign{Type: jobs.TypeRescan}, "", 0, 0},
	} {
		l := Ahead(c.c, patches, apps)
		if got := strings.Join(l.Names, "; "); got != c.nomes || len(l.Patches) != c.patches || len(l.Apps) != c.apps {
			t.Errorf("%s: %q, %d correções e %d programas; quero %q, %d e %d", nome, got, len(l.Patches), len(l.Apps), c.nomes, c.patches, c.apps)
		}
	}
}
