package inventory

import (
	"context"
	"errors"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/linuxapps"
	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/sensor"
)

func escreve(t *testing.T, path, texto string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(texto), 0o644); err != nil {
		t.Fatal(err)
	}
}

// O inventário do Ubuntu com tudo: os pacotes (com o nome no menu e a data), o Snap e o Flatpak, o do computador e o da pessoa.
func TestLinuxSoftwareComSnapEFlatpak(t *testing.T) {
	base := t.TempDir()
	menu, info, home := filepath.Join(base, "menu"), filepath.Join(base, "info"), filepath.Join(base, "home/ana")
	escreve(t, filepath.Join(menu, "xterm.desktop"), "[Desktop Entry]\nType=Application\nName=XTerm\nName[pt_BR]=Terminal antigo\n")
	escreve(t, filepath.Join(info, "xterm.list"), "/usr/bin/xterm\n")
	escreve(t, filepath.Join(info, "libx11-6:amd64.list"), "/x\n")
	dia := time.Date(2026, 11, 3, 12, 0, 0, 0, time.UTC)
	for _, f := range []string{"xterm.list", "libx11-6:amd64.list"} {
		if err := os.Chtimes(filepath.Join(info, f), dia, dia); err != nil {
			t.Fatal(err)
		}
	}
	escreve(t, filepath.Join(home, ".local/share/flatpak/app/org.exemplo.Dela/current/active/files/share/metainfo/org.exemplo.Dela.metainfo.xml"),
		`<component><name>Dela</name><releases><release version="3.2"/></releases></component>`)
	flatpak := filepath.Join(base, "flatpak")
	escreve(t, flatpak, "")
	sock, err := os.MkdirTemp("", "snapd")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(sock) })
	l, err := net.Listen("unix", filepath.Join(sock, "s"))
	if err != nil {
		t.Fatal(err)
	}
	resposta := `{"type":"sync","result":[
		{"name":"firefox","title":"Firefox","version":"147.0-1","type":"app","status":"active","install-date":"2026-12-20T23:30:00-03:00","publisher":{"display-name":"Mozilla"},"apps":[{"name":"firefox"}]},
		{"name":"core24","title":"Core 24","version":"20261106","type":"base","status":"active","publisher":{"display-name":"Canonical"}}]}`
	srv := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte(resposta)) })}
	go func() { _ = srv.Serve(l) }()
	t.Cleanup(func() { _ = srv.Close() })

	run := runnerFalso{
		dpkgQueryPath + " -W --showformat=" + dpkgFormat: {saida: "ii \txterm\t390-1\tamd64\txterm\t390-1\nii \tlibx11-6\t2:1.8\tamd64\tlibx11\t2:1.8\n"},
		"/usr/bin/dpkg-query -S " + menu + "/*.desktop":  {saida: "xterm: " + filepath.Join(menu, "xterm.desktop") + "\n"},
		linuxapps.FlatpakPath + " list --system --app --columns=application,name,version,branch,arch,origin": {
			saida: "org.gnome.Calculator\tCalculator\t51.1\tstable\tx86_64\tflathub\n"},
	}
	c := coletorLinuxFalso("ID=ubuntu\nID_LIKE=debian\n", run)
	c.stores = &stores{Stores: linuxapps.Stores{Run: run, Snapd: linuxapps.Snapd{Socket: filepath.Join(sock, "s")}, Flatpak: flatpak, Menu: filepath.Join(base, "nada")},
		menu: menu, info: info, homes: func() ([]sensor.Profile, error) { return []sensor.Profile{{User: "ana", Home: home}}, nil }}
	list, err := c.Software(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	by := map[string]Software{}
	for _, s := range list {
		by[s.Name] = s
	}
	quer := map[string]Software{
		"xterm": {Name: "xterm", Title: "Terminal antigo", Version: "390-1", InstallDate: "2026-11-03", Scope: "machine", Arch: "amd64", SourcePackage: "xterm",
			SourcePackageVersion: "390-1", Source: protocol.SourceDpkg},
		"libx11-6": {Name: "libx11-6", Version: "2:1.8", InstallDate: "2026-11-03", Scope: "machine", Arch: "amd64", SourcePackage: "libx11", SourcePackageVersion: "2:1.8",
			Source: protocol.SourceDpkg},
		"firefox": {Name: "firefox", Title: "Firefox", Version: "147.0-1", Publisher: "Mozilla", InstallDate: "2026-12-21", Scope: "machine", Uninstall: protocol.UninstallSnap,
			Source: "snap:firefox"},
		"core24": {Name: "core24", Version: "20261106", Publisher: "Canonical", Scope: "machine", SystemComponent: true, Source: "snap:core24"},
		"Calculator": {Name: "Calculator", Title: "Calculator", Version: "51.1", Publisher: "flathub", Scope: "machine", Arch: "x86_64", Uninstall: protocol.UninstallFlatpak,
			Source: "flatpak:org.gnome.Calculator"},
		"Dela": {Name: "Dela", Title: "Dela", Version: "3.2", Scope: "user", User: "ana", Source: "flatpak:org.exemplo.Dela"},
	}
	if len(list) != len(quer) {
		t.Errorf("%d entradas: %+v", len(list), list)
	}
	for n, q := range quer {
		if by[n] != q {
			t.Errorf("%s:\n %+v\n queria\n %+v", n, by[n], q)
		}
	}

	// Uma loja que falha não esconde os pacotes nem a outra.
	resposta = `{"type":"error","result":{"message":"access denied"}}`
	delete(run, linuxapps.FlatpakPath+" list --system --app --columns=application,name,version,branch,arch,origin")
	list, err = c.Software(context.Background())
	if len(list) != 3 || err == nil || !strings.Contains(err.Error(), "access denied") || !strings.Contains(err.Error(), "flatpak") {
		t.Errorf("com as lojas quebradas: %d entradas, %v", len(list), err)
	}
	// Num computador sem nenhuma das duas, nada disso roda.
	c.stores.Snapd.Socket, c.stores.Flatpak = filepath.Join(base, "nao-ha"), filepath.Join(base, "nao-ha")
	c.stores.homes = func() ([]sensor.Profile, error) { return nil, errors.New("não devia perguntar") }
	if list, err = c.Software(context.Background()); err != nil || len(list) != 2 {
		t.Errorf("sem as lojas: %d entradas, %v", len(list), err)
	}
}
