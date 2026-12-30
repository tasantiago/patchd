package main

import (
	"bytes"
	"context"
	"errors"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/catalog/kev"
	"github.com/tasantiago/patchd/internal/compliance"
	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/store"
	"github.com/tasantiago/patchd/internal/thirdparty"
)

type bancoComplianceFalso struct {
	mu       sync.Mutex // o cache avalia em paralelo; pedidoEc e pedidoW são anotados
	inv      map[string]protocol.InventoryReport
	buscas   map[string]protocol.PatchScanReport
	ubuntu   []compliance.Advisory
	debian   []string // os ecossistemas do Debian já sincronizados
	fedora   []compliance.Advisory
	kevs     []kev.Vuln
	pedidoEc string
	produtos []compliance.MSRCProduct
	windows  []compliance.WindowsFix
	pedidoW  []string
	majors   []compliance.MacOSMajor
	macFixes map[int][]compliance.MacOSFix
	semCorr  []compliance.MacOSCVE
	desde    time.Time
	modelos  map[string]compliance.MacModel
	extras   map[string]compliance.MacExtra
	refs     []thirdparty.Ref
	cycles   []thirdparty.Cycle
	situacao map[string]store.CatalogSourceStatus
	estados  map[string]*protocol.MachineState
}

func (b *bancoComplianceFalso) HostState(_ context.Context, id string) (store.HostState, bool, error) {
	s, ok := b.estados[id]
	return store.HostState{State: s}, ok, nil
}

func (b *bancoComplianceFalso) CatalogStatus(_ context.Context, sources []string) ([]store.CatalogSourceStatus, error) {
	var out []store.CatalogSourceStatus
	for _, s := range sources {
		st, ok := b.situacao[s]
		if !ok {
			st = store.CatalogSourceStatus{Source: s}
		}
		out = append(out, st)
	}
	return out, nil
}

func (b *bancoComplianceFalso) ThirdPartyVersions(context.Context) ([]thirdparty.Ref, error) {
	return b.refs, nil
}

func (b *bancoComplianceFalso) Lifecycles(context.Context) ([]thirdparty.Cycle, error) {
	return b.cycles, nil
}

func (b *bancoComplianceFalso) MacOSMajors(context.Context) ([]compliance.MacOSMajor, error) {
	return b.majors, nil
}

func (b *bancoComplianceFalso) MacOSFixes(_ context.Context, major int) ([]compliance.MacOSFix, error) {
	return b.macFixes[major], nil
}

func (b *bancoComplianceFalso) MacOSUnfixed(_ context.Context, _ int, since time.Time) ([]compliance.MacOSCVE, error) {
	b.desde = since
	return slices.Clone(b.semCorr), nil
}

func (b *bancoComplianceFalso) AppleModel(_ context.Context, id string) (compliance.MacModel, bool, error) {
	m, ok := b.modelos[id]
	return m, ok, nil
}

func (b *bancoComplianceFalso) AppleModelsCount(context.Context) (int, error) {
	return len(b.modelos), nil
}

func (b *bancoComplianceFalso) AppleExtraBuild(_ context.Context, build string) (compliance.MacExtra, bool, error) {
	x, ok := b.extras[build]
	return x, ok, nil
}

func (b *bancoComplianceFalso) ResolveMachine(_ context.Context, prefix string) (string, bool, error) {
	var achou []string
	for id := range b.inv {
		if strings.HasPrefix(id, prefix) {
			achou = append(achou, id)
		}
	}
	switch len(achou) {
	case 0:
		return "", false, nil
	case 1:
		return achou[0], true, nil
	}
	return "", false, errors.New("ambíguo")
}

func (b *bancoComplianceFalso) LatestInventory(_ context.Context, id string) (protocol.InventoryReport, bool, error) {
	r, ok := b.inv[id]
	return r, ok && r.SchemaVersion > 0, nil
}

func (b *bancoComplianceFalso) LatestScan(_ context.Context, id string) (protocol.PatchScanReport, bool, error) {
	r, ok := b.buscas[id]
	return r, ok, nil
}

func (b *bancoComplianceFalso) UbuntuEcosystemsKnown(context.Context) ([]string, error) {
	return append([]string{"Ubuntu:24.04:LTS", "Ubuntu:26.04:LTS"}, b.debian...), nil
}

func (b *bancoComplianceFalso) UbuntuAdvisories(_ context.Context, eco string, _ []string) ([]compliance.Advisory, error) {
	b.mu.Lock()
	b.pedidoEc = eco
	b.mu.Unlock()
	return b.ubuntu, nil
}

func (b *bancoComplianceFalso) FedoraReleasesKnown(context.Context) ([]string, error) {
	return []string{"F43", "F44"}, nil
}

func (b *bancoComplianceFalso) FedoraAdvisories(context.Context, string, []string) ([]compliance.Advisory, error) {
	return b.fedora, nil
}

func (b *bancoComplianceFalso) KEVEntries(context.Context) ([]kev.Vuln, error) { return b.kevs, nil }

func (b *bancoComplianceFalso) WindowsProducts(context.Context) ([]compliance.MSRCProduct, error) {
	return b.produtos, nil
}

func (b *bancoComplianceFalso) WindowsFixes(_ context.Context, ids []string) ([]compliance.WindowsFix, error) {
	b.mu.Lock()
	b.pedidoW = ids
	b.mu.Unlock()
	return b.windows, nil
}

