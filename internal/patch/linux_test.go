package patch

import (
	"slices"
	"strings"
	"testing"
)

// Linha real do Ubuntu 26.04 do laboratório (Aula 0.3), mais casos sintéticos.
const aptSimulacao = `NOTE: This is only a simulation!
      apt-get needs root privileges for real execution.
Reading package lists...
Inst libcares2 [1.34.6-1] (1.34.6-1ubuntu0.1 Ubuntu:26.04/resolute-security [amd64])
Inst openssl [3.5.0-1ubuntu1] (3.5.0-1ubuntu1.2 Ubuntu:26.04/resolute-updates, Ubuntu:26.04/resolute-security [amd64])
Inst gnome-shell [49.0-1ubuntu1] (49.1-1ubuntu1 Ubuntu:26.04/resolute-updates [amd64])
Inst linux-image-7.0.0-40-generic (7.0.0-40.40 Ubuntu:26.04/resolute-security [amd64])
Conf libcares2 (1.34.6-1ubuntu0.1 Ubuntu:26.04/resolute-security [amd64])
`

func TestParseAptSimulation(t *testing.T) {
	list, err := parseAptSimulation([]byte(aptSimulacao))
	if err != nil {
		t.Fatalf("erro inesperado: %v", err)
	}
	if len(list) != 4 {
		t.Fatalf("esperadas 4 linhas Inst (Conf e avisos fora), vieram %d", len(list))
	}
	c := list[0]
	if c.Package != "libcares2" || c.InstalledVersion != "1.34.6-1" || c.FixedVersion != "1.34.6-1ubuntu0.1" ||
		c.Arch != "amd64" || c.Classification != "security" || c.Source != SourceApt {
		t.Errorf("libcares2 errado: %+v", c)
	}
	if list[1].Classification != "security" {
		t.Errorf("origem -security entre várias deveria marcar segurança: %+v", list[1])
	}
	if list[2].Classification != "update" {
		t.Errorf("só -updates não é segurança: %+v", list[2])
	}
	if list[3].InstalledVersion != "" || list[3].FixedVersion != "7.0.0-40.40" || list[3].Classification != "security" {
		t.Errorf("pacote novo (kernel) sem versão instalada: %+v", list[3])
	}
}

func TestParseAptSimulationVaziaELinhaRuim(t *testing.T) {
	list, err := parseAptSimulation([]byte("Reading package lists...\n0 upgraded, 0 newly installed.\n"))
	if err != nil || list != nil {
		t.Errorf("simulação sem Inst: lista nula do parser e sem erro: %+v, %v", list, err)
	}
	_, err = parseAptSimulation([]byte("Inst quebrado sem parenteses\n"))
	if err == nil || !strings.Contains(err.Error(), "fora do formato") {
		t.Errorf("linha Inst ilegível deveria virar erro: %v", err)
	}
}

// Saída real do Fedora 44 do laboratório (dnf5 5.4.3).
const dnfReal = `[
  {"name":"FEDORA-2026-f26b509a1a","type":"security","severity":"Important","nevra":"curl-8.18.0-10.fc44.x86_64","buildtime":1789088419},
  {"name":"FEDORA-2026-f26b509a1a","type":"security","severity":"Important","nevra":"libcurl-8.18.0-10.fc44.x86_64","buildtime":1789088419},
  {"name":"FEDORA-2026-72d10c874d","type":"security","severity":"Important","nevra":"libevent-2.1.13-1.fc44.x86_64","buildtime":1788929228},
  {"name":"FEDORA-2026-51251b4657","type":"security","severity":"Moderate","nevra":"openssl-libs-1:3.5.8-1.fc44.x86_64","buildtime":1788312756},
  {"name":"FEDORA-2026-044e56d9ff","type":"security","severity":"Moderate","nevra":"tar-2:1.35-9.fc44.x86_64","buildtime":1788929228}
]`

