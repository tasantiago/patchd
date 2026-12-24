package thirdparty

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/tasantiago/patchd/internal/jobs"
	"github.com/tasantiago/patchd/internal/protocol"
)

// A lista pronta do Linux: cada programa se instala em pelo menos uma família, e o identificador de um programa que também existe no
// Windows ou no Mac é o mesmo, para uma oferta do autoatendimento valer nos três.
func TestListaDoLinux(t *testing.T) {
	m, err := Default()
	if err != nil {
		t.Fatal(err)
	}
	apps := m.LinuxApps()
	if len(apps) < 40 {
		t.Fatalf("%d programas", len(apps))
	}
	if !slices.IsSortedFunc(apps, func(a, b App) int { return strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)) }) {
		t.Error("fora de ordem")
	}
	others := map[string]string{} // nome → id
	for _, a := range m.Apps {
		if a.OS != "linux" {
			others[strings.ToLower(a.Name)] = a.ID
		}
	}
	for _, a := range apps {
		if id, ok := others[strings.ToLower(a.Name)]; ok && id != a.ID {
			t.Errorf("%s é %s no Linux e %s nos outros", a.Name, a.ID, id)
		}
		if DefaultStoreCategory(a.ID) == protocol.StoreOther {
			t.Errorf("%s sem categoria", a.ID)
		}
	}
	// As regras do Linux não entram na avaliação: a versão é a da distribuição.
	r := Evaluate("ubuntu", []protocol.Software{{Name: "vlc", Version: "3.0", Scope: "machine", Source: protocol.SourceDpkg}}, m, nil)
	if r.Rules != 0 || len(r.Findings) != 0 {
		t.Errorf("avaliação: %+v", r)
	}
}

func TestRegraDoLinux(t *testing.T) {
	boa := App{ID: "vlc", OS: "linux", Name: "VLC", Category: CategoryOSVendor, Install: &Install{Linux: &jobs.LinuxPackages{Apt: []string{"vlc"}}}}
	if _, err := ParseCustom([]App{boa}); err != nil {
		t.Fatal(err)
	}
	for nome, muda := range map[string]func(*App){
		"sem install":        func(a *App) { a.Install = nil },
		"sem linux":          func(a *App) { a.Install = &Install{Winget: "VideoLAN.VLC"} },
		"com winget junto":   func(a *App) { a.Install.Winget = "VideoLAN.VLC" },
		"com match":          func(a *App) { a.Match = "^vlc$" },
		"categoria feed":     func(a *App) { a.Category = CategoryFeed },
		"id com maiúscula":   func(a *App) { a.ID = "VLC" },
		"sem nome":           func(a *App) { a.Name = " " },
		"pacote é uma opção": func(a *App) { a.Install.Linux = &jobs.LinuxPackages{Apt: []string{"--purge"}} },
		"nada a instalar":    func(a *App) { a.Install.Linux = &jobs.LinuxPackages{} },
		"flatpak sem pontos": func(a *App) { a.Install.Linux = &jobs.LinuxPackages{Flatpak: "vlc"} },
		"clássico sem snap":  func(a *App) { a.Install.Linux = &jobs.LinuxPackages{Apt: []string{"vlc"}, Classic: true} },
	} {
		a := boa
		in := *boa.Install
		a.Install = &in
		muda(&a)
		if _, err := ParseCustom([]App{a}); err == nil {
			t.Errorf("%s: devia ser recusado", nome)
		}
	}
	// No Windows e no Mac, o campo não vale.
	raw := `{"version":1,"apps":[{"id":"x","os":"windows","name":"X","category":"ignore","match":"x","install":{"linux":{"apt":["x"]}}}]}`
	if _, err := Parse([]byte(raw)); err == nil {
		t.Error("install.linux no Windows devia ser recusado")
	}
}

func TestIncluirProgramaDoLinux(t *testing.T) {
	a, err := BuildLinux("Sistema Interno", jobs.LinuxPackages{Apt: []string{"sistema-interno"}, Flatpak: "br.exemplo.Sistema"})
	if err != nil || a.Key() != "sistema-interno/linux" || !a.ForLinux() {
		t.Fatalf("%+v %v", a, err)
	}
	raw, _ := json.Marshal(a)
	base, _ := Default()
	m, errs := WithCustom(base, []json.RawMessage{raw, raw})
	if len(errs) != 1 || !m.Has("sistema-interno/linux") || len(m.LinuxApps()) != len(base.LinuxApps())+1 {
		t.Errorf("uma vez só: %v", errs)
	}
	vlc, _ := json.Marshal(App{ID: "vlc", OS: "linux", Name: "VLC", Category: CategoryOSVendor, Install: &Install{Linux: &jobs.LinuxPackages{Apt: []string{"vlc"}}}})
	if _, errs := WithCustom(base, []json.RawMessage{vlc}); len(errs) != 1 {
		t.Error("o que repete a lista pronta fica de fora")
	}
	for _, nome := range []string{"", "  ", "***"} {
		if _, err := BuildLinux(nome, jobs.LinuxPackages{Apt: []string{"x"}}); err == nil {
			t.Errorf("%q devia ser recusado", nome)
		}
	}
}

func TestProgramaDoLinuxInstalado(t *testing.T) {
	a := App{ID: "firefox", OS: "linux", Name: "Firefox", Install: &Install{Linux: &jobs.LinuxPackages{Apt: []string{"firefox|firefox-esr", "firefox-l10n"}, Dnf: []string{"firefox"}, Snap: "firefox",
		Flatpak: "org.mozilla.firefox"}}}
	for nome, c := range map[string]struct {
		s    protocol.Software
		quer bool
	}{
		"alternativa do Debian": {protocol.Software{Name: "firefox-esr", Scope: "machine", Source: protocol.SourceDpkg}, true},
		"o complemento, só":     {protocol.Software{Name: "firefox-l10n", Scope: "machine", Source: protocol.SourceDpkg}, false},
		"snap":                  {protocol.Software{Name: "firefox", Scope: "machine", Source: "snap:firefox"}, true},
		"flatpak":               {protocol.Software{Name: "Firefox", Scope: "machine", Source: "flatpak:org.mozilla.firefox"}, true},
		"só de uma pessoa":      {protocol.Software{Name: "Firefox", Scope: "user", User: "ana", Source: "flatpak:org.mozilla.firefox"}, false},
		"rpm":                   {protocol.Software{Name: "firefox", Scope: "machine", Source: protocol.SourceRPM}, true},
		"rpm com nome do apt":   {protocol.Software{Name: "firefox-esr", Scope: "machine", Source: protocol.SourceRPM}, false},
	} {
		if _, ok := a.InstalledOn([]protocol.Software{{Name: "bash", Scope: "machine", Source: protocol.SourceDpkg}, c.s}); ok != c.quer {
			t.Errorf("%s: %v", nome, ok)
		}
	}
}
