package compliance

import (
	"maps"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/catalog/kev"
	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/version"
)

func dia(y int, m time.Month, d int) time.Time { return time.Date(y, m, d, 0, 0, 0, 0, time.UTC) }

func deb(name, ver, src, srcVer string) protocol.Software {
	return protocol.Software{Name: name, Version: ver, SourcePackage: src, SourcePackageVersion: srcVer, Scope: "machine"}
}

// O inventário da VM do laboratório (Ubuntu 26.04, 04/10/2026), reduzido: os binários do
// kernel das duas versões instaladas, mais openssl, libxpm e curl.
func inventarioVM() []protocol.Software {
	return []protocol.Software{
		deb("linux-headers-7.0.0-14-generic", "7.0.0-14.14", "linux", "7.0.0-14.14"),
		deb("linux-modules-7.0.0-14-generic", "7.0.0-14.14", "linux", "7.0.0-14.14"),
		deb("linux-headers-7.0.0-34-generic", "7.0.0-34.34", "linux", "7.0.0-34.34"),
		deb("linux-modules-7.0.0-34-generic", "7.0.0-34.34", "linux", "7.0.0-34.34"),
		deb("linux-libc-dev", "7.0.0-34.34", "linux", "7.0.0-34.34"),
		deb("linux-image-7.0.0-14-generic", "7.0.0-14.14", "linux-signed", "7.0.0-14.14"),
		deb("linux-image-7.0.0-34-generic", "7.0.0-34.34", "linux-signed", "7.0.0-34.34"),
		deb("linux-image-generic-hwe-26.04", "7.0.0-34.34", "linux-meta", "7.0.0-34.34"),
		deb("libssl3t64", "3.5.5-1ubuntu3.7", "openssl", "3.5.5-1ubuntu3.7"),
		deb("openssl", "3.5.5-1ubuntu3.7", "openssl", "3.5.5-1ubuntu3.7"),
		deb("libxpm4", "1:3.5.17-1ubuntu0.26.04.2", "libxpm", "1:3.5.17-1ubuntu0.26.04.2"),
		deb("curl", "8.18.0-1ubuntu2.7", "curl", "8.18.0-1ubuntu2.7"),
		deb("libcurl4t64", "8.18.0-1ubuntu2.7", "curl", "8.18.0-1ubuntu2.7"),
		{Name: "sem-fonte", Version: "1.0", Scope: "machine"},
	}
}

