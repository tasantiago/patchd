package tpinstall

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/tasantiago/patchd/internal/campaign"
	"github.com/tasantiago/patchd/internal/installomator"
	"github.com/tasantiago/patchd/internal/jobs"
	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/store"
	"github.com/tasantiago/patchd/internal/thirdparty"
)

func appMac(nome, versao, escopo string) protocol.Software {
	return protocol.Software{Name: nome, Version: versao, Scope: escopo}
}

// O plano do Mac: a versão aprovada é o alvo; o Installomator atualiza a cópia de
// /Applications; duas cópias, só na pasta do usuário ou sem aprovação ficam fora.
func TestPlanoDoMac(t *testing.T) {
	m, _ := thirdparty.Default()
	alvo := func(app string) string {
		return map[string]string{"google-chrome": "155.0.8059.40", "mozilla-firefox": "157.0.1"}[app]
	}
	casos := []struct {
		sw    []protocol.Software
		state string
	}{
		{[]protocol.Software{appMac("Google Chrome", "154.0.8037.93", "machine")}, StateUpdate},
		{[]protocol.Software{appMac("Google Chrome", "155.0.8059.40", "machine")}, StateCurrent},
		{[]protocol.Software{appMac("Google Chrome", "156.0", "machine")}, StateCurrent},
		{[]protocol.Software{appMac("Google Chrome", "154.0", "user")}, StateUserOnly},
		{[]protocol.Software{appMac("Google Chrome", "154.0", "machine"), appMac("Google Chrome", "153.0", "machine")}, StateDuplicate},
		{[]protocol.Software{appMac("Google Chrome", "Auto", "machine")}, StateBadVersion},
		{[]protocol.Software{appMac("Visual Studio Code", "1.130.0", "machine")}, StateNoPackage}, // sem versão aprovada
	}
	for _, c := range casos {
		ds := PlanMac(c.sw, m, alvo)
		if len(ds) != 1 || ds[0].State != c.state {
			t.Errorf("%+v: %+v", c.sw, ds)
		}
	}
	d := PlanMac([]protocol.Software{appMac("Google Chrome", "154.0.8037.93", "machine")}, m, alvo)[0]
	if d.Target != "155.0.8059.40" || d.TargetVersion() != "155.0.8059.40" || !strings.Contains(d.Reason, "googlechromepkg") {
		t.Errorf("decisão: %+v", d)
	}
	p, err := MacJobParams(d, MacScript{SHA256: strings.Repeat("a", 64), Size: 677099})
	if err != nil || p.Installer != jobs.InstallerInstallomator || len(p.Args) != 1 || p.Args[0] != "googlechromepkg" || p.Version != "155.0.8059.40" {
		t.Errorf("job: %+v %v", p, err)
	}
	// O Windows não vê as regras do Mac, e o Mac não vê as do Windows.
	if ds := Plan([]protocol.Software{appMac("Google Chrome", "154.0", "machine")}, m, nil, "x64"); len(ds) != 0 {
		t.Errorf("plano do Windows com app do Mac: %+v", ds)
	}
	if _, err := MacJobParams(Decision{State: StateCurrent}, MacScript{}); err == nil {
		t.Error("job de decisão em dia")
	}
}

