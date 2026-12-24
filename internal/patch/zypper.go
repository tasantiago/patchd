package patch

import (
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/version"
	"github.com/tasantiago/patchd/internal/zypper"
)

// O que falta num openSUSE ou num SUSE, das respostas do zypper (internal/zypper). Só a lista de pacotes de cada aviso não sai em XML: vem em texto.

// rpmPackage: um pacote instalado; o que fica em várias versões (o núcleo) vale pela mais nova.
type rpmPackage struct{ name, evr, arch string }

// rpmListFormat: o nome, a versão ([época:]versão-release) e a arquitetura.
const rpmListFormat = "%{NAME}\t%{EVR}\t%{ARCH}\n"

// readRPMList: os pacotes instalados pelo nome, e pelo nome com a arquitetura ("curl.x86_64"), que é como os avisos os citam.
func readRPMList(out []byte) map[string]rpmPackage {
	list := map[string]rpmPackage{}
	for line := range strings.Lines(string(out)) {
		f := strings.Split(strings.TrimRight(line, "\r\n"), "\t")
		if len(f) != 3 || f[0] == "gpg-pubkey" {
			continue
		}
		p := rpmPackage{f[0], f[1], f[2]}
		for _, k := range []string{p.name, p.name + "." + p.arch} {
			if old, ok := list[k]; ok {
				if c, err := version.CompareRPM(p.evr, old.evr); err != nil || c <= 0 {
					continue
				}
			}
			list[k] = p
		}
	}
	return list
}

// patchNeed: um aviso pede este pacote pelo menos nesta versão. O nome vem com a arquitetura, ou sem ela.
type patchNeed struct{ pkg, evr string }

// parsePatchNeeds lê o "zypper info -t patch": os pacotes que cada aviso corrige.
//
//	Information for patch openSUSE-Leap-16.0-1052:
//	Conflicts   : [18]
//	    curl.x86_64 < 8.14.1-160000.7.1
//
// O que tem prefixo (srcpackage:, pattern:) não é pacote instalado.
func parsePatchNeeds(text string) map[string][]patchNeed {
	out := map[string][]patchNeed{}
	patch, list := "", false
	for line := range strings.Lines(text) {
		line = strings.TrimRight(line, "\r\n")
		if name, ok := strings.CutPrefix(line, "Information for patch "); ok {
			patch, list = strings.TrimSuffix(name, ":"), false
			continue
		}
		if patch == "" || strings.TrimSpace(line) == "" {
			continue
		}
		if !strings.HasPrefix(line, " ") {
			label, rest, _ := strings.Cut(line, ":")
			list = strings.TrimSpace(label) == "Conflicts"
			line = rest // um pacote só vem na mesma linha
		}
		if !list {
			continue
		}
		if name, evr, ok := strings.Cut(strings.TrimSpace(line), " < "); ok && !strings.ContainsAny(name, ": ") {
			out[patch] = append(out[patch], patchNeed{name, strings.TrimSpace(evr)})
		}
	}
	return out
}

// zypperKind: a categoria do aviso, com os nomes do dnf.
func zypperKind(category string) string {
	switch category {
	case "security":
		return "security"
	case "recommended":
		return "bugfix"
	}
	return "enhancement"
}

// zypperMissingFrom junta os avisos (cada um com os pacotes deste computador que ele corrige) e as atualizações sem aviso nenhum, as dos repositórios
// de fora e as do Tumbleweed.
func zypperMissingFrom(patches, packages zypper.Reply, needs map[string][]patchNeed, installed map[string]rpmPackage) []protocol.MissingUpdate {
	out := []protocol.MissingUpdate{}
	best := map[string]string{} // a maior correção de cada pacote
	for _, u := range slices.Concat(patches.Updates, patches.Blocked) {
		if u.Kind != "patch" {
			continue
		}
		m := protocol.MissingUpdate{ID: u.Name, Classification: zypperKind(u.Category), Severity: u.Severity, Type: "software", Source: SourceZypper}
		if m.Severity == "unspecified" || m.Severity == "none" {
			m.Severity = ""
		}
		if t, err := strconv.ParseInt(u.Issued.Time, 10, 64); err == nil && t > 0 {
			m.ReleasedAt = time.Unix(t, 0).UTC().Format(time.DateOnly)
		}
		for _, i := range u.Issues {
			if i.Type == "cve" && cveID.MatchString(i.ID) && !slices.Contains(m.CVEs, i.ID) {
				m.CVEs = append(m.CVEs, i.ID)
			}
		}
		seen := map[string]bool{}
		for _, n := range needs[u.Name] {
			p, ok := installed[n.pkg]
			if !ok || seen[p.name] {
				continue
			}
			if c, err := version.CompareRPM(p.evr, n.evr); err != nil || c >= 0 {
				continue
			}
			seen[p.name] = true
			m.Package, m.InstalledVersion, m.FixedVersion, m.Arch = p.name, p.evr, n.evr, p.arch
			m.Title = p.name + "-" + n.evr + "." + p.arch
			out = append(out, m)
			if c, err := version.CompareRPM(n.evr, best[p.name]); best[p.name] == "" || err == nil && c > 0 {
				best[p.name] = n.evr
			}
		}
	}
	for _, u := range packages.Updates {
		if u.Kind != "package" {
			continue
		}
		if b := best[u.Name]; b != "" {
			if c, err := version.CompareRPM(u.Edition, b); err != nil || c <= 0 { // já contada, no aviso
				continue
			}
		}
		out = append(out, protocol.MissingUpdate{ID: u.Name, Title: u.Name, Classification: "update", Type: "software", Source: SourceZypper,
			Package: u.Name, InstalledVersion: u.Old, FixedVersion: u.Edition, Arch: u.Arch})
	}
	return out
}

// snapshotRelease: a distribuição que se publica inteira, por dia (o Tumbleweed, o MicroOS): VERSION_ID="20261223". Nela não há avisos: o que falta é
// a diferença para o dia de hoje.
func snapshotRelease(versionID string) bool {
	_, err := time.Parse("20060102", versionID)
	return err == nil
}