func TestEvaluateUbuntu(t *testing.T) {
	avisos := []Advisory{
		{ID: "USN-8847-1", Source: "openssl", Fixed: "3.5.5-1ubuntu3.6", Published: dia(2026, 9, 29)},
		{ID: "USN-8861-1", Source: "openssl", Fixed: "3.5.5-1ubuntu3.7", Published: dia(2026, 10, 1)},
		// A época vem na versão da correção e na instalada: igual, nada pendente.
		{ID: "USN-8862-1", Source: "libxpm", Fixed: "1:3.5.17-1ubuntu0.26.04.2", Published: dia(2026, 10, 1)},
		// Corrigido na versão do kernel em execução: o 7.0.0-14 instalado não pode contar.
		{ID: "USN-8816-1", Source: "linux", Fixed: "7.0.0-34.34", Published: dia(2026, 9, 24), KEV: []string{"CVE-2025-39964"}},
		// Dois avisos novos do curl, um com CVE no KEV.
		{ID: "USN-9001-1", Source: "curl", Fixed: "8.18.0-1ubuntu2.8", Published: dia(2026, 10, 5)},
		{ID: "USN-9002-1", Source: "curl", Fixed: "8.18.0-1ubuntu2.10", Published: dia(2026, 10, 6), KEV: []string{"CVE-2026-9999"}},
	}
	r := EvaluateLinux(version.Dpkg, inventarioVM(), "7.0.0-34-generic", avisos)

	if r.Kernel.Source != "linux" || r.Kernel.Version != "7.0.0-34.34" || !slices.Equal(r.Kernel.Older, []string{"7.0.0-14.14"}) || len(r.Kernel.Newer) != 0 {
		t.Errorf("kernel: %+v", r.Kernel)
	}
	if len(r.Findings) != 1 {
		t.Fatalf("só o curl está pendente: %+v", r.Findings)
	}
	f := r.Findings[0]
	// O alvo é a maior correção pela regra do dpkg: ubuntu2.10 > ubuntu2.8 (em texto, seria o contrário).
	if f.Source != "curl" || f.Target != "8.18.0-1ubuntu2.10" || len(f.Advisories) != 2 || f.Advisories[0].ID != "USN-9002-1" ||
		!f.Exploited() || !slices.Equal(f.Binaries, []string{"curl", "libcurl4t64"}) {
		t.Errorf("curl: %+v", f)
	}
	// linux (só a versão em execução), linux-signed, linux-meta, openssl, libxpm e curl.
	if r.Sources != 6 || len(r.Invalid) != 0 {
		t.Errorf("fontes avaliadas: %d, inválidas %v", r.Sources, r.Invalid)
	}

	// Rodando o kernel velho: o novo vira reboot pendente, e o velho fica pendente da USN.
	r = EvaluateLinux(version.Dpkg, inventarioVM(), "7.0.0-14-generic", avisos)
	if r.Kernel.Version != "7.0.0-14.14" || !slices.Equal(r.Kernel.Newer, []string{"7.0.0-34.34"}) {
		t.Errorf("kernel velho em execução: %+v", r.Kernel)
	}
	var kernel *Finding
	for i := range r.Findings {
		if r.Findings[i].Source == "linux" {
			kernel = &r.Findings[i]
		}
	}
	if kernel == nil || kernel.Installed != "7.0.0-14.14" || !kernel.Exploited() || len(r.Findings) != 2 {
		t.Errorf("o kernel em execução fica pendente da USN com CVE explorada: %+v", r.Findings)
	}

	// Kernel não identificado (sem o linux-modules do kernel informado): todas as versões contam.
	r = EvaluateLinux(version.Dpkg, inventarioVM(), "6.8.0-1-generic", avisos)
	if r.Kernel.Source != "" {
		t.Errorf("kernel desconhecido: %+v", r.Kernel)
	}
	var linux []string
	for _, f := range r.Findings {
		if f.Source == "linux" {
			linux = append(linux, f.Installed)
		}
	}
	if !slices.Equal(linux, []string{"7.0.0-14.14"}) {
		t.Errorf("sem kernel identificado, o 7.0.0-14 aparece: %v", linux)
	}
}

func TestEvaluateFedora(t *testing.T) {
	rpm := func(name, ver, srcVer, src string) protocol.Software {
		return protocol.Software{Name: name, Version: ver, SourcePackage: src, SourcePackageVersion: srcVer, Scope: "machine"}
	}
	sw := []protocol.Software{
		rpm("kernel-core", "7.2.5-200.fc44", "7.2.5-200.fc44", "kernel"),
		rpm("kernel-core", "7.2.7-200.fc44", "7.2.7-200.fc44", "kernel"),
		// A época está no binário, não no SOURCERPM.
		rpm("openssl-libs", "1:3.5.8-1.fc44", "3.5.8-1.fc44", "openssl"),
		rpm("chromium", "152.0.7977.75-1.fc44", "152.0.7977.75-1.fc44", "chromium"),
	}
	avisos := []Advisory{
		{ID: "FEDORA-K", Source: "kernel", Fixed: "0:7.2.7-200.fc44", Published: dia(2026, 9, 23)},
		{ID: "FEDORA-O1", Source: "openssl", Fixed: "1:3.5.8-1.fc44", Published: dia(2026, 9, 2)},
		{ID: "FEDORA-O2", Source: "openssl", Fixed: "1:3.5.9-1.fc44", Published: dia(2026, 10, 3)},
		{ID: "FEDORA-C1", Source: "chromium", Fixed: "0:153.0.8010.36-1.fc44", Published: dia(2026, 9, 10)},
	}
	r := EvaluateLinux(version.RPM, sw, "7.2.5-200.fc44.x86_64", avisos)
	if r.Kernel.Source != "kernel" || r.Kernel.Version != "0:7.2.5-200.fc44" || !slices.Equal(r.Kernel.Newer, []string{"0:7.2.7-200.fc44"}) {
		t.Errorf("kernel: %+v", r.Kernel)
	}
	got := map[string]Finding{}
	for _, f := range r.Findings {
		got[f.Source] = f
	}
	if f := got["openssl"]; len(f.Advisories) != 1 || f.Advisories[0].ID != "FEDORA-O2" || f.Installed != "1:3.5.8-1.fc44" {
		t.Errorf("openssl (sem a época, o FEDORA-O1 pareceria pendente): %+v", f)
	}
	if f := got["kernel"]; f.Installed != "0:7.2.5-200.fc44" || f.Target != "0:7.2.7-200.fc44" {
		t.Errorf("kernel em execução pendente: %+v", f)
	}
	if _, ok := got["chromium"]; !ok {
		t.Error("chromium pendente")
	}
}

