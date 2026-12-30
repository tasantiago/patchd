package compliance

import (
	"cmp"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/tasantiago/patchd/internal/catalog/kev"
	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/version"
)

// Advisory é um aviso de segurança da distribuição que corrige um pacote fonte: uma USN
// (Ubuntu) ou um update do Bodhi (Fedora).
type Advisory struct {
	ID        string    // USN-8861-1, FEDORA-2026-35b989661c
	Source    string    // pacote fonte
	Fixed     string    // versão da correção, no esquema da distribuição (rpm: época:versão-release)
	Published time.Time // Ubuntu: publicação da USN; Fedora: entrada em stable
	Severity  string    // Ubuntu: maior prioridade entre as CVEs; Fedora: severidade do update
	CVEs      []string
	KEV       []string // CVEs do aviso que estão no KEV (confirmado)
	Inferred  []string // Fedora: CVEs do KEV ligadas ao update por inferência (kev.FedoraRules)
	Partial   bool     // Fedora: a lista de CVEs veio cortada
}

// Finding é um pacote fonte instalado abaixo de pelo menos uma correção.
type Finding struct {
	Source     string
	Installed  string     // versão do pacote fonte instalada
	Binaries   []string   // binários instalados dessa fonte e versão
	Target     string     // a maior versão de correção entre os avisos pendentes
	Advisories []Advisory // pendentes, do mais novo para o mais antigo
}

// Exploited diz se algum aviso pendente corrige CVE do KEV citada no próprio aviso.
func (f Finding) Exploited() bool {
	return slices.ContainsFunc(f.Advisories, func(a Advisory) bool { return len(a.KEV) > 0 })
}

// InferredExploited diz se algum aviso pendente foi ligado ao KEV por inferência.
func (f Finding) InferredExploited() bool {
	return slices.ContainsFunc(f.Advisories, func(a Advisory) bool { return len(a.Inferred) > 0 })
}

// Kernel descreve o kernel da máquina. Só a versão em execução entra na conformidade: as
// outras versões instaladas viram reinício pendente (mais novas) ou informação (mais velhas).
type Kernel struct {
	Release string   // como o SO informa: 7.0.0-34-generic, 7.2.7-200.fc44.x86_64
	Source  string   // pacote fonte do kernel em execução; vazio se não identificado
	Version string   // versão do pacote fonte em execução
	Newer   []string // versões instaladas mais novas que a em execução: reinício pendente
	Older   []string // versões mais velhas ainda instaladas
}

// LinuxResult é a avaliação de uma máquina Linux contra o catálogo.
type LinuxResult struct {
	Scheme   version.Scheme
	Sources  int // pacotes fonte avaliados
	Kernel   Kernel
	Findings []Finding
	Invalid  []string // versões que não puderam ser comparadas (não entram na conta)
}

// group é uma versão instalada de um pacote fonte, com os binários dela.
type group struct {
	source, version string
	binaries        []string
}

// archSuffix: o sufixo de arquitetura no fim do kernel do Fedora (7.2.7-200.fc44.x86_64).
var archSuffix = regexp.MustCompile(`\.(x86_64|aarch64|i686|ppc64le|s390x|armv7hl)$`)