func TestEvaluateMachine(t *testing.T) {
	coleta := time.Date(2026, 10, 4, 22, 45, 0, 0, time.UTC)
	sw := func(name, ver, src string) protocol.Software {
		return protocol.Software{Name: name, Version: ver, SourcePackage: src, SourcePackageVersion: ver}
	}
	banco := &bancoComplianceFalso{
		inv: map[string]protocol.InventoryReport{
			"7aa604f7-185d": {SchemaVersion: 1, CollectedAt: coleta,
				OS: protocol.OSInfo{ID: "ubuntu", Name: "Ubuntu", Version: "26.04", Kernel: "7.0.0-34-generic"},
				Software: []protocol.Software{
					sw("linux-modules-7.0.0-34-generic", "7.0.0-34.34", "linux"),
					sw("linux-modules-7.0.0-36-generic", "7.0.0-36.36", "linux"),
					sw("curl", "8.18.0-1ubuntu2.7", "curl"),
				}},
			"aaaa-fedora": {SchemaVersion: 1, CollectedAt: coleta,
				OS: protocol.OSInfo{ID: "fedora", Name: "Fedora Linux", Version: "44", Kernel: "7.2.5-200.fc44.x86_64"},
				Software: []protocol.Software{
					{Name: "kernel-core", Version: "7.2.5-200.fc44", SourcePackage: "kernel", SourcePackageVersion: "7.2.5-200.fc44"},
				}},
			"bbbb-velho":   {SchemaVersion: 1, CollectedAt: coleta, OS: protocol.OSInfo{ID: "fedora", Name: "Fedora Linux", Version: "41"}},
			"287d1717-win": {SchemaVersion: 1, CollectedAt: coleta, OS: protocol.OSInfo{ID: "windows", Name: "Windows 11 Pro", Version: "26H2", Build: "26300.9457", Arch: "amd64", Edition: "Professional"}},
			"cccc-vazia":   {},
		},
		ubuntu: []compliance.Advisory{
			{ID: "USN-9002-1", Source: "curl", Fixed: "8.18.0-1ubuntu2.10", Published: coleta, KEV: []string{"CVE-2026-9999"}, CVEs: []string{"CVE-2026-9999"}, Severity: "high"},
		},
		fedora: []compliance.Advisory{
			{ID: "FEDORA-K2", Source: "kernel", Fixed: "0:7.2.7-200.fc44", Published: time.Date(2026, 9, 23, 0, 0, 0, 0, time.UTC)},
		},
		buscas: map[string]protocol.PatchScanReport{"7aa604f7-185d": {Scans: []protocol.ScanResult{{Source: "apt", Missing: []protocol.MissingUpdate{}, Error: "E: The repository 'https://pacotes.exemplo.local estavel InRelease' is not signed."}}}},
		kevs:   []kev.Vuln{{CVE: "CVE-2025-39964", Vendor: "Linux", Product: "Kernel", Added: time.Date(2026, 9, 18, 0, 0, 0, 0, time.UTC)}},
		produtos: []compliance.MSRCProduct{
			{ID: "12390", Name: "Windows 11 Version 24H2 for x64-based Systems"},
			{ID: "20438", Name: "Windows 11 Version 25H2 for x64-based Systems"},
		},
	}
	ctx := context.Background()
	agora := time.Date(2026, 10, 7, 12, 0, 0, 0, time.UTC)

	ev, err := evaluateMachine(ctx, banco, "7aa6", evalOptions{})
	if err != nil || ev.Catalog != "Ubuntu:26.04:LTS" || banco.pedidoEc != "Ubuntu:26.04:LTS" {
		t.Fatalf("Ubuntu: %+v %v", ev, err)
	}
	var out bytes.Buffer
	printEval(ev, true, agora, &out)
	for _, trecho := range []string{
		"Máquina 7aa604f7-185d (Ubuntu 26.04)",
		"ATENÇÃO: a última busca desta máquina veio com erro: E: The repository 'https://pacotes.exemplo.local",
		"ATENÇÃO: há 2 dias",
		"Kernel em execução: 7.0.0-34-generic (fonte linux 7.0.0-34.34)",
		"REBOOT PENDENTE: kernel mais novo instalado e não carregado: 7.0.0-36.36",
		"2 pacotes fonte avaliados; 1 com correção pendente (1 com CVE explorada no KEV, 0 com exploração inferida)",
		"KEV        curl",
		"USN-9002-1",
		"KEV: CVE-2026-9999",
	} {
		if !strings.Contains(out.String(), trecho) {
			t.Errorf("faltou %q em:\n%s", trecho, out.String())
		}
	}

	// Fedora: o kernel em execução (7.2.5) fica pendente do update que a inferência liga ao KEV.
	ev, err = evaluateMachine(ctx, banco, "aaaa", evalOptions{})
	out = bytes.Buffer{}
	printEval(ev, false, agora, &out)
	if err != nil || ev.Catalog != "F44" || !strings.Contains(out.String(), "1 com exploração inferida") || !strings.Contains(out.String(), "1 (FEDORA-K2)") {
		t.Errorf("Fedora: %v\n%s", err, out.String())
	}

	for prefixo, nota := range map[string]string{
		"bbbb": "Fedora 41 não está no catálogo do Bodhi",
		"287d": "Windows 11 26H2 (amd64) não está no catálogo do MSRC; versões no catálogo: 24H2, 25H2. Se for uma versão nova, ela passa a ser avaliada quando a Microsoft a puser no catálogo\n  Se for da mesma linha de atualizações de outra versão, avalie com -como VERSÃO",
		"cccc": "ainda não enviou inventário",
	} {
		ev, err := evaluateMachine(ctx, banco, prefixo, evalOptions{})
		out = bytes.Buffer{}
		printEval(ev, false, agora, &out)
		if err != nil || !strings.Contains(out.String(), nota) {
			t.Errorf("%s: %v\n%s", prefixo, err, out.String())
		}
	}
	if _, err := evaluateMachine(ctx, banco, "ffff", evalOptions{}); !errors.Is(err, errNoMachine) {
		t.Errorf("máquina inexistente: %v", err)
	}
	if _, err := evaluateMachine(ctx, banco, "7aa6", evalOptions{Assume: "25H2"}); err == nil || !strings.Contains(err.Error(), "só valem para máquinas Windows") {
		t.Errorf("-como no Ubuntu: %v", err)
	}
}