// A campanha nos Macs: o agente tem de anunciar o Installomator, e o script tem de conferir
// no cache; sem instalador do Windows guardado, a versão fica pronta só pelos Macs.
func TestCampanhaNoMac(t *testing.T) {
	ctx := context.Background()
	m, _ := thirdparty.Default()
	st := store.NewMemory()
	dir := t.TempDir()
	conteudo := []byte("#!/bin/zsh\n# Installomator de teste\n")
	h := sha256.Sum256(conteudo)
	script := installomator.Script{Version: "10.10", SHA256: hex.EncodeToString(h[:])}
	c := Campaigner{Store: st, Manifest: m, Dir: dir, Installomator: &script}
	mac := func(id string, sw ...protocol.Software) {
		st.SaveInventory(ctx, id, protocol.InventoryReport{SchemaVersion: 1, Hash: id, OS: protocol.OSInfo{ID: "macos", Arch: "arm64"}, Software: sw})
	}
	mac("mac-velho", appMac("Google Chrome", "154.0.8037.93", "machine"))
	mac("mac-novo", appMac("Google Chrome", "155.0.8059.40", "machine"))
	mac("mac-antigo-agente", appMac("Google Chrome", "154.0.8037.93", "machine"))
	for _, id := range []string{"mac-velho", "mac-novo"} {
		st.SetMachineCapabilities(ctx, id, []string{protocol.CapabilityJobs, protocol.CapabilityInstallomator})
	}
	st.ApproveThirdParty(ctx, store.ThirdPartyApproval{AppID: "google-chrome", Version: "155.0.8059.40", ApprovedBy: "ana"})

	// Sem o script no cache: a versão não fica pronta, e a máquina diz por quê.
	if r, err := c.Ready(ctx, "google-chrome", "155.0.8059.40"); err != nil || !strings.Contains(r, "Installomator 10.10 não está no cache") {
		t.Errorf("sem script: %q %v", r, err)
	}
	if p, skip, _ := c.Job(ctx, "mac-velho", "google-chrome", "155.0.8059.40"); p != nil || !strings.Contains(skip, "não está no cache") {
		t.Errorf("sem script, a máquina: %+v %q", p, skip)
	}
	if err := os.WriteFile(filepath.Join(dir, installomator.FileName(script.SHA256)), conteudo, 0o640); err != nil {
		t.Fatal(err)
	}
	if r, err := c.Ready(ctx, "google-chrome", "155.0.8059.40"); err != nil || r != "" {
		t.Errorf("pronta: %q %v", r, err)
	}
	p, skip, err := c.Job(ctx, "mac-velho", "google-chrome", "155.0.8059.40")
	if err != nil || p == nil || skip != "" || p.Installer != jobs.InstallerInstallomator || p.SHA256 != script.SHA256 ||
		p.Size != int64(len(conteudo)) || p.Args[0] != "googlechromepkg" {
		t.Fatalf("job: %+v %q %v", p, skip, err)
	}
	for id, want := range map[string]string{"mac-novo": "em dia", "mac-antigo-agente": "atualize o agente"} {
		if p, skip, err := c.Job(ctx, id, "google-chrome", "155.0.8059.40"); err != nil || p != nil || !strings.Contains(skip, want) {
			t.Errorf("%s: %+v %q %v; esperava %q", id, p, skip, err, want)
		}
	}
	// Programa sem regra do Installomator no Mac.
	mac("mac-7zip", appMac("7-Zip", "26.02", "machine"))
	st.SetMachineCapabilities(ctx, "mac-7zip", []string{protocol.CapabilityInstallomator})
	if _, skip, _ := c.Job(ctx, "mac-7zip", "7zip", "26.04"); skip != "sem regra do Installomator para o macOS" {
		t.Errorf("sem regra: %q", skip)
	}
	// O script adulterado no cache derruba a versão de novo.
	os.WriteFile(filepath.Join(dir, installomator.FileName(script.SHA256)), []byte("trocado"), 0o640)
	if r, _ := c.Ready(ctx, "google-chrome", "155.0.8059.40"); !strings.Contains(r, "não confere") {
		t.Errorf("adulterado: %q", r)
	}
	// Servidor sem o Installomator configurado.
	if p, skip, _ := (Campaigner{Store: st, Manifest: m, Dir: dir}).Job(ctx, "mac-velho", "google-chrome", "155.0.8059.40"); p != nil ||
		!strings.Contains(skip, "sem o Installomator configurado") {
		t.Errorf("sem configuração: %q", skip)
	}
	// A versão aprovada entra na lista da campanha de todos os programas.
	if l, _ := c.Approved(ctx); len(l) != 1 || l[0].App != "google-chrome" {
		t.Errorf("aprovados: %+v", l)
	}
}

// A conferência do job pelo inventário (RF-08) reconhece o programa pela regra do sistema
// da máquina: no Mac, a do macOS.
func TestEntradasPorSistema(t *testing.T) {
	m, _ := thirdparty.Default()
	sw := []protocol.Software{appMac("Google Chrome", "155.0.8059.40", "machine")}
	mac, _ := Entries("macos", sw, m, "google-chrome")
	if len(mac) != 1 || mac[0].Kind != KindApp || mac[0].Installed != "155.0.8059.40" {
		t.Errorf("macOS: %+v", mac)
	}
	if win, _ := Entries("windows", sw, m, "google-chrome"); len(win) != 0 {
		t.Errorf("a regra do Windows reconheceu o app do Mac: %+v", win) // a do Windows exige o fabricante Google LLC
	}
}