// EvaluateLinux compara os pacotes fonte instalados com os avisos da distribuição.
//
// Regras (Aula 6.4):
//   - a unidade é o pacote fonte; a versão instalada é a do pacote fonte de cada binário
//     (no rpm, com a época do binário);
//   - um aviso está pendente se a versão instalada é menor que a da correção, pelas regras
//     do esquema (dpkg ou rpm), nunca por ordem de texto;
//   - kernel: só a versão em execução é avaliada. No Ubuntu, a fonte do kernel em execução
//     é a do binário linux-modules-<kernel> (as USNs citam "linux", não "linux-signed");
//     no Fedora, é "kernel" na versão-release do kernel em execução.
func EvaluateLinux(scheme version.Scheme, sw []protocol.Software, kernelRelease string, advisories []Advisory) LinuxResult {
	res := LinuxResult{Scheme: scheme, Kernel: Kernel{Release: kernelRelease}}

	groups := map[[2]string]*group{}
	var order [][2]string
	for _, s := range sw {
		src, ver := installedSource(scheme, s)
		if src == "" || ver == "" {
			continue
		}
		k := [2]string{src, ver}
		g, ok := groups[k]
		if !ok {
			g = &group{source: src, version: ver}
			groups[k] = g
			order = append(order, k)
		}
		g.binaries = append(g.binaries, s.Name)
	}

	// Kernel em execução.
	res.Kernel.Source, res.Kernel.Version = runningKernel(scheme, sw, kernelRelease)
	if res.Kernel.Source != "" {
		for _, k := range order {
			if k[0] != res.Kernel.Source || k[1] == res.Kernel.Version {
				continue
			}
			c, err := version.Compare(scheme, k[1], res.Kernel.Version)
			switch {
			case err != nil:
				res.Invalid = append(res.Invalid, k[0]+" "+k[1])
			case c > 0:
				res.Kernel.Newer = append(res.Kernel.Newer, k[1])
			default:
				res.Kernel.Older = append(res.Kernel.Older, k[1])
			}
			delete(groups, k) // fora da conformidade
		}
	}

	bySource := map[string][]Advisory{}
	for _, a := range advisories {
		bySource[a.Source] = append(bySource[a.Source], a)
	}
	sources := map[string]bool{}
	for _, k := range order {
		g, ok := groups[k]
		if !ok {
			continue
		}
		sources[g.source] = true
		f := Finding{Source: g.source, Installed: g.version, Binaries: g.binaries}
		for _, a := range bySource[g.source] {
			c, err := version.Compare(scheme, g.version, a.Fixed)
			if err != nil {
				res.Invalid = append(res.Invalid, fmt.Sprintf("%s %s × %s %s", g.source, g.version, a.ID, a.Fixed))
				continue
			}
			if c >= 0 {
				continue
			}
			f.Advisories = append(f.Advisories, a)
			if f.Target == "" {
				f.Target = a.Fixed
			} else if t, err := version.Compare(scheme, a.Fixed, f.Target); err == nil && t > 0 {
				f.Target = a.Fixed
			}
		}
		if len(f.Advisories) == 0 {
			continue
		}
		slices.SortFunc(f.Advisories, func(a, b Advisory) int {
			return cmp.Or(b.Published.Compare(a.Published), strings.Compare(a.ID, b.ID))
		})
		res.Findings = append(res.Findings, f)
	}
	res.Sources = len(sources)

	// Explorada confirmada primeiro, depois inferida, depois por quantidade de avisos.
	slices.SortStableFunc(res.Findings, func(a, b Finding) int {
		return cmp.Or(cmp.Compare(exploitRank(a), exploitRank(b)), cmp.Compare(len(b.Advisories), len(a.Advisories)), strings.Compare(a.Source, b.Source))
	})
	return res
}

func exploitRank(f Finding) int {
	switch {
	case f.Exploited():
		return 0
	case f.InferredExploited():
		return 1
	}
	return 2
}

// O nome do aviso quando a busca não dá o número dele, que é o caso do apt. OwnSearch: a correção veio do repositório de segurança. AnyUpdate: a
// distribuição não tem um só de segurança, e pode ser uma atualização comum.
const (
	OwnSearch = "repositório de segurança"
	AnyUpdate = "atualização da distribuição"
)

