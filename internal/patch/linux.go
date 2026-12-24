package patch

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/tasantiago/patchd/internal/platform"
	"github.com/tasantiago/patchd/internal/protocol"
)

// Caminhos absolutos no Linux (o Runner recusa nomes relativos).
const (
	aptGetPath  = "/usr/bin/apt-get"
	dnfPath     = "/usr/bin/dnf"
	aptListsDir = "/var/lib/apt/lists"
)

// aptInst lê uma linha "Inst" da simulação do apt-get:
//
//	Inst libcares2 [1.34.6-1] (1.34.6-1ubuntu0.1 Ubuntu:26.04/resolute-security [amd64])
//
// Grupos: pacote, versão instalada (ausente em pacote novo), candidata, origens, arquitetura.
var aptInst = regexp.MustCompile(`^Inst (\S+) (?:\[([^\]]*)\] )?\((\S+) (.+?) \[([^\]]+)\]\)`)

// parseAptSimulation lê as linhas "Inst" do apt-get -s. É de segurança o item que tem
// algum pocket "-security" entre as origens. Linhas "Inst" ilegíveis viram erro parcial.
func parseAptSimulation(data []byte) ([]protocol.MissingUpdate, error) {
	var list []protocol.MissingUpdate
	var bad []string
	for _, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(line)
		if !strings.HasPrefix(line, "Inst ") {
			continue
		}
		m := aptInst.FindStringSubmatch(line)
		if m == nil {
			bad = append(bad, line)
			continue
		}
		u := protocol.MissingUpdate{
			ID:               m[1],
			Title:            m[1],
			Package:          m[1],
			InstalledVersion: m[2],
			FixedVersion:     m[3],
			Arch:             m[5],
			Type:             "software",
			Classification:   "update",
			Source:           SourceApt,
		}
		for _, origin := range strings.Split(m[4], ",") {
			origin = strings.TrimSpace(origin)
			suite := origin[strings.LastIndex(origin, "/")+1:]
			if strings.HasSuffix(suite, "-security") {
				u.Classification = "security"
			}
		}
		list = append(list, u)
	}
	if len(bad) > 0 {
		return list, fmt.Errorf("apt-get: %d linha(s) Inst fora do formato (ex.: %q)", len(bad), bad[0])
	}
	return list, nil
}

// dnfMissing lista os avisos de segurança pendentes. Há dois dnf na praça, com o mesmo nome: o 5, da Fedora, responde em JSON
// ("dnf advisory"); o 4, do RHEL, do Rocky, do Alma e do Oracle (8 a 10), não conhece esse comando nem o JSON, e a lista vem em colunas.
func dnfMissing(ctx context.Context, run platform.Runner) ([]protocol.MissingUpdate, error) {
	v, err := run.Run(ctx, dnfPath, "--version")
	if err != nil {
		return nil, err
	}
	if strings.HasPrefix(string(v), "dnf5") {
		out, err := run.Run(ctx, dnfPath, "advisory", "list", "--security", "--json")
		if err != nil {
			return nil, err
		}
		return parseDnfAdvisories(out)
	}
	out, err := run.Run(ctx, dnfPath, "-q", "updateinfo", "list", "--security")
	if err != nil {
		return nil, err
	}
	list, err := parseDnf4Advisories(out)
	// As CVEs vêm à parte, na mesma lista com o número delas no lugar do aviso. Do que já foi baixado (-C); sem elas, a lista serve.
	if len(list) > 0 {
		if out, e := run.Run(ctx, dnfPath, "-q", "-C", "updateinfo", "list", "--security", "--with-cve"); e == nil {
			addCVEs(list, out)
		}
	}
	return list, err
}

// dnfAdvisory é uma linha de "dnf advisory list --json" (um par advisory × pacote).
type dnfAdvisory struct {
	Name     string `json:"name"`
	Type     string `json:"type"`
	Severity string `json:"severity"`
	Nevra    string `json:"nevra"`
	// Buildtime: os segundos desde 1970, até o dnf 5.1; "2026-11-16 00:51:31", desde o 5.2.
	Buildtime any `json:"buildtime"`
}

// addCVEs põe em cada item as CVEs que a versão dele corrige ("dnf updateinfo list --with-cve"). A lista traz também os outros
// números do aviso (RHSA-..., a licença do texto): só entram as CVEs.
func addCVEs(list []protocol.MissingUpdate, data []byte) {
	cves := map[string][]string{}
	for line := range strings.Lines(string(data)) {
		if f := strings.Fields(line); len(f) == 3 && cveID.MatchString(f[0]) && !slices.Contains(cves[f[2]], f[0]) {
			cves[f[2]] = append(cves[f[2]], f[0])
		}
	}
	for i := range list {
		list[i].CVEs = cves[list[i].Title]
	}
}