func TestInferFedoraKEV(t *testing.T) {
	avisos := []Advisory{
		{ID: "K1", Source: "kernel", Published: dia(2026, 9, 13)},
		{ID: "K2", Source: "kernel", Published: dia(2026, 9, 23)},
		{ID: "K3", Source: "kernel", Published: dia(2026, 10, 1)},
		{ID: "C1", Source: "chromium", Published: dia(2026, 9, 10), KEV: []string{"CVE-2026-85046"}},
		{ID: "C2", Source: "chromium", Published: dia(2026, 9, 20)},
	}
	vulns := []kev.Vuln{
		{CVE: "CVE-2025-39964", Vendor: "Linux", Product: "Kernel", Added: dia(2026, 9, 18)},      // → K2
		{CVE: "CVE-2022-0995", Vendor: "Linux", Product: "Kernel", Added: dia(2026, 8, 26)},       // antiga: nada
		{CVE: "CVE-2026-85046", Vendor: "Google", Product: "Chromium V8", Added: dia(2026, 9, 4)}, // citada no C1: nada
		{CVE: "CVE-2026-87491", Vendor: "Google", Product: "Chromium V8", Added: dia(2026, 9, 9)}, // → C1
		{CVE: "CVE-2026-88779", Vendor: "Citrix", Product: "NetScaler", Added: dia(2026, 10, 4)},  // sem pacote
	}
	InferFedoraKEV(avisos, vulns)
	quer := map[string][]string{"K2": {"CVE-2025-39964"}, "C1": {"CVE-2026-87491"}}
	for _, a := range avisos {
		if !slices.Equal(a.Inferred, quer[a.ID]) {
			t.Errorf("%s: inferidas %v, esperado %v", a.ID, a.Inferred, quer[a.ID])
		}
	}
	if !OldForKEV("CVE-2022-0995", dia(2026, 8, 26)) || OldForKEV("CVE-2025-39964", dia(2026, 9, 18)) || OldForKEV("X", dia(2026, 1, 1)) {
		t.Error("regra da CVE antiga")
	}
}

func TestEcossistemas(t *testing.T) {
	conhecidos := []string{"Ubuntu:24.04:LTS", "Ubuntu:26.04:LTS", "Ubuntu:25.10", "Ubuntu:Pro:20.04:LTS"}
	for v, quer := range map[string]string{"26.04": "Ubuntu:26.04:LTS", "25.10": "Ubuntu:25.10", "20.04": "", "22.04": ""} {
		got, ok := UbuntuEcosystem(v, conhecidos)
		if got != quer || ok != (quer != "") {
			t.Errorf("%s: %q %t", v, got, ok)
		}
	}
	if r, ok := FedoraRelease("44", []string{"F43", "F44"}); r != "F44" || !ok {
		t.Errorf("F44: %s %t", r, ok)
	}
	if _, ok := FedoraRelease("42", []string{"F43", "F44"}); ok {
		t.Error("F42 fora do catálogo")
	}
}