// A versão a alcançar nos Macs: a aprovada mais nova, só deles ou do programa todo, sem passar da que o fabricante publicou para o Mac.
func TestAlvoDosMacs(t *testing.T) {
	ap := func(app, v string) store.ThirdPartyApproval { return store.ThirdPartyApproval{AppID: app, Version: v} }
	ref := func(so, v string) thirdparty.Ref { return thirdparty.Ref{App: "x", OS: so, Version: v} }
	for nome, c := range map[string]struct {
		aprovadas []store.ThirdPartyApproval
		refs      []thirdparty.Ref
		quer      string
	}{
		"nada aprovado":                            {nil, []thirdparty.Ref{ref("macos", "5.0")}, ""},
		"a do Windows vale para os dois":           {[]store.ThirdPartyApproval{ap("x", "1.2")}, nil, "1.2"},
		"só dos Macs":                              {[]store.ThirdPartyApproval{ap(MacApproval("x"), "1.3")}, nil, "1.3"},
		"a mais nova, em qualquer ordem":           {[]store.ThirdPartyApproval{ap("x", "1.9"), ap("x/macos", "1.10"), ap("x", "1.2")}, nil, "1.10"},
		"a do Windows é a mais nova":               {[]store.ThirdPartyApproval{ap("x/macos", "1.3"), ap("x", "1.4")}, nil, "1.4"},
		"não passa da do fabricante no Mac":        {[]store.ThirdPartyApproval{ap("x", "1.4.200")}, []thirdparty.Ref{ref("windows", "1.4.200"), ref("macos", "1.4.113")}, "1.4.113"},
		"a do fabricante é mais nova: a aprovada":  {[]store.ThirdPartyApproval{ap("x", "1.4")}, []thirdparty.Ref{ref("macos", "1.5")}, "1.4"},
		"a do Windows não limita o Mac":            {[]store.ThirdPartyApproval{ap("x/macos", "1.4")}, []thirdparty.Ref{ref("windows", "1.1")}, "1.4"},
		"a do fabricante que não se lê não limita": {[]store.ThirdPartyApproval{ap("x", "1.4")}, []thirdparty.Ref{ref("macos", "nova")}, "1.4"},
	} {
		if got := MacTargets(c.aprovadas, c.refs)["x"]; got != c.quer {
			t.Errorf("%s: %q, e devia ser %q", nome, got, c.quer)
		}
	}
}