var cveID = regexp.MustCompile(`^CVE-[0-9]{4}-[0-9]{4,}$`)

// builtOn: o dia do aviso, "2026-11-16"; vazio se o dnf não disse.
func (a dnfAdvisory) builtOn() string {
	switch v := a.Buildtime.(type) {
	case float64:
		if v > 0 {
			return time.Unix(int64(v), 0).UTC().Format(time.DateOnly)
		}
	case string:
		if day, _, _ := strings.Cut(v, " "); len(day) == len(time.DateOnly) {
			if _, err := time.Parse(time.DateOnly, day); err == nil {
				return day
			}
		}
	}
	return ""
}

// parseDnfAdvisories converte os advisories do dnf em atualizações faltantes.
// Saída vazia significa nenhum advisory pendente.
func parseDnfAdvisories(data []byte) ([]protocol.MissingUpdate, error) {
	if strings.TrimSpace(string(data)) == "" {
		return []protocol.MissingUpdate{}, nil
	}
	var rows []dnfAdvisory
	if err := json.Unmarshal(data, &rows); err != nil {
		return nil, fmt.Errorf("dnf advisory: JSON inválido: %w", err)
	}

	list := make([]protocol.MissingUpdate, 0, len(rows))
	var bad []string
	for _, r := range rows {
		name, evr, arch, ok := parseNEVRA(r.Nevra)
		if !ok {
			bad = append(bad, r.Nevra)
			continue
		}
		u := protocol.MissingUpdate{
			ID:             r.Name,
			Title:          r.Nevra,
			Classification: r.Type, // security, bugfix, enhancement...
			Severity:       r.Severity,
			Type:           "software",
			Package:        name,
			FixedVersion:   evr,
			Arch:           arch,
			Source:         SourceDnf,
			ReleasedAt:     r.builtOn(),
		}
		list = append(list, u)
	}
	if len(bad) > 0 {
		return list, fmt.Errorf("dnf advisory: %d NEVRA fora do formato (ex.: %q)", len(bad), bad[0])
	}
	return list, nil
}

// parseDnf4Advisories lê o "dnf updateinfo list --security" do dnf 4, um par aviso × pacote por linha:
//
//	RLSA-2026:55439  Important/Sec. curl-minimal-7.76.1-40.el9_8.5.x86_64
//
// Saída vazia: nenhum aviso pendente. As linhas "Security: kernel-core-... is the currently running version" são recado, não aviso.
func parseDnf4Advisories(data []byte) ([]protocol.MissingUpdate, error) {
	list := []protocol.MissingUpdate{}
	var bad []string
	for line := range strings.Lines(string(data)) {
		f := strings.Fields(line)
		if len(f) == 0 || f[0] == "Security:" {
			continue
		}
		name, evr, arch, ok := "", "", "", len(f) == 3
		if ok {
			name, evr, arch, ok = parseNEVRA(f[2])
		}
		if !ok {
			bad = append(bad, strings.TrimSpace(line))
			continue
		}
		severity, _, _ := strings.Cut(f[1], "/") // "Important/Sec."; "Unknown/Sec." e "security": sem severidade
		if severity == "Unknown" || severity == "security" {
			severity = ""
		}
		list = append(list, protocol.MissingUpdate{ID: f[0], Title: f[2], Classification: "security", Severity: severity, Type: "software",
			Package: name, FixedVersion: evr, Arch: arch, Source: SourceDnf})
	}
	if len(bad) > 0 {
		return list, fmt.Errorf("dnf updateinfo: %d linha(s) fora do formato (ex.: %q)", len(bad), bad[0])
	}
	return list, nil
}

// parseNEVRA quebra "openssl-libs-1:3.5.8-1.fc44.x86_64" em ("openssl-libs", "1:3.5.8-1.fc44", "x86_64").
// Da direita para a esquerda: arquitetura depois do último ponto, release depois do último
// hífen, versão (com época) antes dele. O nome pode ter hífens.
func parseNEVRA(s string) (name, evr, arch string, ok bool) {
	dot := strings.LastIndex(s, ".")
	if dot <= 0 {
		return "", "", "", false
	}
	rest, arch := s[:dot], s[dot+1:]
	rel := strings.LastIndex(rest, "-")
	if rel <= 0 {
		return "", "", "", false
	}
	ver := strings.LastIndex(rest[:rel], "-")
	if ver <= 0 {
		return "", "", "", false
	}
	return rest[:ver], rest[ver+1:], arch, true
}