// O Debian 12 pela busca do apt: o apt não dá o aviso nem a CVE, e diz a versão de cada binário.
func TestEvaluateOwnSearchDebian(t *testing.T) {
	inv := []protocol.Software{
		deb("util-linux", "2.38.1-5+deb12u1", "util-linux", "2.38.1-5+deb12u1"),
		deb("mount", "2.38.1-5+deb12u1", "util-linux", "2.38.1-5+deb12u1"),
		deb("bsdutils", "1:2.38.1-5+deb12u1", "util-linux", "2.38.1-5+deb12u1"), // a versão própria, com época
		{Name: "libc6", Version: "2.36-9+deb12u8", Arch: "amd64", SourcePackage: "glibc", SourcePackageVersion: "2.36-9+deb12u8"},
		{Name: "libc6", Version: "2.36-9+deb12u8", Arch: "i386", SourcePackage: "glibc", SourcePackageVersion: "2.36-9+deb12u8"},
		deb("libxml2", "2.9.14+dfsg-1.3~deb12u1+b2", "libxml2", "2.9.14+dfsg-1.3~deb12u1"), // recompilado: é a mesma fonte
		deb("curl", "7.88.1-10+deb12u12", "curl", "7.88.1-10+deb12u12"),
		deb("tzdata", "2024a-0+deb12u1", "tzdata", "2024a-0+deb12u1"),
		deb("linux-image-6.1.0-28-amd64", "6.1.119-1", "linux-signed-amd64", "6.1.119+1"),
		deb("linux-image-amd64", "6.1.119-1", "linux-signed-amd64", "6.1.119+1"),
	}
	seg := func(pkg, de, para string) protocol.MissingUpdate {
		return protocol.MissingUpdate{ID: pkg, Title: pkg, Package: pkg, InstalledVersion: de, FixedVersion: para, Classification: "security", Source: "apt"}
	}
	comum := seg("tzdata", "2024a-0+deb12u1", "2024b-0+deb12u1")
	comum.Classification = "update"
	r := EvaluateOwnSearch(version.Dpkg, inv, "6.1.0-28-amd64", protocol.ScanResult{Missing: []protocol.MissingUpdate{
		seg("bsdutils", "1:2.38.1-5+deb12u1", "1:2.38.1-5+deb12u3"),
		seg("util-linux", "2.38.1-5+deb12u1", "2.38.1-5+deb12u3"),
		seg("mount", "2.38.1-5+deb12u1", "2.38.1-5+deb12u3"),
		seg("libc6:i386", "2.36-9+deb12u8", "2.36-9+deb12u10"),
		seg("libc6", "2.36-9+deb12u8", "2.36-9+deb12u10"),
		seg("libxml2", "2.9.14+dfsg-1.3~deb12u1+b2", "2.9.14+dfsg-1.3~deb12u2"),
		seg("linux-image-amd64", "6.1.119-1", "6.1.128-1"),
		seg("linux-image-6.1.0-31-amd64", "", "6.1.128-1"),     // pacote novo: vem com o linux-image-amd64
		seg("curl", "7.88.1-10+deb12u8", "7.88.1-10+deb12u12"), // atualizado depois da busca
		comum,
	}}, map[string]bool{"CVE-2026-1111": true}, nil)

	type item struct{ fonte, instalada, alvo, pacotes string }
	quer := []item{
		{"bsdutils", "1:2.38.1-5+deb12u1", "1:2.38.1-5+deb12u3", "bsdutils"},
		{"glibc", "2.36-9+deb12u8", "2.36-9+deb12u10", "libc6:i386 libc6"},
		{"libxml2", "2.9.14+dfsg-1.3~deb12u1+b2", "2.9.14+dfsg-1.3~deb12u2", "libxml2"},
		{"linux-image-amd64", "6.1.119-1", "6.1.128-1", "linux-image-amd64"},
		{"util-linux", "2.38.1-5+deb12u1", "2.38.1-5+deb12u3", "util-linux mount"},
	}
	var veio []item
	for _, f := range r.Findings {
		veio = append(veio, item{f.Source, f.Installed, f.Target, strings.Join(f.Binaries, " ")})
		if len(f.Advisories) != 1 || f.Advisories[0].ID != OwnSearch || f.Exploited() {
			t.Errorf("%s: %+v", f.Source, f.Advisories)
		}
	}
	if !slices.Equal(veio, quer) {
		t.Errorf("veio     %v\nesperado %v", veio, quer)
	}
	if r.Kernel.Source != "linux-signed-amd64" || r.Kernel.Version != "6.1.119+1" || len(r.Kernel.Newer) != 0 || r.Sources != 6 {
		t.Errorf("kernel e fontes: %+v %d", r.Kernel, r.Sources)
	}

	// Depois da atualização, antes de reiniciar: o kernel novo está instalado, e o antigo é o que roda.
	inv = append(inv, deb("linux-image-6.1.0-31-amd64", "6.1.128-1", "linux-signed-amd64", "6.1.128+1"))
	if r = EvaluateOwnSearch(version.Dpkg, inv, "6.1.0-28-amd64", protocol.ScanResult{}, nil, nil); len(r.Findings) != 0 || !slices.Equal(r.Kernel.Newer, []string{"6.1.128+1"}) {
		t.Errorf("kernel novo à espera do reinício: %+v", r)
	}
}