func TestParseDnfAdvisoriesReal(t *testing.T) {
	list, err := parseDnfAdvisories([]byte(dnfReal))
	if err != nil {
		t.Fatalf("erro inesperado: %v", err)
	}
	if len(list) != 5 {
		t.Fatalf("esperadas 5 linhas (advisory × pacote), vieram %d", len(list))
	}
	o := list[3]
	if o.ID != "FEDORA-2026-51251b4657" || o.Package != "openssl-libs" || o.FixedVersion != "1:3.5.8-1.fc44" ||
		o.Arch != "x86_64" || o.Severity != "Moderate" || o.Classification != "security" || o.Source != SourceDnf {
		t.Errorf("openssl-libs errado: %+v", o)
	}
	if list[0].ReleasedAt != "2026-09-11" {
		t.Errorf("buildtime deveria virar a data em UTC: %q", list[0].ReleasedAt)
	}
	if list[0].ID != list[1].ID || list[0].Package == list[1].Package {
		t.Error("um advisory com dois pacotes deveria gerar duas entradas com o mesmo ID")
	}
}

// O dnf 5.2 (Fedora 42 e 43) escreve a data por extenso; a busca inteira falhava por causa dela.
func TestParseDnfAdvisoriesComADataPorExtenso(t *testing.T) {
	const real = `[
  {"name":"FEDORA-2026-5b05307c5f","type":"security","severity":"Important","nevra":"dnf5-5.2.18.0-7.fc43.x86_64","buildtime":"2026-11-16 00:51:31"},
  {"name":"FEDORA-2026-8df732be8a","type":"security","severity":"Moderate","nevra":"vim-minimal-2:9.2.390-1.fc42.x86_64","buildtime":"ontem"},
  {"name":"FEDORA-2026-fc7eaee44a","type":"security","severity":"Moderate","nevra":"sqlite-libs-3.50.2-4.fc43.x86_64","buildtime":0}
]`
	list, err := parseDnfAdvisories([]byte(real))
	if err != nil || len(list) != 3 {
		t.Fatalf("%+v %v", list, err)
	}
	if list[0].ReleasedAt != "2026-11-16" || list[1].ReleasedAt != "" || list[2].ReleasedAt != "" {
		t.Errorf("datas: %q %q %q", list[0].ReleasedAt, list[1].ReleasedAt, list[2].ReleasedAt)
	}
}

// O que o dnf 4 respondeu no Rocky 8 e 9, no Alma 10 e no Oracle 9 (24/12/2026).
const dnf4Real = `RLSA-2026:55439  Important/Sec. curl-minimal-7.76.1-40.el9_8.5.x86_64
RLSA-2026:88459  Critical/Sec.  ca-certificates-2026.2.92_v9.0.319-90.3.el9_8.noarch
ALSA-2025:20155  Moderate/Sec.  binutils-gold-2.41-58.el10.alma.1.x86_64
ELSA-2026-121299 Important/Sec. shadow-utils-2:4.9-17.el9_9.1.x86_64
ELSA-2026-119875 Low/Sec.       gnutls-3.8.10-10.el9_9.x86_64
RLSA-2026:98119  Unknown/Sec.   vim-minimal-2:8.0.1763-34.el8_10.x86_64
`

// O mesmo dnf 4, com --with-cve: vêm também os outros números do aviso (o da Red Hat e o da própria distribuição).
const dnf4CVEs = `RHSA-2025:20155  Moderate/Sec.  binutils-gold-2.41-58.el10.alma.1.x86_64
CVE-2025-5244    Moderate/Sec.  binutils-gold-2.41-58.el10.alma.1.x86_64
ALSA-2025:20155  Moderate/Sec.  binutils-gold-2.41-58.el10.alma.1.x86_64
CVE-2026-127039 Low/Sec.       gnutls-3.8.10-10.el9_9.x86_64
CVE-2026-127040 Low/Sec.       gnutls-3.8.10-10.el9_9.x86_64
CVE-2026-127040 Low/Sec.       gnutls-3.8.10-10.el9_9.x86_64
CVE-2026-1      Important/Sec. shadow-utils-2:4.9-17.el9_9.1.x86_64
CVE-2026-150246 Important/Sec. shadow-utils-2:4.9-17.el9_9.1.x86_64
`