// A aprovação só dos Macs numa campanha: leva os Macs, não toca nos Windows, e não vira dois pedidos do mesmo programa.
func TestCampanhaSoDosMacs(t *testing.T) {
	ctx := t.Context()
	m, _ := thirdparty.Default()
	st := store.NewMemory()
	dir := t.TempDir()
	conteudo := []byte("#!/bin/zsh\n# Installomator de teste\n")
	h := sha256.Sum256(conteudo)
	script := installomator.Script{Version: "10.10", SHA256: hex.EncodeToString(h[:])}
	if err := os.WriteFile(filepath.Join(dir, installomator.FileName(script.SHA256)), conteudo, 0o640); err != nil {
		t.Fatal(err)
	}
	c := Campaigner{Store: st, Manifest: m, Dir: dir, Installomator: &script}
	_, _ = st.SaveInventory(ctx, "mac", protocol.InventoryReport{SchemaVersion: 1, Hash: "mac", OS: protocol.OSInfo{ID: "macos", Arch: "arm64"},
		Software: []protocol.Software{appMac("Google Chrome", "158.0", "machine")}})
	st.SetMachineCapabilities(ctx, "mac", []string{protocol.CapabilityInstallomator})
	win := appMac("Google Chrome", "158.0", "machine")
	win.Publisher, win.ProductCode = "Google LLC", "{C1A1}"
	_, _ = st.SaveInventory(ctx, "win", protocol.InventoryReport{SchemaVersion: 1, Hash: "win", OS: protocol.OSInfo{ID: "windows", Arch: "amd64"}, Software: []protocol.Software{win}})
	// O instalador do Windows desta versão está guardado, e ninguém o aprovou.
	_, _ = st.SaveThirdPartyPackage(ctx, store.ThirdPartyPackage{AppID: "google-chrome", Version: "159.0", Type: "wix", Architecture: "x64", SHA256: strings.Repeat("c", 64), Size: 1, Arguments: "/quiet"})

	const soMac = "google-chrome/macos"
	if r, _ := c.Ready(ctx, soMac, "159.0"); !strings.Contains(r, "não está aprovado") {
		t.Errorf("sem aprovação: %q", r)
	}
	_, _ = st.ApproveThirdParty(ctx, store.ThirdPartyApproval{AppID: soMac, Version: "159.0", ApprovedBy: "ana"})
	if r, err := c.Ready(ctx, soMac, "159.0"); r != "" || err != nil {
		t.Errorf("pronta: %q %v", r, err)
	}
	if r, _ := c.Ready(ctx, "google-chrome", "159.0"); !strings.Contains(r, "não está aprovado") {
		t.Errorf("a aprovação dos Macs valeu para o Windows: %q", r)
	}
	p, skip, err := c.Job(ctx, "mac", soMac, "159.0")
	if err != nil || p == nil || p.App != "google-chrome" || p.Version != "159.0" || p.Installer != jobs.InstallerInstallomator {
		t.Fatalf("Mac: %+v %q %v", p, skip, err)
	}
	if p, skip, _ := c.Job(ctx, "win", soMac, "159.0"); p != nil || skip != "sem o programa" {
		t.Errorf("Windows: %+v %q", p, skip)
	}
	if l, _ := c.Approved(ctx); len(l) != 1 || l[0] != (campaign.AppVersion{App: soMac, Version: "159.0"}) {
		t.Errorf("aprovados: %+v", l)
	}
	// Com o Windows também aprovado, as duas aprovações, a do programa primeiro (é a que vale, se estiver pronta): os Macs vão
	// junto, pela versão deles.
	_, _ = st.ApproveThirdParty(ctx, store.ThirdPartyApproval{AppID: "google-chrome", Version: "158.9", ApprovedBy: "ana"})
	if l, _ := c.Approved(ctx); !slices.Equal(l, []campaign.AppVersion{{App: "google-chrome", Version: "158.9"}, {App: soMac, Version: "159.0"}}) {
		t.Errorf("aprovados nos dois: %+v", l)
	}
	if p, _, _ := c.Job(ctx, "mac", "google-chrome", "158.9"); p == nil || p.Version != "159.0" {
		t.Errorf("o Mac pela campanha do programa: %+v", p)
	}
	// O número maior que só existe no Windows não vira uma versão impossível no Mac.
	_, _ = st.ApproveThirdParty(ctx, store.ThirdPartyApproval{AppID: "google-chrome", Version: "160.0", ApprovedBy: "ana"})
	_ = st.SaveThirdPartyVersion(ctx, "google-chrome", "macos", "159.0", "teste")
	if p, _, _ := c.Job(ctx, "mac", "google-chrome", "160.0"); p == nil || p.Version != "159.0" {
		t.Errorf("acima da do fabricante para o Mac: %+v", p)
	}
}

// Pelos itens da avaliação do parque, a decisão é a mesma que pelo inventário, sem comparar nomes.
func TestDecidirPelaAvaliacao(t *testing.T) {
	m, _ := thirdparty.Default()
	m.Apps = append(m.Apps, thirdparty.App{ID: "so-aviso", OS: "macos", Name: "Só Aviso", Category: thirdparty.CategoryEOL}) // o Installomator não cuida dele
	alvo := func(app string) string {
		return map[string]string{"zoom": "7.3.0", "slack": "4.53.304", "vlc": "3.0.24", "microsoft-word": "16.118"}[app]
	}
	item := func(app, nome, versao, escopo string) protocol.ThirdPartyItem {
		return protocol.ThirdPartyItem{AppID: app, Name: nome, Installed: versao, Scope: escopo}
	}
	got := map[string]string{}
	for _, d := range PlanMacItems([]protocol.ThirdPartyItem{
		item("zoom", "Zoom Workplace", "7.2.5", "machine"), item("slack", "Slack", "4.53.304", "machine"), item("vlc", "VLC", "3.0.21", "user"),
		item("microsoft-word", "Microsoft Word", "16.117", "machine"), item("microsoft-word", "Microsoft Word", "16.90", "machine"),
		item("telegram", "Telegram", "13.5.0", "machine"), item("signal", "Signal", "beta", "machine"), item("7zip", "7-Zip", "26.02", "machine"), item("", "Programa Interno", "1.0", "machine"), item("so-aviso", "Só Aviso", "1.0", "machine"),
	}, m, alvo) {
		got[d.App.ID] = d.State
	}
	quer := map[string]string{"zoom": StateUpdate, "slack": StateCurrent, "vlc": StateUserOnly, "microsoft-word": StateDuplicate, "telegram": StateNoPackage, "signal": StateBadVersion}
	if !maps.Equal(got, quer) {
		t.Errorf("%v, e devia ser %v", got, quer)
	}
}