// O Kali e o Deepin não têm um repositório só de segurança: contam todas as atualizações, com outro nome. Antes, a máquina parecia em dia.
func TestEvaluateOwnSearchSemRepositorioDeSeguranca(t *testing.T) {
	inv := []protocol.Software{deb("curl", "8.17.0-2", "curl", "8.17.0-2"), deb("tzdata", "2026b-1", "tzdata", "2026b-1")}
	falta := []protocol.MissingUpdate{{ID: "curl", Package: "curl", InstalledVersion: "8.17.0-2", FixedVersion: "8.17.0-3", Classification: "update", Source: "apt"},
		{ID: "novo", Package: "novo", FixedVersion: "1.0-1", Classification: "update", Source: "apt"}}
	if r := EvaluateOwnSearch(version.Dpkg, inv, "", protocol.ScanResult{Missing: falta}, nil, nil); len(r.Findings) != 0 {
		t.Errorf("com o repositório de segurança, a atualização comum não conta: %+v", r.Findings)
	}
	r := EvaluateOwnSearch(version.Dpkg, inv, "", protocol.ScanResult{Missing: falta, NoSecurityRepo: true}, nil, nil)
	if len(r.Findings) != 1 || r.Findings[0].Source != "curl" || r.Findings[0].Target != "8.17.0-3" || r.Findings[0].Advisories[0].ID != AnyUpdate {
		t.Errorf("%+v", r.Findings)
	}
}

// O apt diz o que falta; os avisos que a distribuição publicou dizem por quê: o número, as CVEs e o que já é explorado.
func TestEvaluateOwnSearchComOsAvisosPublicados(t *testing.T) {
	inv := []protocol.Software{
		deb("curl", "7.88.1-10+deb12u8", "curl", "7.88.1-10+deb12u8"),
		deb("libcurl4", "7.88.1-10+deb12u8", "curl", "7.88.1-10+deb12u8"),
		deb("openssl", "3.0.15-1~deb12u1", "openssl", "3.0.15-1~deb12u1"),
		deb("bsdutils", "1:2.38.1-5+deb12u1", "util-linux", "2.38.1-5+deb12u1"),
		deb("linux-image-amd64", "6.1.119-1", "linux-signed-amd64", "6.1.119+1"),
		deb("libxml2", "2.9.14+dfsg-1.3~deb12u1+b2", "libxml2", "2.9.14+dfsg-1.3~deb12u1"),
	}
	falta := func(pkg, para string) protocol.MissingUpdate {
		return protocol.MissingUpdate{ID: pkg, Package: pkg, FixedVersion: para, Classification: "security", Source: "apt"}
	}
	busca := protocol.ScanResult{Source: "apt", Missing: []protocol.MissingUpdate{falta("curl", "7.88.1-10+deb12u12"), falta("libcurl4", "7.88.1-10+deb12u12"), falta("openssl", "3.0.16-1~deb12u1"),
		falta("bsdutils", "1:2.38.1-5+deb12u3"), falta("linux-image-amd64", "6.1.128-1"), falta("libxml2", "2.9.14+dfsg-1.3~deb12u2")}}
	aviso := func(id, fonte, corrige string, exploradas ...string) Advisory {
		return Advisory{ID: id, Source: fonte, Fixed: corrige, CVEs: append([]string{"CVE-2026-1"}, exploradas...), KEV: exploradas}
	}
	r := EvaluateOwnSearch(version.Dpkg, inv, "", busca, nil, []Advisory{
		aviso("DSA-1-1", "curl", "7.88.1-10+deb12u5"),  // já corrigido
		aviso("DSA-2-1", "curl", "7.88.1-10+deb12u10"), // resolvido no caminho
		aviso("DSA-3-1", "curl", "7.88.1-10+deb12u12", "CVE-2026-9"),
		aviso("DSA-4-1", "curl", "7.88.1-10+deb12u14"), // o repositório desta máquina ainda não tem
		aviso("DLA-5-1", "util-linux", "2.38.1-5+deb12u3"),
		aviso("DSA-6-1", "linux", "6.1.119-1"), // o que já está instalado
		aviso("DSA-7-1", "linux", "6.1.128-1"),
		aviso("DSA-8-1", "libxml2", "2.9.14+dfsg-1.3~deb12u2"),
	})
	veio := map[string]string{}
	for _, f := range r.Findings {
		var ids []string
		for _, a := range f.Advisories {
			ids = append(ids, a.ID)
		}
		slices.Sort(ids)
		veio[f.Source] = strings.Join(ids, " ") + map[bool]string{true: " (explorada)"}[f.Exploited()]
	}
	quer := map[string]string{"curl": "DSA-2-1 DSA-3-1 (explorada)", "openssl": OwnSearch, "bsdutils": "DLA-5-1", "linux-image-amd64": "DSA-7-1", "libxml2": "DSA-8-1"}
	if !maps.Equal(veio, quer) {
		t.Errorf("veio     %v\nesperado %v", veio, quer)
	}
	if r.Findings[0].Source != "curl" {
		t.Errorf("a explorada vem primeiro: %s", r.Findings[0].Source)
	}
	if s := AdvisorySources(append(inv, deb("linux-image-generic-hwe-24.04", "6.14.0-37.37~24.04.1", "linux-meta-hwe-6.14", "6.14.0-37.37~24.04.1"), protocol.Software{Name: "do-snap"})); !slices.Equal(s,
		[]string{"curl", "openssl", "util-linux", "linux", "libxml2", "linux-hwe-6.14"}) {
		t.Errorf("fontes: %q", s)
	}
}