// EvaluateOwnSearch avalia a máquina pela busca dela mesma (apt, dnf ou zypper), nas distribuições de que o patchd não tem catálogo. Contam só as
// correções de segurança do que está instalado: o pacote novo, que viria junto como dependência, não é pendência, nem o que já foi
// atualizado depois da busca. Onde nenhum repositório é só de segurança (scan.NoSecurityRepo), contam todas as atualizações: não há como saber quais são.
// kevs: as CVEs do KEV, para marcar as exploradas quando a busca diz as CVEs (o dnf e o zypper). known: os avisos que a distribuição publicou para os pacotes desta
// máquina (AdvisorySources). O apt diz o que falta, sem dizer por quê: eles dão o número, as CVEs e as exploradas.
func EvaluateOwnSearch(scheme version.Scheme, sw []protocol.Software, kernelRelease string, scan protocol.ScanResult, kevs map[string]bool, known []Advisory) LinuxResult {
	label := OwnSearch
	if scan.NoSecurityRepo {
		label = AnyUpdate
	}
	res := EvaluateLinux(scheme, sw, kernelRelease, nil) // o kernel em execução e quantas fontes há
	higher := func(a, b string) bool { c, err := version.Compare(scheme, a, b); return err == nil && c > 0 }
	installed := map[string]protocol.Software{}
	for _, s := range sw {
		if store, _ := s.Store(); store != "" { // o firefox do Snap não é o pacote firefox
			continue
		}
		for _, name := range []string{s.Name, s.Name + ":" + s.Arch} { // o apt chama de libc6:i386 o de outra arquitetura
			if old, ok := installed[name]; !ok || higher(s.Version, old.Version) { // o kernel do rpm fica instalado em várias versões
				installed[name] = s
			}
		}
	}
	// O dnf lista um aviso por linha: o pacote com cinco avisos vai para a maior das cinco versões.
	target := map[string]string{}
	pending := make([]protocol.MissingUpdate, 0, len(scan.Missing))
	for _, m := range scan.Missing {
		s, ok := installed[m.Package]
		if !ok || m.Classification != "security" && !scan.NoSecurityRepo || !higher(m.FixedVersion, s.Version) {
			continue
		}
		pending = append(pending, m)
		if target[m.Package] == "" || higher(m.FixedVersion, target[m.Package]) {
			target[m.Package] = m.FixedVersion
		}
	}
	bySource := map[string][]Advisory{}
	for _, a := range known {
		bySource[a.Source] = append(bySource[a.Source], a)
	}
	index := map[[2]string]int{}
	for _, m := range pending {
		s := installed[m.Package]
		k := [2]string{ownItem(scheme, s), target[m.Package]}
		i, ok := index[k]
		if !ok {
			i = len(res.Findings)
			index[k] = i
			res.Findings = append(res.Findings, Finding{Source: k[0], Installed: s.Version, Target: k[1]})
		}
		f := &res.Findings[i]
		if !slices.Contains(f.Binaries, m.Package) {
			f.Binaries = append(f.Binaries, m.Package)
		}
		add := func(a Advisory) {
			if !slices.ContainsFunc(f.Advisories, func(b Advisory) bool { return b.ID == a.ID }) {
				f.Advisories = append(f.Advisories, a)
			}
		}
		if named := published(scheme, s, target[m.Package], bySource); m.ID == m.Package && len(named) > 0 {
			for _, a := range named {
				add(a)
			}
			continue
		}
		a := Advisory{ID: m.ID, Source: k[0], Fixed: m.FixedVersion, Severity: m.Severity, CVEs: m.CVEs}
		if a.ID == m.Package {
			a.ID = label
		}
		if t, err := time.Parse(time.DateOnly, m.ReleasedAt); err == nil {
			a.Published = t
		}
		for _, c := range m.CVEs {
			if kevs[c] {
				a.KEV = append(a.KEV, c)
			}
		}
		add(a)
	}
	for _, f := range res.Findings { // a severidade do item é a do primeiro aviso
		slices.SortFunc(f.Advisories, func(a, b Advisory) int {
			return cmp.Or(cmp.Compare(severityOrder(a.Severity), severityOrder(b.Severity)), b.Published.Compare(a.Published), strings.Compare(a.ID, b.ID))
		})
	}
	slices.SortFunc(res.Findings, func(a, b Finding) int {
		return cmp.Or(cmp.Compare(exploitRank(a), exploitRank(b)), cmp.Compare(severityOrder(a.Advisories[0].Severity), severityOrder(b.Advisories[0].Severity)),
			strings.Compare(a.Source, b.Source), strings.Compare(a.Target, b.Target))
	})
	return res
}

// AdvisorySources: os pacotes fonte com que se procuram os avisos do que está instalado. O pacote que só aponta para o núcleo (linux-meta, no Ubuntu) e
// o assinado (linux-signed-amd64, no Debian) levam o aviso do próprio núcleo.
func AdvisorySources(sw []protocol.Software) []string {
	seen := map[string]bool{}
	out := []string{}
	for _, s := range sw {
		if src := advisorySource(s.SourcePackage); src != "" && !seen[src] {
			seen[src] = true
			out = append(out, src)
		}
	}
	return out
}