// Debian, Mint, RHEL, Rocky, Alma, openSUSE: sem catálogo no patchd, quem diz o que falta é a busca da própria máquina.
func TestEvaluateMachinePelaBuscaDaMaquina(t *testing.T) {
	agora := time.Date(2026, 12, 24, 12, 0, 0, 0, time.UTC)
	ontem, mesPassado := agora.Add(-24*time.Hour), agora.Add(-30*24*time.Hour)
	inv := func(id, nome, ver, kernel string, sw ...protocol.Software) protocol.InventoryReport {
		return protocol.InventoryReport{SchemaVersion: 1, CollectedAt: ontem, OS: protocol.OSInfo{Family: "linux", ID: id, Name: nome, Version: ver, Kernel: kernel}, Software: sw}
	}
	curl := protocol.Software{Name: "curl", Version: "7.88.1-10+deb12u8", SourcePackage: "curl", SourcePackageVersion: "7.88.1-10+deb12u8"}
	vim := protocol.Software{Name: "vim-minimal", Version: "2:8.2.2637-20.el9_1", SourcePackage: "vim", SourcePackageVersion: "8.2.2637-20.el9_1"}
	busca := func(quando time.Time, r protocol.ScanResult) protocol.PatchScanReport {
		return protocol.PatchScanReport{SchemaVersion: 1, ScannedAt: quando, Scans: []protocol.ScanResult{r}}
	}
	curlNovo := protocol.MissingUpdate{ID: "curl", Package: "curl", InstalledVersion: "7.88.1-10+deb12u8", FixedVersion: "7.88.1-10+deb12u12", Classification: "security"}
	banco := &bancoComplianceFalso{
		inv: map[string]protocol.InventoryReport{
			"deb-1":   inv("debian", "Debian GNU/Linux", "12", "6.1.0-28-amd64", curl),
			"deb-2":   inv("debian", "Debian GNU/Linux", "12", "", curl),
			"deb-3":   inv("debian", "Debian GNU/Linux", "13", "", curl),
			"deb-4":   inv("linuxmint", "Linux Mint", "22", "", curl),
			"deb-5":   inv("debian", "Debian GNU/Linux", "12", "", curl),
			"rocky-1": inv("rocky", "Rocky Linux", "9.4", "", vim),
			"suse-1": inv("opensuse-leap", "openSUSE Leap", "16.0", "6.12.0-160000.42-default", protocol.Software{Name: "curl", Version: "8.14.1-160000.2.2", SourcePackage: "curl", SourcePackageVersion: "8.14.1-160000.2.2"},
				protocol.Software{Name: "kernel-default-base", Version: "6.12.0-160000.42.1.160000.2.36", SourcePackage: "kernel-default-base", SourcePackageVersion: "6.12.0-160000.42.1.160000.2.36"}),
			"arch-1": inv("arch", "Arch Linux", "", ""),
			"kali-1": inv("kali", "Kali GNU/Linux", "2026.4", "", curl),
			"f42-1":  inv("fedora", "Fedora Linux", "42", "", vim),
			"f42-2":  inv("fedora", "Fedora Linux", "42", "", vim),
			"ub-1":   inv("ubuntu", "Ubuntu", "25.10", "", curl),
			"bsd-1":  {SchemaVersion: 1, CollectedAt: ontem, OS: protocol.OSInfo{ID: "freebsd", Name: "FreeBSD", Version: "14"}},
		},
		buscas: map[string]protocol.PatchScanReport{
			"deb-1":   busca(ontem, protocol.ScanResult{Source: "apt", Missing: []protocol.MissingUpdate{curlNovo}, CatalogCheckedAt: &ontem}),
			"deb-2":   busca(ontem, protocol.ScanResult{Source: "apt", Missing: []protocol.MissingUpdate{}, CatalogCheckedAt: &mesPassado}),
			"deb-3":   busca(mesPassado, protocol.ScanResult{Source: "apt", Missing: []protocol.MissingUpdate{}, CatalogCheckedAt: &mesPassado, Error: "apt-get: 1 linha(s) Inst fora do formato"}),
			"deb-4":   busca(ontem, protocol.ScanResult{Source: "apt", Error: "E: dpkg was interrupted"}),
			"rocky-1": busca(ontem, protocol.ScanResult{Source: "dnf", Missing: []protocol.MissingUpdate{{ID: "RLSA-2026:50", Package: "vim-minimal", FixedVersion: "2:8.2.2637-22.el9", Severity: "Low", Classification: "security", CVEs: []string{"CVE-2026-51"}}}}),
			"kali-1": busca(ontem, protocol.ScanResult{Source: "apt", NoSecurityRepo: true, CatalogCheckedAt: &ontem, Missing: []protocol.MissingUpdate{
				{ID: "curl", Package: "curl", FixedVersion: "8.17.0-2", Classification: "update"}}}),
			"suse-1": busca(ontem, protocol.ScanResult{Source: "zypper", CatalogCheckedAt: &ontem, Missing: []protocol.MissingUpdate{
				{ID: "openSUSE-Leap-16.0-1187", Package: "curl", FixedVersion: "8.14.1-160000.9.1", Severity: "important", Classification: "security", CVEs: []string{"CVE-2026-51", "CVE-2026-8286"}},
				{ID: "openSUSE-Leap-16.0-1052", Package: "curl", FixedVersion: "8.14.1-160000.7.1", Severity: "important", Classification: "bugfix"}}}),
			"arch-1": busca(ontem, protocol.ScanResult{Source: "linux", Error: `distribuição "arch" sem busca de atualizações`}),
			"f42-1":  busca(ontem, protocol.ScanResult{Source: "dnf", Missing: []protocol.MissingUpdate{{ID: "FEDORA-2026-1", Package: "vim-minimal", FixedVersion: "2:9.2.100-1.fc42", Severity: "Important", Classification: "security", CVEs: []string{"CVE-2026-51"}}}}),
			"f42-2":  busca(ontem, protocol.ScanResult{Source: "dnf", Error: "Status code: 404"}),
			"ub-1":   busca(ontem, protocol.ScanResult{Source: "apt", Missing: []protocol.MissingUpdate{curlNovo}, CatalogCheckedAt: &ontem}),
		},
		kevs: []kev.Vuln{{CVE: "CVE-2026-51"}},
	}
	for id, trechos := range map[string][]string{
		"deb-1":   {"Catálogo: busca da própria máquina (apt)", "1 com correção pendente (0 com CVE explorada", "7.88.1-10+deb12u12", "1 (repositório de segurança)"},
		"deb-2":   {"0 com correção pendente", "ATENÇÃO: as listas de pacotes desta máquina são de 24/11/2026"},
		"deb-3":   {"0 com correção pendente", "ATENÇÃO: a última busca desta máquina é de 24/11/2026", "ATENÇÃO: a busca desta máquina veio com erro"},
		"deb-4":   {"Sem avaliação: Linux Mint 22: a busca de atualizações da máquina falhou (apt: E: dpkg was interrupted)"},
		"deb-5":   {"Sem avaliação: Debian GNU/Linux 12: a máquina ainda não mandou a busca de atualizações"},
		"rocky-1": {"Catálogo: busca da própria máquina (dnf)", "1 com CVE explorada no KEV", "1 (RLSA-2026:50)"},
		"kali-1":  {"1 com correção pendente (0 com CVE explorada", "1 (atualização da distribuição)", "ATENÇÃO: nenhum repositório desta máquina é só de correções de segurança"},
		"suse-1":  {"Catálogo: busca da própria máquina (zypper)", "1 com correção pendente (1 com CVE explorada no KEV", "8.14.1-160000.9.1", "1 (openSUSE-Leap-16.0-1187)"},
		"arch-1":  {"Sem avaliação: Arch Linux: o patchd não tem busca de atualizações para esta distribuição"},
		"bsd-1":   {"Sem avaliação: FreeBSD 14: o patchd não tem catálogo para este sistema"},
		// A versão que saiu do catálogo, por não ter mais suporte: vale a busca da máquina, com o aviso.
		"f42-1": {"Catálogo: busca da própria máquina (dnf)", "1 com CVE explorada no KEV", "1 (FEDORA-2026-1)", "ATENÇÃO: Fedora 42 não está no catálogo do Bodhi: versão fora de suporte (archived), ou o catálogo do Fedora não foi sincronizado. A lista é a da busca da própria máquina"},
		"f42-2": {"Sem avaliação: Fedora 42 não está no catálogo do Bodhi", "a busca de atualizações da máquina falhou (dnf: Status code: 404)"},
		"ub-1":  {"Catálogo: busca da própria máquina (apt)", "7.88.1-10+deb12u12", "ATENÇÃO: Ubuntu 25.10 não está no catálogo do OSV"},
	} {
		ev, err := evaluateMachine(context.Background(), banco, id, evalOptions{Now: agora})
		var out bytes.Buffer
		printEval(ev, true, agora, &out)
		for _, trecho := range trechos {
			if err != nil || !strings.Contains(out.String(), trecho) {
				t.Errorf("%s: faltou %q (%v) em:\n%s", id, trecho, err, out.String())
			}
		}
		if avisou := strings.Contains(out.String(), "listas de pacotes desta máquina"); avisou != (id == "deb-2") {
			t.Errorf("%s: aviso das listas %v", id, avisou)
		}
	}

	// O painel recebe o item com os pacotes: é o que se aprova, e o que o job leva.
	ev, _ := evaluateMachine(context.Background(), banco, "rocky-1", evalOptions{Now: agora})
	if _, items := pendingItems(ev); len(items) != 1 || items[0].ID != "vim" || !items[0].Exploited || items[0].Severity != "Low" || items[0].FixedIn != "2:8.2.2637-22.el9" ||
		items[0].Note != "RLSA-2026:50" || !slices.Equal(items[0].Packages, []string{"vim-minimal"}) {
		t.Errorf("item: %+v", items)
	}
}

