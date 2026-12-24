package tpinstall

import (
	"context"
	"slices"
	"testing"

	"github.com/tasantiago/patchd/internal/jobs"
	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/store"
	"github.com/tasantiago/patchd/internal/thirdparty"
)

// Quem recebe o programa novo do Linux, e por que os outros ficam fora.
func TestQuemRecebeOProgramaDoLinux(t *testing.T) {
	m, err := thirdparty.Default()
	if err != nil {
		t.Fatal(err)
	}
	st, ctx := store.NewMemory(), context.Background()
	c := Campaigner{Store: st, Manifest: m}
	if why := c.LinuxReady("vlc"); why != "" {
		t.Error(why)
	}
	if why := c.LinuxReady("7-zip-que-nao-ha"); why != "o programa 7-zip-que-nao-ha saiu da lista do Linux" {
		t.Error(why)
	}
	pacote := func(nome string) protocol.Software {
		return protocol.Software{Name: nome, Version: "1", Scope: "machine", Source: protocol.SourceDpkg}
	}
	novo := []string{protocol.CapabilityLinuxInstall}
	for nome, x := range map[string]struct {
		app, familia string
		sw           []protocol.Software
		caps         []string
		quer         string
	}{
		"recebe":           {"vlc", "linux", []protocol.Software{pacote("bash")}, novo, ""},
		"já tem":           {"vlc", "linux", []protocol.Software{pacote("vlc")}, novo, "já instalado"},
		"agente anterior":  {"vlc", "linux", []protocol.Software{pacote("bash")}, nil, "agente sem a instalação (atualize o agente)"},
		"Windows":          {"vlc", "windows", nil, novo, "não é Linux"},
		"openSUSE":         {"mozilla-firefox", "linux", []protocol.Software{{Name: "zypper", Publisher: "openSUSE", Scope: "machine", Source: protocol.SourceRPM}}, novo, ""},
		"sem loja":         {"bitwarden", "linux", []protocol.Software{pacote("bash")}, novo, "sem de onde instalar"},
		"com a loja":       {"bitwarden", "linux", []protocol.Software{pacote("snapd")}, novo, ""},
		"saiu da lista":    {"nao-ha", "linux", nil, novo, "o programa saiu da lista do Linux"},
		"sem o inventário": {"vlc", "", nil, novo, "sem inventário"},
	} {
		id := "m-" + nome
		if x.familia != "" {
			if _, err := st.SaveInventory(ctx, id, protocol.InventoryReport{SchemaVersion: 1, Hash: nome, OS: protocol.OSInfo{Family: x.familia}, Software: x.sw}); err != nil {
				t.Fatal(err)
			}
			if err := st.SetMachineCapabilities(ctx, id, x.caps); err != nil {
				t.Fatal(err)
			}
		}
		p, skip, err := c.LinuxJob(ctx, id, x.app)
		if err != nil || skip != x.quer || (p != nil) != (x.quer == "") {
			t.Errorf("%s: %+v %q %v", nome, p, skip, err)
		}
		if p != nil && (p.App != x.app || p.Validate() != nil || p.Zypper != nil || (nome == "openSUSE") != slices.Contains(p.Dnf, "MozillaFirefox")) {
			t.Errorf("%s: %+v", nome, p)
		}
	}
	var _ = jobs.TypeInstall
}
