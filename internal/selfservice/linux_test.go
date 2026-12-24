package selfservice

import (
	"testing"

	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/store"
	"github.com/tasantiago/patchd/internal/thirdparty"
)

func TestLojaDoLinux(t *testing.T) {
	m, err := thirdparty.Default()
	if err != nil {
		t.Fatal(err)
	}
	ofertas := []store.SelfServiceOffer{{AppID: "vlc", CanInstall: true}, {AppID: "bitwarden", CanInstall: true, NeedsApproval: true}, {AppID: "gimp", CanUpdate: true}, {AppID: "okular", CanUpdate: true},
		{AppID: "wireshark", CanInstall: true, Groups: []string{"GG-Redes"}}, {AppID: "sumatrapdf", CanInstall: true}} // o último não é do Linux
	pacote := func(nome string) protocol.Software {
		return protocol.Software{Name: nome, Version: "1.0", Scope: "machine", Source: protocol.SourceDpkg}
	}
	for nome, c := range map[string]struct {
		sw     []protocol.Software
		grupos []string
		quer   string
	}{
		"sem loja nenhuma":     {[]protocol.Software{pacote("bash")}, nil, "vlc:instalar bitwarden:indisponivel"},
		"com o Snap":           {[]protocol.Software{pacote("snapd")}, nil, "bitwarden:instalar vlc:instalar"},
		"já instalado":         {[]protocol.Software{pacote("vlc"), pacote("gimp")}, nil, "bitwarden:indisponivel gimp:instalado 1.0 vlc:instalado 1.0"},
		"no grupo":             {[]protocol.Software{pacote("snapd"), pacote("vlc")}, []string{`EXEMPLO\GG-Redes`}, "bitwarden:instalar wireshark:instalar vlc:instalado 1.0"},
		"um Flatpak da pessoa": {[]protocol.Software{pacote("bash"), {Name: "VLC", Version: "3", Scope: "user", User: "ana", Source: "flatpak:org.videolan.VLC"}}, nil, "bitwarden:instalar vlc:instalar"},
	} {
		got := ""
		for _, i := range LinuxCatalog(ofertas, TokenMember(c.grupos), c.sw, m) {
			got += " " + i.AppID + ":" + i.Action
			if i.Installed != "" {
				got += " " + i.Installed
			}
			if !i.Linux || (i.AppID == "bitwarden") != i.NeedsApproval || i.Action == ActionBlocked && i.Reason != "não há de onde instalar neste computador" {
				t.Errorf("%s: %+v", nome, i)
			}
		}
		if got = got[min(1, len(got)):]; got != c.quer {
			t.Errorf("%s:\ntem   %s\nquero %s", nome, got, c.quer)
		}
	}
}