// No SUSE, o pacote do núcleo não tem o nome do que roda: o 6.4.0-150600.23.100-default é do kernel-default 6.4.0-150600.23.100.1, e o do mínimo leva
// ainda o número dele próprio.
func TestNucleoDoSUSE(t *testing.T) {
	rpm := func(name, ver string) protocol.Software {
		return protocol.Software{Name: name, Version: ver, SourcePackage: name, SourcePackageVersion: ver}
	}
	for _, c := range []struct {
		roda    string
		sw      []protocol.Software
		fonte   string
		versao  string
		novos   []string
		antigos []string
	}{
		{"6.4.0-150600.23.100-default", []protocol.Software{rpm("kernel-default", "6.4.0-150600.23.92.1"), rpm("kernel-default", "6.4.0-150600.23.100.1"), rpm("kernel-default", "6.4.0-150600.23.103.1")},
			"kernel-default", "0:6.4.0-150600.23.100.1", []string{"0:6.4.0-150600.23.103.1"}, []string{"0:6.4.0-150600.23.92.1"}},
		{"6.12.0-160000.42-default", []protocol.Software{rpm("kernel-default-base", "6.12.0-160000.42.1.160000.2.36")}, "kernel-default-base", "0:6.12.0-160000.42.1.160000.2.36", nil, nil},
		{"7.3.10-1-default", []protocol.Software{rpm("kernel-default-base", "7.3.10-1.1.37.7")}, "kernel-default-base", "0:7.3.10-1.1.37.7", nil, nil},
		{"6.4.0-150600.23.10-default", []protocol.Software{rpm("kernel-default", "6.4.0-150600.23.100.1")}, "", "", nil, nil}, // o 23.10 não é o 23.100
		{"6.4.0-150600.23.100-rt", []protocol.Software{rpm("kernel-default", "6.4.0-150600.23.100.1")}, "", "", nil, nil},
	} {
		k := EvaluateLinux(version.RPM, c.sw, c.roda, nil).Kernel
		if k.Source != c.fonte || k.Version != c.versao || !slices.Equal(k.Newer, c.novos) || !slices.Equal(k.Older, c.antigos) {
			t.Errorf("%s: %+v", c.roda, k)
		}
	}
}