// O Debian e os derivados levam o número do aviso, as CVEs e o que já é explorado, do catálogo de quem publica as correções.
func TestEvaluateMachineComOsAvisosDaBase(t *testing.T) {
	agora := time.Date(2026, 12, 24, 12, 0, 0, 0, time.UTC)
	ontem := agora.Add(-24 * time.Hour)
	curl := protocol.Software{Name: "curl", Version: "8.5.0-2ubuntu10.6", SourcePackage: "curl", SourcePackageVersion: "8.5.0-2ubuntu10.6"}
	inv := func(id, nome, ver string) protocol.InventoryReport {
		return protocol.InventoryReport{SchemaVersion: 1, CollectedAt: ontem, OS: protocol.OSInfo{Family: "linux", ID: id, Name: nome, Version: ver}, Software: []protocol.Software{curl}}
	}
	busca := protocol.PatchScanReport{SchemaVersion: 1, ScannedAt: ontem, Scans: []protocol.ScanResult{{Source: "apt", CatalogCheckedAt: &ontem,
		Missing: []protocol.MissingUpdate{{ID: "curl", Package: "curl", FixedVersion: "8.5.0-2ubuntu10.7", Classification: "security"}}}}}
	base := func(b string) *protocol.MachineState {
		return &protocol.MachineState{Linux: &protocol.LinuxState{Base: b}}
	}
	em := func(s string) store.CatalogSourceStatus {
		return store.CatalogSourceStatus{Source: s, LastOK: agora.Add(-time.Hour), Latest: true, Runs: 1}
	}
	banco := &bancoComplianceFalso{debian: []string{"Debian:12", "Debian:13"},
		inv: map[string]protocol.InventoryReport{"zorin": inv("zorin", "Zorin OS", "18"), "deb13": inv("debian", "Debian GNU/Linux", "13"), "lmde": inv("linuxmint", "LMDE", "7"),
			"velho": inv("zorin", "Zorin OS", "18"), "nova": inv("pop", "Pop!_OS", "28.04"), "deb14": inv("debian", "Debian GNU/Linux", "14")},
		buscas:   map[string]protocol.PatchScanReport{"zorin": busca, "deb13": busca, "lmde": busca, "velho": busca, "nova": busca, "deb14": busca},
		estados:  map[string]*protocol.MachineState{"zorin": base("ubuntu/noble"), "lmde": base("debian/trixie"), "nova": base("ubuntu/plucky")},
		ubuntu:   []compliance.Advisory{{ID: "USN-9000-1", Source: "curl", Fixed: "8.5.0-2ubuntu10.7", Severity: "medium", CVEs: []string{"CVE-2026-7"}, KEV: []string{"CVE-2026-7"}}},
		situacao: map[string]store.CatalogSourceStatus{"ubuntu": em("ubuntu"), "debian": em("debian"), "kev": em("kev")},
	}
	for id, c := range map[string]struct{ eco, nota string }{
		"zorin": {"Ubuntu:24.04:LTS", "USN-9000-1"}, "deb13": {"Debian:13", "USN-9000-1"}, "lmde": {"Debian:13", "USN-9000-1"},
		"velho": {"", compliance.OwnSearch}, // o agente anterior não diz a base
		"nova":  {"", compliance.OwnSearch}, // a base não está no catálogo
		"deb14": {"", compliance.OwnSearch},
	} {
		banco.pedidoEc = ""
		ev, err := evaluateMachine(context.Background(), banco, id, evalOptions{Now: agora})
		_, itens := pendingItems(ev)
		if err != nil || banco.pedidoEc != c.eco || len(itens) != 1 || itens[0].Note != c.nota || itens[0].Exploited != (c.eco != "") || len(ev.Warnings) != 0 ||
			strings.Contains(ev.Catalog, "com os avisos de "+c.eco) != (c.eco != "") {
			t.Errorf("%s: %v pediu %q; %q %v %+v", id, err, banco.pedidoEc, ev.Catalog, ev.Warnings, itens)
		}
	}
}