func advisorySource(src string) string {
	for _, p := range []string{"linux-meta", "linux-signed"} {
		if rest, ok := strings.CutPrefix(src, p); ok {
			if rest == "-amd64" || rest == "-arm64" || rest == "-i386" { // o do Debian
				rest = ""
			}
			return "linux" + rest
		}
	}
	return src
}

// published: os avisos da distribuição que a atualização de s para target resolve.
func published(scheme version.Scheme, s protocol.Software, target string, bySource map[string][]Advisory) []Advisory {
	src, installed := installedSource(scheme, s)
	own := false // o binário tem numeração própria: a versão que ele vai ter não se compara com a do aviso
	if name := advisorySource(src); name != src {
		src, installed = name, s.Version // o núcleo do Debian: 6.1.119-1 no binário, 6.1.119+1 na fonte do assinado
	} else if c, err := version.Compare(scheme, rebuilt.ReplaceAllString(s.Version, ""), installed); err != nil || c != 0 {
		own = true
	}
	var out []Advisory
	for _, a := range bySource[src] {
		c, err := version.Compare(scheme, installed, a.Fixed)
		if err != nil || c >= 0 {
			continue // já corrigido
		}
		if c, err := version.Compare(scheme, a.Fixed, target); !own && (err != nil || c > 0) {
			continue // a correção que o repositório oferece ainda não chega lá
		}
		out = append(out, a)
	}
	return out
}

// rebuilt: a recompilação de um binário do Debian, sem mudar a fonte (1.2-3+b1).
var rebuilt = regexp.MustCompile(`\+b[0-9]+$`)

// ownItem: a pendência leva o nome da fonte, com todos os binários dela. O binário com versão própria (o bsdutils, do util-linux; o
// fonts-opensymbol, do libreoffice) é um item à parte, com o nome dele: a versão que se aprova vale para todos os pacotes do item.
func ownItem(scheme version.Scheme, s protocol.Software) string {
	src, ver := installedSource(scheme, s)
	own := s.Version
	if scheme == version.Dpkg {
		own = rebuilt.ReplaceAllString(own, "")
	}
	if c, err := version.Compare(scheme, own, ver); src == "" || err != nil || c != 0 {
		return s.Name
	}
	return src
}

// severityOrder: da pior para a mais leve, com os nomes da Red Hat e os do Ubuntu; sem severidade, no fim.
func severityOrder(s string) int {
	if i, ok := map[string]int{"critical": 0, "important": 1, "high": 1, "moderate": 2, "medium": 2, "low": 3, "negligible": 3}[strings.ToLower(s)]; ok {
		return i
	}
	return 4
}

// installedSource devolve o pacote fonte e a versão dele para um binário instalado.
func installedSource(scheme version.Scheme, s protocol.Software) (string, string) {
	if s.SourcePackage == "" || s.SourcePackageVersion == "" {
		return "", ""
	}
	v := s.SourcePackageVersion
	if scheme == version.RPM && !strings.Contains(v, ":") {
		// O SOURCERPM não traz a época; ela vem da versão do binário ("1:3.5.7-2.fc44").
		epoch := "0"
		if e, _, ok := strings.Cut(s.Version, ":"); ok && e != "" {
			epoch = e
		}
		v = epoch + ":" + v
	}
	return s.SourcePackage, v
}