func TestAddCVEs(t *testing.T) {
	list, err := parseDnf4Advisories([]byte(dnf4Real))
	if err != nil {
		t.Fatal(err)
	}
	addCVEs(list, []byte(dnf4CVEs))
	for i, quer := range [][]string{nil, nil, {"CVE-2025-5244"}, {"CVE-2026-150246"}, {"CVE-2026-127039", "CVE-2026-127040"}, nil} {
		if !slices.Equal(list[i].CVEs, quer) {
			t.Errorf("%s: %v, esperado %v", list[i].Title, list[i].CVEs, quer)
		}
	}
	addCVEs(list, nil)
	if list[3].CVEs != nil {
		t.Errorf("sem as CVEs: %v", list[3].CVEs)
	}
}

func TestParseDnf4Advisories(t *testing.T) {
	list, err := parseDnf4Advisories([]byte(dnf4Real))
	if err != nil || len(list) != 6 {
		t.Fatalf("%+v %v", list, err)
	}
	u := list[3]
	if u.ID != "ELSA-2026-121299" || u.Package != "shadow-utils" || u.FixedVersion != "2:4.9-17.el9_9.1" || u.Arch != "x86_64" ||
		u.Severity != "Important" || u.Classification != "security" || u.Type != "software" || u.Source != SourceDnf || u.Title != "shadow-utils-2:4.9-17.el9_9.1.x86_64" {
		t.Errorf("%+v", u)
	}
	if list[1].Package != "ca-certificates" || list[1].FixedVersion != "2026.2.92_v9.0.319-90.3.el9_8" || list[1].Severity != "Critical" || list[5].Severity != "" {
		t.Errorf("%+v\n%+v", list[1], list[5])
	}

	// O kernel novo já instalado, à espera do reinício, vem como recado no meio da lista.
	list, err = parseDnf4Advisories([]byte("Security: kernel-core-5.14.0-570.el9.x86_64 is an installed security update\nSecurity: kernel-core-5.14.0-503.el9.x86_64 is the currently running version\n\n" +
		"RLSA-2026:1  security  bash-5.1.8-9.el9.x86_64\n"))
	if err != nil || len(list) != 1 || list[0].Severity != "" {
		t.Errorf("com o recado do kernel: %+v %v", list, err)
	}
	if list, err = parseDnf4Advisories(nil); err != nil || list == nil || len(list) != 0 {
		t.Errorf("nada pendente: %+v %v", list, err)
	}
	// O que não se entende não some calado: o resto da lista vem, com o erro.
	list, err = parseDnf4Advisories([]byte("RLSA-2026:1  Low/Sec. bash-5.1.8-9.el9.x86_64\nRLSA-2026:2 Low/Sec. semversao\numa frase qualquer do dnf\n"))
	if err == nil || !strings.Contains(err.Error(), "2 linha(s)") || len(list) != 1 {
		t.Errorf("fora do formato: %+v %v", list, err)
	}
}

func TestParseDnfAdvisoriesVazio(t *testing.T) {
	for _, entrada := range []string{"", "[]", "  \n"} {
		list, err := parseDnfAdvisories([]byte(entrada))
		if err != nil || list == nil || len(list) != 0 {
			t.Errorf("entrada %q: esperado [] sem erro, veio %+v, %v", entrada, list, err)
		}
	}
	if _, err := parseDnfAdvisories([]byte("não é json")); err == nil {
		t.Error("esperado erro com JSON inválido")
	}
}

func TestParseNEVRA(t *testing.T) {
	casos := []struct{ entrada, nome, evr, arch string }{
		{"openssl-libs-1:3.5.8-1.fc44.x86_64", "openssl-libs", "1:3.5.8-1.fc44", "x86_64"},
		{"curl-8.18.0-10.fc44.x86_64", "curl", "8.18.0-10.fc44", "x86_64"},
		{"python3-dnf-plugins-core-4.9.0-1.fc44.noarch", "python3-dnf-plugins-core", "4.9.0-1.fc44", "noarch"},
	}
	for _, c := range casos {
		n, e, a, ok := parseNEVRA(c.entrada)
		if !ok || n != c.nome || e != c.evr || a != c.arch {
			t.Errorf("parseNEVRA(%q) = (%q, %q, %q, %t)", c.entrada, n, e, a, ok)
		}
	}
	if _, _, _, ok := parseNEVRA("semformato"); ok {
		t.Error("esperado falha para NEVRA inválida")
	}
}