func TestEvaluateMachineWindows(t *testing.T) {
	coleta := time.Date(2026, 10, 4, 22, 45, 0, 0, time.UTC)
	agora := time.Date(2026, 10, 5, 12, 0, 0, 0, time.UTC)
	win := func(version, build, edition string) protocol.InventoryReport {
		return protocol.InventoryReport{SchemaVersion: 1, CollectedAt: coleta,
			OS: protocol.OSInfo{ID: "windows", Name: "Windows 11 Pro", Version: version, Build: build, Arch: "amd64", Edition: edition}}
	}
	set := time.Date(2026, 9, 8, 7, 0, 0, 0, time.UTC)
	ago := time.Date(2026, 8, 11, 7, 0, 0, 0, time.UTC)
	banco := &bancoComplianceFalso{
		inv: map[string]protocol.InventoryReport{
			"287d1717-win": win("26H2", "26300.9457", "Professional"),
			"aaaa-25h2":    win("25H2", "26200.9350", "Professional"),
			"bbbb-insider": win("25H2", "26220.9000", "Professional"),
			"cccc-server":  win("24H2", "26100.9445", "ServerDatacenter"),
		},
		produtos: []compliance.MSRCProduct{
			{ID: "12390", Name: "Windows 11 Version 24H2 for x64-based Systems"},
			{ID: "20438", Name: "Windows 11 Version 25H2 for x64-based Systems"},
		},
		windows: []compliance.WindowsFix{
			{Document: "2026-Sep", Released: set, CVE: "CVE-2026-50500", Title: "Win32k", Severity: "Important", Score: 7.8, KEV: true, KB: "5124008", SubType: "Security Update", Build: "10.0.26200.9445"},
			{Document: "2026-Sep", Released: set, CVE: "CVE-2026-50349", Title: "AFD", Severity: "Important", Score: 7.8, KB: "5124008", SubType: "Security Update", Build: "10.0.26200.9445"},
			{Document: "2026-Aug", Released: ago, CVE: "CVE-2026-40001", Title: "Kernel", Severity: "Important", Score: 7.0, KB: "5121003", SubType: "Security Update", Build: "10.0.26200.9350"},
			{Document: "2026-Aug", Released: ago, CVE: "CVE-2026-40001", Title: "Kernel", Severity: "Important", Score: 7.0, KB: "5129195", SubType: "Security Update", Build: "10.0.26200.9457"},
			{Document: "2026-Aug", Released: ago, CVE: "CVE-2026-40003", Title: "Hotpatch", Severity: "Moderate", KB: "5129241", SubType: "SecurityHotpatchUpdate", Build: "10.0.26200.9448"},
		},
	}
	ctx := context.Background()
	roda := func(prefixo string, opts evalOptions, verbose bool) string {
		t.Helper()
		ev, err := evaluateMachine(ctx, banco, prefixo, opts)
		if err != nil {
			t.Fatalf("%s: %v", prefixo, err)
		}
		var out bytes.Buffer
		printEval(ev, verbose, agora, &out)
		return out.String()
	}
	confere := func(nome, saida string, trechos ...string) {
		t.Helper()
		for _, tr := range trechos {
			if !strings.Contains(saida, tr) {
				t.Errorf("%s: faltou %q em:\n%s", nome, tr, saida)
			}
		}
	}

	// 25H2 em agosto (.9350): as duas de setembro pendentes, KEV primeiro; a relançada é informação.
	saida := roda("aaaa", evalOptions{}, true)
	confere("25H2", saida,
		"Catálogo: Windows 11 Version 25H2 for x64-based Systems",
		"Build: 26200.9350 (UBR 9350)",
		"4 CVEs do produto no catálogo; 2 pendentes (1 exploradas, pelo MSRC ou pelo KEV)",
		"Alvo: UBR 9445 (KB5124008, build 26200.9445)",
		"1 CVE(s) corrigida(s), mas com correção relançada acima deste build",
		"1 CVE(s) sem atualização cumulativa no catálogo",
		"Correções desconsideradas: 1 de hotpatch",
		"KEV        CVE-2026-50500",
		".9350 (KB5121003), relançada em .9457 (KB5129195)",
	)
	if !slices.Equal(banco.pedidoW, []string{"20438"}) {
		t.Errorf("produto pedido: %v", banco.pedidoW)
	}
	if strings.Index(saida, "CVE-2026-50500") > strings.Index(saida, "CVE-2026-50349") {
		t.Errorf("KEV deveria vir primeiro:\n%s", saida)
	}

	// O 26H2 do laboratório com -como 25H2: aceito pela evidência do UBR.
	saida = roda("287d", evalOptions{Assume: "25H2"}, false)
	confere("26H2 -como 25H2", saida,
		"PRESUMIDO (-como 25H2): o inventário diz 26H2. O build 26300 não é do produto (builds: 26100, 26200); evidência: o UBR 9457 é o do KB5129195 neste produto.",
		"4 CVEs do produto no catálogo; 0 pendentes",
	)
	// Simulação no mesmo produto, abaixo de agosto: tudo com correção pendente, alvo no relançamento.
	saida = roda("287d", evalOptions{Assume: "25H2", Build: "26200.9300"}, false)
	confere("-build", saida,
		"SIMULAÇÃO (-build): avaliado no build 26200.9300; o inventário diz 26300.9457",
		"3 pendentes (1 exploradas",
		"Alvo: UBR 9457 (KB5129195, build 26200.9457)",
	)
	if !strings.Contains(saida, "PRESUMIDO (-como 25H2): o inventário diz 26H2.\n") || strings.Contains(saida, "evidência") {
		t.Errorf("com -build num build do produto, só a versão é presumida:\n%s", saida)
	}

	// Recusas: UBR sem evidência, build de outra linha sem -como, Server.
	banco.inv["dddd-sem-evidencia"] = win("26H2", "26300.9460", "Professional")
	for nome, caso := range map[string]struct {
		prefixo string
		opts    evalOptions
		trecho  string
	}{
		"sem evidência": {"dddd", evalOptions{Assume: "25H2"}, "-como 25H2 recusado: o build 26300 não é do produto (builds: 26100, 26200) e o UBR 9460 não aparece"},
		"insider":       {"bbbb", evalOptions{}, "o build 26220 da máquina não é de Windows 11 Version 25H2 for x64-based Systems (builds do produto: 26100, 26200)"},
		"server":        {"cccc", evalOptions{}, "Windows Server (ServerDatacenter) ainda não é avaliado"},
	} {
		confere(nome, roda(caso.prefixo, caso.opts, false), "Sem avaliação: "+caso.trecho)
	}
}

