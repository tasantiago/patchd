package jobs

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/tasantiago/patchd/internal/protocol"
)

func TestParametrosDaInstalacaoNoLinux(t *testing.T) {
	p := InstallParams{App: "vlc", Name: "VLC", LinuxPackages: LinuxPackages{Apt: []string{"vlc", "vlc-l10n|vlc-data"}, Dnf: []string{"vlc"}, Snap: "vlc", Flatpak: "org.videolan.VLC"}}
	raw, err := json.Marshal(p)
	if err != nil {
		t.Fatal(err)
	}
	if string(raw) != `{"app":"vlc","name":"VLC","apt":["vlc","vlc-l10n|vlc-data"],"dnf":["vlc"],"snap":"vlc","flatpak":"org.videolan.VLC"}` {
		t.Errorf("o job no papel: %s", raw)
	}
	if lido, err := ParseInstallParams(raw); err != nil || lido.App != "vlc" || len(lido.Apt) != 2 {
		t.Errorf("%+v %v", lido, err)
	}
	for nome, muda := range map[string]string{
		"campo desconhecido": `{"name":"X","apt":["x"],"comando":"rm"}`,
		"sem nome":           `{"apt":["x"]}`,
		"nada":               `{"name":"X"}`,
		"opção no apt":       `{"name":"X","apt":["-y"]}`,
		"opção no dnf":       `{"name":"X","dnf":["--allowerasing"]}`,
		"arquivo":            `{"name":"X","apt":["/tmp/x.deb"]}`,
		"endereço":           `{"name":"X","dnf":["https://exemplo.local/x.rpm"]}`,
		"alternativa vazia":  `{"name":"X","apt":["x|"]}`,
		"repetido":           `{"name":"X","apt":["x","x"]}`,
		"snap com opção":     `{"name":"X","snap":"x --devmode"}`,
		"flatpak com ramo":   `{"name":"X","flatpak":"org.a.b//beta"}`,
		"clássico sem snap":  `{"name":"X","apt":["x"],"classic":true}`,
		"programa estranho":  `{"app":"../x","name":"X","apt":["x"]}`,
		"nome com controle":  `{"name":"X\u0007","apt":["x"]}`,
		"pacotes demais":     `{"name":"X","apt":[` + strings.TrimSuffix(strings.Repeat(`"a",`, 1), ",") + `,"b","c","d","e","f","g","h","i","j","k","l","m","n","o","p","q"]}`,
	} {
		if _, err := ParseInstallParams([]byte(muda)); err == nil {
			t.Errorf("%s: devia ser recusado", nome)
		}
	}
	if !KnownType(TypeInstall) {
		t.Error("o tipo existe")
	}
}

func TestInstaladoPorInteiro(t *testing.T) {
	l := LinuxPackages{Apt: []string{"firefox|firefox-esr", "firefox-l10n"}, Dnf: []string{"firefox"}, Snap: "firefox", Flatpak: "org.mozilla.firefox"}
	dpkg := func(nomes ...string) (out []protocol.Software) {
		for _, n := range nomes {
			out = append(out, protocol.Software{Name: n, Scope: "machine", Source: protocol.SourceDpkg})
		}
		return out
	}
	for nome, c := range map[string]struct {
		sw   []protocol.Software
		quer bool
	}{
		"os dois":         {dpkg("bash", "firefox-esr", "firefox-l10n"), true},
		"sem o idioma":    {dpkg("bash", "firefox"), false},
		"pelo Snap":       {append(dpkg("bash"), protocol.Software{Name: "firefox", Scope: "machine", Source: "snap:firefox"}), true},
		"só de uma conta": {append(dpkg("bash"), protocol.Software{Name: "Firefox", Scope: "user", Source: "flatpak:org.mozilla.firefox"}), false},
		"pelo dnf":        {[]protocol.Software{{Name: "firefox", Scope: "machine", Source: protocol.SourceRPM}}, true},
		"sem inventário":  {nil, false},
	} {
		if got := l.Complete(c.sw); got != c.quer {
			t.Errorf("%s: %v", nome, got)
		}
	}
}

// A loja aparece pelos programas dela ou, sem nenhum ainda, pelo pacote que a traz.
func TestOrigensDoLinux(t *testing.T) {
	dpkg := func(n string) protocol.Software { return protocol.Software{Name: n, Source: protocol.SourceDpkg} }
	bitwarden := LinuxPackages{Snap: "bitwarden", Flatpak: "com.bitwarden.desktop"}
	vlc := LinuxPackages{Apt: []string{"vlc"}, Flatpak: "org.videolan.VLC"}
	for nome, c := range map[string]struct {
		sw           []protocol.Software
		quer         LinuxSources
		daVLC, daBit bool
	}{
		"nada":                           {},
		"Debian sem loja":                {[]protocol.Software{dpkg("bash")}, LinuxSources{Manager: "dpkg"}, true, false},
		"Ubuntu":                         {[]protocol.Software{dpkg("bash"), dpkg("snapd")}, LinuxSources{Manager: "dpkg", Snap: true}, true, true},
		"Fedora, o Flatpak vazio":        {[]protocol.Software{{Name: "flatpak", Source: protocol.SourceRPM}}, LinuxSources{Manager: "rpm", Flatpak: true}, true, true},
		"só o programa da loja":          {[]protocol.Software{{Name: "Notes", Source: "flatpak:org.exemplo.Notas"}}, LinuxSources{Flatpak: true}, true, true},
		"um programa do Windows de nome": {[]protocol.Software{{Name: "flatpak", Source: `HKLM\X`}}, LinuxSources{}, false, false},
	} {
		o := SourcesOf(c.sw)
		if o != c.quer || vlc.From(o) != c.daVLC || bitwarden.From(o) != c.daBit {
			t.Errorf("%s: %+v, VLC %v, Bitwarden %v", nome, o, vlc.From(o), bitwarden.From(o))
		}
	}
}