// O Rocky 9 pela busca do dnf: um aviso por linha, com a severidade e, quando deu para ler, as CVEs.
func TestEvaluateOwnSearchRocky(t *testing.T) {
	rpm := func(name, ver, src, srcVer string) protocol.Software {
		return protocol.Software{Name: name, Version: ver, SourcePackage: src, SourcePackageVersion: srcVer}
	}
	inv := []protocol.Software{
		rpm("openssl", "1:3.0.7-24.el9", "openssl", "3.0.7-24.el9"),
		rpm("openssl-libs", "1:3.0.7-24.el9", "openssl", "3.0.7-24.el9"),
		rpm("xz-libs", "5.2.5-8.el9_0", "xz", "5.2.5-8.el9_0"),
		rpm("perl-libs", "4:5.32.1-480.el9", "perl", "5.32.1-480.el9"),
		rpm("perl-Errno", "1.30-480.el9", "perl", "5.32.1-480.el9"),
		rpm("vim-minimal", "2:8.2.2637-20.el9_1", "vim", "8.2.2637-20.el9_1"),
		rpm("kernel-core", "5.14.0-427.el9", "kernel", "5.14.0-427.el9"),
		rpm("kernel-core", "5.14.0-503.el9", "kernel", "5.14.0-503.el9"),
	}
	seg := func(id, pkg, para, sev, dia string, cves ...string) protocol.MissingUpdate {
		return protocol.MissingUpdate{ID: id, Title: pkg + "-" + para + ".x86_64", Package: pkg, FixedVersion: para, Classification: "security", Severity: sev, ReleasedAt: dia, CVEs: cves, Source: "dnf"}
	}
	missing := []protocol.MissingUpdate{
		seg("RLSA-2026:10", "openssl-libs", "1:3.0.7-27.el9", "Moderate", "2026-10-01", "CVE-2026-10"),
		seg("RLSA-2026:30", "openssl-libs", "1:3.2.2-6.el9", "Low", "2026-12-01"),
		seg("RLSA-2026:30", "openssl", "1:3.2.2-6.el9", "Low", "2026-12-01"),
		seg("RLSA-2026:20", "xz-libs", "5.2.5-8.el9_9.1", "Important", ""),
		seg("RLSA-2026:40", "perl-libs", "4:5.32.1-481.el9", "Moderate", ""),
		seg("RLSA-2026:40", "perl-Errno", "1.30-481.el9", "Moderate", ""),
		seg("RLSA-2026:50", "vim-minimal", "2:8.2.2637-22.el9", "Low", "", "CVE-2026-50", "CVE-2026-51"),
		seg("RLSA-2026:60", "kernel-core", "5.14.0-503.el9", "Critical", ""), // já instalado, à espera do reinício
		seg("RLSA-2026:70", "nao-instalado", "1.0-1.el9", "Critical", ""),
	}
	r := EvaluateOwnSearch(version.RPM, inv, "5.14.0-427.el9.x86_64", protocol.ScanResult{Missing: missing}, map[string]bool{"CVE-2026-51": true}, nil)
	var veio []string
	for _, f := range r.Findings {
		var avisos []string
		for _, a := range f.Advisories {
			avisos = append(avisos, a.ID+"/"+a.Severity)
		}
		veio = append(veio, f.Source+" "+f.Target+" ("+strings.Join(f.Binaries, ",")+") "+strings.Join(avisos, " "))
	}
	quer := []string{ // a explorada, e depois da mais grave para a mais leve
		"vim 2:8.2.2637-22.el9 (vim-minimal) RLSA-2026:50/Low",
		"xz 5.2.5-8.el9_9.1 (xz-libs) RLSA-2026:20/Important",
		"openssl 1:3.2.2-6.el9 (openssl-libs,openssl) RLSA-2026:10/Moderate RLSA-2026:30/Low",
		"perl 4:5.32.1-481.el9 (perl-libs) RLSA-2026:40/Moderate",
		"perl-Errno 1.30-481.el9 (perl-Errno) RLSA-2026:40/Moderate",
	}
	if !slices.Equal(veio, quer) {
		t.Errorf("veio\n%s\nesperado\n%s", strings.Join(veio, "\n"), strings.Join(quer, "\n"))
	}
	if f := r.Findings[0]; !slices.Equal(f.Advisories[0].KEV, []string{"CVE-2026-51"}) || !f.Exploited() {
		t.Errorf("explorada: %+v", f)
	}
	if a := r.Findings[2].Advisories[0]; !a.Published.Equal(dia(2026, 10, 1)) || a.Fixed != "1:3.0.7-27.el9" {
		t.Errorf("a data e a versão do aviso: %+v", a)
	}
	if r.Kernel.Version != "0:5.14.0-427.el9" || !slices.Equal(r.Kernel.Newer, []string{"0:5.14.0-503.el9"}) {
		t.Errorf("kernel: %+v", r.Kernel)
	}
}