func TestEvaluateMachineMacOS(t *testing.T) {
	d := func(s string) time.Time { v, _ := time.Parse("2006-01-02", s); return v }
	hoje := d("2026-10-07")
	mac := func(version, build, model string) protocol.InventoryReport {
		return protocol.InventoryReport{SchemaVersion: 1, CollectedAt: hoje.Add(-2 * time.Hour),
			OS:       protocol.OSInfo{ID: "macos", Name: "macOS", Version: version, Build: build, Arch: "arm64"},
			Hardware: &protocol.Hardware{Manufacturer: "Apple", Model: model}}
	}
	banco := &bancoComplianceFalso{
		inv: map[string]protocol.InventoryReport{
			"aaaa-studio": mac("26.6.2", "25G83", "Mac14,14"),
			"bbbb-air":    mac("14.8.9", "23J631", "MacBookAir8,1"),
			"cccc-bsi":    mac("26.3.1", "25D771280a", "Mac99,9"),
		},
		majors: []compliance.MacOSMajor{
			{Number: 27, Name: "Golden Gate 27", Launched: d("2026-09-14"), Latest: "27.0.1", LatestDate: d("2026-09-28")},
			{Number: 26, Name: "Tahoe 26", Launched: d("2025-09-15"), Latest: "26.7.1", LatestDate: d("2026-09-28")},
			{Number: 15, Name: "Sequoia 15", Launched: d("2024-09-16"), Latest: "15.8.1", LatestDate: d("2026-09-28")},
			{Number: 14, Name: "Sonoma 14", Launched: d("2023-09-26"), Latest: "14.8.9", LatestDate: d("2026-08-06")},
		},
		macFixes: map[int][]compliance.MacOSFix{
			26: {
				{Version: "26.6.1", Released: d("2026-08-06"), CVE: "CVE-2026-65400", Exploited: true, KEV: true},
				{Version: "26.7", Released: d("2026-09-14"), CVE: "CVE-2026-65400", Exploited: true, KEV: true},
				{Version: "26.7", Released: d("2026-09-14"), CVE: "CVE-2026-60001", Severity: "Critical"},
				{Version: "26.7.1", Released: d("2026-09-28"), CVE: "CVE-2026-86950", Exploited: true, KEV: true},
			},
			14: {{Version: "14.8.9", Released: d("2026-08-06"), CVE: "CVE-2026-65400", Exploited: true, KEV: true}},
		},
		semCorr: []compliance.MacOSCVE{{CVE: "CVE-2026-86950", Exploited: true, KEV: true, Released: d("2026-09-28"), Elsewhere: []string{"26.7.1", "15.8.1"}}},
		modelos: map[string]compliance.MacModel{
			"Mac14,14":      {ID: "Mac14,14", Name: "Mac Studio (M2 Ultra, 2023)", Majors: []int{27, 26, 15, 14, 13}},
			"MacBookAir8,1": {ID: "MacBookAir8,1", Name: "MacBook Air (Retina, 13-inch, 2018)", Majors: []int{14, 13, 12}},
		},
		extras: map[string]compliance.MacExtra{"25D771280a": {Build: "25D771280a", Version: "26.3.1", Extra: "(a)", Prerequisite: "25D2128"}},
	}
	ctx := context.Background()
	roda := func(prefixo string, opts evalOptions, verbose bool) string {
		t.Helper()
		opts.Now = hoje
		ev, err := evaluateMachine(ctx, banco, prefixo, opts)
		if err != nil {
			t.Fatalf("%s %+v: %v", prefixo, opts, err)
		}
		var out bytes.Buffer
		printEval(ev, verbose, hoje, &out)
		return out.String()
	}
	confere := func(nome, saida string, trechos ...string) {
		t.Helper()
		for _, tr := range trechos {
			if !strings.Contains(saida, tr) {
				t.Errorf("%s: faltou %q em:\n%s", nome, tr, saida)
			}
		}
	}

	confere("Tahoe", roda("aaaa", evalOptions{}, true),
		"Máquina aaaa-studio (macOS 26.6.2)",
		"Catálogo: macOS Tahoe 26 (SOFA): última versão de segurança 26.7.1, de 2026-09-28",
		"Suporte: com suporte (recebeu a 26.7.1 em 2026-09-28, no ciclo do macOS 27",
		"Modelo: Mac14,14 (Mac Studio (M2 Ultra, 2023)): o modelo aceita até o macOS 27 (atualizar a major é opcional",
		"3 CVEs corrigidas na major, no catálogo; 2 pendentes (1 exploradas, 1 no KEV)",
		"Alvo: 26.7.1",
		"KEV        CVE-2026-86950  -           26.7.1",
		"CVE-2026-60001  Critical    26.7",
	)

	saida := roda("bbbb", evalOptions{}, false)
	confere("Sonoma", saida,
		"Suporte: FIM DE SUPORTE: a última versão de segurança é a 14.8.9, de 2026-08-06, anterior ao lançamento do macOS 27 (2026-09-14)",
		"HARDWARE FORA DE SUPORTE: a major mais nova que o modelo aceita (macOS 14)",
		"1 CVEs corrigidas na major, no catálogo; 0 pendentes",
		"1 CVE(s) explorada(s) corrigida(s) depois de 2026-08-06 só em outras majors",
		"Exploradas sem correção nesta major:",
		"KEV        CVE-2026-86950  -           26.7.1, 15.8.1",
	)
	if !banco.desde.Equal(d("2026-08-06")) {
		t.Errorf("as sem correção devem ser buscadas depois da última do Sonoma: %v", banco.desde)
	}

	// A melhoria (a) é reconhecida pelo build; o modelo fora do SOFA é dito.
	confere("(a)", roda("cccc", evalOptions{}, false),
		"Build 25D771280a: melhoria de segurança em segundo plano 26.3.1 (a), sobre o 25D2128",
		"Modelo: o modelo Mac99,9 não está na lista do SOFA",
		"3 pendentes",
	)

	// Simulação sem máquina: o mesmo Mac Studio parado no Sonoma deve atualizar a major.
	confere("simulação", roda("", evalOptions{MacOS: "14.8.9", Model: "Mac14,14"}, false),
		"Simulação, sem máquina: macOS 14.8.9, modelo Mac14,14",
		"ATUALIZAR A MAJOR: o modelo aceita até o macOS 27, que tem suporte",
	)
	confere("simulação sem modelo", roda("", evalOptions{MacOS: "26.7.1"}, false),
		"Modelo: o inventário não informa o modelo do Mac",
		"0 pendentes",
	)
	confere("major mais nova que o catálogo", roda("", evalOptions{MacOS: "28.0"}, false),
		"Sem avaliação: o macOS 28 é mais novo que o catálogo do SOFA",
	)

	// -como e -build não valem numa máquina macOS real.
	if _, err := evaluateMachine(ctx, banco, "aaaa", evalOptions{Build: "25G83", Now: hoje}); err == nil {
		t.Error("-build numa máquina macOS deveria ser recusado")
	}
}

