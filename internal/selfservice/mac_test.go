package selfservice

import (
	"testing"

	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/store"
	"github.com/tasantiago/patchd/internal/thirdparty"
)

// A loja do Mac: só programas com o Installomator no manifesto do macOS e oferecidos; a
// versão é a aprovada mais nova; o grupo da oferta vale como no Windows.
func TestLojaDoMac(t *testing.T) {
	m, err := thirdparty.Default()
	if err != nil {
		t.Fatal(err)
	}
	sw := []protocol.Software{{Name: "Google Chrome", Version: "154.0.8037.93", Scope: "machine"}, {Name: "Firefox", Version: "157.0.1", Scope: "machine"}}
	offers := []store.SelfServiceOffer{
		{AppID: "google-chrome", CanUpdate: true},
		{AppID: "mozilla-firefox", CanUpdate: true, CanInstall: true},
		{AppID: "vscode", CanInstall: true, Groups: []string{"GG-Dev"}},
		{AppID: "7zip", CanInstall: true}, // sem regra do macOS: fora
	}
	approvals := []store.ThirdPartyApproval{{AppID: "google-chrome", Version: "154.0.8037.93"}, {AppID: "google-chrome", Version: "155.0.8059.40"},
		{AppID: "mozilla-firefox", Version: "157.0.1"}, {AppID: "vscode", Version: "1.107.0"}}
	nobody := func(string) bool { return false }
	items := MacCatalog(offers, nobody, sw, m, approvals)
	got := map[string]Item{}
	for _, it := range items {
		got[it.AppID] = it
	}
	if len(items) != 2 {
		t.Fatalf("itens: %+v", items)
	}
	if c := got["google-chrome"]; c.Action != ActionUpdate || c.Target != "155.0.8059.40" || c.Installed == "" || !c.Mac {
		t.Errorf("chrome: %+v", c)
	}
	if f := got["mozilla-firefox"]; f.Action != ActionCurrent {
		t.Errorf("firefox: %+v", f)
	}
	// No grupo: o VS Code aparece para instalar.
	dev := func(g string) bool { return g == "GG-Dev" }
	items = MacCatalog(offers, dev, sw, m, approvals)
	i := -1
	for k, it := range items {
		if it.AppID == "vscode" {
			i = k
		}
	}
	if i < 0 || items[i].Action != ActionInstall || items[i].Target != "1.107.0" {
		t.Fatalf("vscode no grupo: %+v", items)
	}
	// Sem versão aprovada: bloqueado, com o motivo.
	items = MacCatalog(offers, dev, sw, m, approvals[:3])
	for _, it := range items {
		if it.AppID == "vscode" && (it.Action != ActionBlocked || it.Reason != "nenhuma versão aprovada para esta máquina") {
			t.Errorf("vscode sem aprovação: %+v", it)
		}
	}
	// A oferta só de atualizar, com o programa instalado: aparece como instalado.
	items = MacCatalog([]store.SelfServiceOffer{{AppID: "google-chrome", CanInstall: true}}, nobody, sw, m, approvals)
	if len(items) != 1 || items[0].Action != ActionInstalled {
		t.Errorf("só instalar, já instalado: %+v", items)
	}
}