// runningKernel identifica a fonte e a versão do kernel em execução no inventário.
func runningKernel(scheme version.Scheme, sw []protocol.Software, release string) (string, string) {
	if release == "" {
		return "", ""
	}
	switch scheme {
	case version.Dpkg:
		for _, name := range []string{"linux-modules-" + release, "linux-image-" + release} { // o Ubuntu; o Debian não tem os módulos à parte
			for _, s := range sw {
				if s.Name == name {
					return installedSource(scheme, s)
				}
			}
		}
	case version.RPM:
		vr := archSuffix.ReplaceAllString(release, "")
		for _, s := range sw {
			if s.SourcePackage == "kernel" && s.SourcePackageVersion == vr {
				return installedSource(scheme, s)
			}
		}
		// O SUSE leva o tipo do núcleo no nome, e a versão do pacote tem mais números: o 6.4.0-150600.23.100-default é do kernel-default (ou do
		// kernel-default-base) 6.4.0-150600.23.100.1.
		if i := strings.LastIndex(release, "-"); i > 0 {
			for _, s := range sw {
				if name := "kernel" + release[i:]; (s.SourcePackage == name || s.SourcePackage == name+"-base") && strings.HasPrefix(s.SourcePackageVersion, release[:i]+".") {
					return installedSource(scheme, s)
				}
			}
		}
	}
	return "", ""
}

// InferFedoraKEV liga CVEs do KEV aos updates do Fedora que não as citam, pela tabela
// kev.FedoraRules: para cada CVE do KEV de um produto mapeado para o pacote, o primeiro
// update de segurança estável do pacote a partir da inclusão no KEV recebe a CVE como
// inferida. Ficam de fora:
//   - a CVE citada diretamente por algum update da versão (é confirmada, não inferida);
//   - a CVE antiga recém-incluída no KEV (dois anos ou mais entre o ano da CVE e a
//     inclusão): a correção quase certamente já está em qualquer versão em suporte
//     (Aula 6.3: CVE-2022-0995 do kernel, incluída em 2026).
func InferFedoraKEV(advisories []Advisory, kevVulns []kev.Vuln) {
	cited := map[string]bool{}
	byPkg := map[string][]int{}
	for i, a := range advisories {
		for _, c := range a.KEV {
			cited[c] = true
		}
		byPkg[a.Source] = append(byPkg[a.Source], i)
	}
	for _, idx := range byPkg {
		slices.SortFunc(idx, func(x, y int) int {
			return cmp.Or(advisories[x].Published.Compare(advisories[y].Published), strings.Compare(advisories[x].ID, advisories[y].ID))
		})
	}
	for _, v := range kevVulns {
		if cited[v.CVE] || OldForKEV(v.CVE, v.Added) {
			continue
		}
		for _, pkg := range kev.FedoraPackages(v.Vendor, v.Product) {
			for _, i := range byPkg[pkg] {
				if !advisories[i].Published.Before(v.Added) {
					if !slices.Contains(advisories[i].Inferred, v.CVE) {
						advisories[i].Inferred = append(advisories[i].Inferred, v.CVE)
					}
					break
				}
			}
		}
	}
}

// OldForKEV diz se a CVE tem dois anos ou mais quando entrou no KEV.
func OldForKEV(cve string, added time.Time) bool {
	parts := strings.SplitN(cve, "-", 3)
	if len(parts) != 3 {
		return false
	}
	year, err := strconv.Atoi(parts[1])
	return err == nil && added.Year()-year >= 2
}

// UbuntuEcosystem escolhe o ecossistema do OSV para a versão do Ubuntu, entre os que o
// catálogo conhece: "Ubuntu:26.04:LTS" para as LTS, "Ubuntu:25.10" para as intermediárias.
// O Ubuntu Pro (ESM) fica de fora: exige saber se a máquina tem a assinatura.
func UbuntuEcosystem(osVersion string, known []string) (string, bool) {
	for _, c := range []string{"Ubuntu:" + osVersion + ":LTS", "Ubuntu:" + osVersion} {
		if slices.Contains(known, c) {
			return c, true
		}
	}
	return "", false
}

// DebianEcosystem escolhe o ecossistema do OSV para a versão do Debian: "Debian:13".
func DebianEcosystem(osVersion string, known []string) (string, bool) {
	major, _, _ := strings.Cut(osVersion, ".")
	c := "Debian:" + major
	return c, slices.Contains(known, c)
}

// FedoraRelease devolve o nome da versão no Bodhi ("44" vira "F44"), se o catálogo a conhece.
func FedoraRelease(osVersion string, known []string) (string, bool) {
	r := "F" + osVersion
	return r, slices.Contains(known, r)
}