func TestEvaluateMachineTerceiros(t *testing.T) {
	agora := time.Date(2026, 10, 7, 12, 0, 0, 0, time.UTC)
	manifesto, err := thirdparty.Default()
	if err != nil {
		t.Fatal(err)
	}
	local, err := thirdparty.Parse([]byte(`{"version": 1, "apps": [
	  {"id": "java-8", "os": "windows", "name": "Java 8", "category": "minimum", "publisher": "^Oracle", "match": "^Java 8 Update", "min_version": "8.0.5040"}]}`))
	if err != nil {
		t.Fatal(err)
	}
	manifesto = manifesto.Merge(local)
	sw := []protocol.Software{
		{Name: "Google Chrome", Version: "154.0.8037.93", Publisher: "Google LLC", Scope: "machine"},
		{Name: "PowerShell 7.6.6.0-x64", Version: "7.6.6.0", Publisher: "Microsoft Corporation", Scope: "machine"},
		{Name: "Python 3.14.3", Version: "3.14-64", Publisher: "Python Software Foundation", Scope: "user"},
		{Name: "Java 8 Update 503 (64-bit)", Version: "8.0.5030.1", Publisher: "Oracle Corporation", Scope: "machine"},
		{Name: "Microsoft Visual C++ 2008 Redistributable - x86 9.0.30729.6161", Version: "9.0.30729.6161", Publisher: "Microsoft Corporation", Scope: "machine"},
		{Name: "Microsoft Edge", Version: "154.0.4258.53", Publisher: "Microsoft Corporation", Scope: "machine"},
		{Name: "Mozilla Maintenance Service", Version: "156.0", Publisher: "Mozilla", Scope: "machine"},
		{Name: "Spotify", Version: "1.2.99.317.g9bd8c54d", Publisher: "Spotify AB", Scope: "user"},
	}
	banco := &bancoComplianceFalso{
		inv: map[string]protocol.InventoryReport{
			"287d1717-win": {SchemaVersion: 1, CollectedAt: agora.Add(-time.Hour), Software: sw,
				OS: protocol.OSInfo{ID: "windows", Name: "Windows 11 Pro", Version: "26H2", Build: "26300.9457", Arch: "amd64", Edition: "Professional"}},
			"7aa604f7-vm": {SchemaVersion: 1, CollectedAt: agora, Software: sw,
				OS: protocol.OSInfo{ID: "ubuntu", Name: "Ubuntu", Version: "26.04"}},
		},
		produtos: []compliance.MSRCProduct{{ID: "20438", Name: "Windows 11 Version 25H2 for x64-based Systems"}},
		refs: []thirdparty.Ref{
			{App: "google-chrome", OS: "windows", Version: "155.0.8059.40", Source: "chrome:win64", Fetched: agora.Add(-2 * time.Hour)},
			{App: "python-3.14", OS: "windows", Version: "3.14.3", Source: "winget:Python.Python.3.14", Fetched: agora.AddDate(0, 0, -10)},
		},
	}
	ev, err := evaluateMachine(context.Background(), banco, "287d", evalOptions{Now: agora, Manifest: thirdparty.NewLive(manifesto)})
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	printEval(ev, true, agora, &out)
	saida := out.String()
	for _, trecho := range []string{
		// O Windows ficou sem avaliação (26H2), mas os terceiros saem assim mesmo, depois.
		"Sem avaliação: Windows 11 26H2 (amd64) não está no catálogo do MSRC",
		"Programas de terceiros (",
		"8 no inventário, 6 identificados, 1 auxiliares, 1 sem regra",
		"1 desatualizado, 1 abaixo do mínimo, 1 fora de suporte, 1 sem referência, 1 no catálogo do SO, 1 em dia",
		"sem referência: rode",
		"DESATUALIZADO     Google Chrome",
		"155.0.8059.40",
		"chrome:win64, 2026-10-07",
		"ABAIXO DO MÍNIMO  Java 8 Update 503 (64-bit)",
		"mínimo do manifesto",
		"FORA DE SUPORTE   Microsoft Visual C++ 2008",
		"fim do suporte estendido em 2018-04-10",
		"CATÁLOGO DO SO    Microsoft Edge",
		"winget:Python.Python.3.14, 2026-09-27 (antiga)",
		// O PowerShell agora segue a linha instalada (endoflife.date), e o banco não tem os ciclos.
		"SEM REFERÊNCIA    PowerShell 7.6.6.0-x64",
		"Sem regra no manifesto:",
		"Spotify",
	} {
		if !strings.Contains(saida, trecho) {
			t.Errorf("faltou %q em:\n%s", trecho, saida)
		}
	}
	if strings.Index(saida, "Sem avaliação") > strings.Index(saida, "Programas de terceiros") {
		t.Errorf("os terceiros deveriam vir depois da avaliação do SO:\n%s", saida)
	}

	// Ubuntu: os terceiros não se aplicam (os pacotes já vêm pela distribuição).
	ev, err = evaluateMachine(context.Background(), banco, "7aa6", evalOptions{Now: agora, Manifest: thirdparty.NewLive(manifesto)})
	if err != nil || ev.Third != nil {
		t.Errorf("Ubuntu: %+v %v", ev.Third, err)
	}
}

func TestEvaluateMachineCatalogoAtrasado(t *testing.T) {
	agora := time.Date(2026, 10, 10, 12, 0, 0, 0, time.UTC)
	banco := &bancoComplianceFalso{
		inv: map[string]protocol.InventoryReport{
			"287d1717-win": {SchemaVersion: 1, CollectedAt: agora.Add(-time.Hour),
				OS: protocol.OSInfo{ID: "windows", Name: "Windows 11 Pro", Version: "26H2", Build: "26300.9457", Arch: "amd64", Edition: "Professional"}},
		},
		situacao: map[string]store.CatalogSourceStatus{
			"msrc": {Source: "msrc", LastOK: agora.Add(-75 * time.Hour), Runs: 3},
			"kev":  {Source: "kev", LastOK: agora.Add(-2 * time.Hour), Latest: true, Runs: 9},
		},
	}
	ev, err := evaluateMachine(context.Background(), banco, "287d", evalOptions{Now: agora})
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	printEval(ev, false, agora, &out)
	for _, trecho := range []string{
		"ATENÇÃO: catálogo msrc sincronizado com sucesso pela última vez há 3 dias",
		"ATENÇÃO: catálogo terceiros ainda sem nenhuma sincronização bem-sucedida",
	} {
		if !strings.Contains(out.String(), trecho) {
			t.Errorf("faltou %q em:\n%s", trecho, out.String())
		}
	}
	if strings.Contains(out.String(), "catálogo kev") {
		t.Errorf("o KEV está em dia e não deveria aparecer:\n%s", out.String())
	}
	if len(catalogSourcesFor("debian")) != 0 || !slices.Equal(catalogSourcesFor("ubuntu"), []string{"ubuntu", "kev"}) {
		t.Error("fontes por SO")
	}
}
