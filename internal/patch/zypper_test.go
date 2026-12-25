package patch

import (
	"os"
	"slices"
	"testing"

	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/zypper"
)

// Respostas do zypper de dois openSUSE Leap de verdade (24/12/2026), com o curl voltado a uma versão antiga e só alguns dos avisos.

func testemunho(t *testing.T, nome string) string {
	t.Helper()
	b, err := os.ReadFile("testdata/zypper-" + nome)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func resposta(t *testing.T, nome string) zypper.Reply {
	t.Helper()
	r, err := zypper.Read([]byte(testemunho(t, nome)))
	if err != nil {
		t.Fatal(err)
	}
	return r
}

const rpmLeap156 = "curl\t8.6.0-150600.2.2\tx86_64\nlibcurl4\t8.6.0-150600.4.21.1\tx86_64\ncloud-init\t23.3-lp156.3.9\tx86_64\ncloud-init-config-suse\t23.3-lp156.3.9\tx86_64\n" +
	"kernel-default-base\t6.4.0-150600.23.100.1.150600.12.46.2\tx86_64\nkernel-default-base\t6.4.0-150600.23.92.1.150600.12.42.2\tx86_64\npython3\t3.6.15-150300.10.109.1\tx86_64\n" +
	"python3-base\t3.6.15-150300.10.109.1\tx86_64\nlibpython3_6m1_0\t3.6.15-150300.10.109.1\tx86_64\ngpg-pubkey\t3dbdc284-53674dd4\t(none)\ngpg-pubkey\t65176565-61a0ee8f\t(none)\nbash\t4.4-150400.27.3.2\tx86_64\n"

func achado(l []protocol.MissingUpdate, id, pacote string) *protocol.MissingUpdate {
	i := slices.IndexFunc(l, func(m protocol.MissingUpdate) bool { return m.ID == id && m.Package == pacote })
	if i < 0 {
		return nil
	}
	return &l[i]
}

func TestFaltaNoLeap156(t *testing.T) {
	l := zypperMissingFrom(resposta(t, "leap156-patches.xml"), resposta(t, "leap156-updates.xml"), parsePatchNeeds(testemunho(t, "leap156-info.txt")), readRPMList([]byte(rpmLeap156)))
	quer := []struct{ id, pacote, instalada, corrige, tipo, gravidade, data string }{
		{"openSUSE-SLE-15.6-2024-2784", "curl", "8.6.0-150600.2.2", "8.6.0-150600.4.3.1", "security", "important", "2024-08-06"},
		{"openSUSE-SLE-15.6-2025-287", "cloud-init", "23.3-lp156.3.9", "23.3-150100.8.85.4", "bugfix", "moderate", "2025-01-29"},
		{"openSUSE-SLE-15.6-2026-1980", "cloud-init", "23.3-lp156.3.9", "25.1.3-150400.15.7.6", "security", "important", "2026-05-18"},
		{"openSUSE-SLE-15.6-2026-1715", "python3", "3.6.15-150300.10.109.1", "3.6.15-150300.10.118.1", "security", "important", "2026-05-06"},
		{"openSUSE-SLE-15.6-2026-1715", "libpython3_6m1_0", "3.6.15-150300.10.109.1", "3.6.15-150300.10.118.1", "security", "important", "2026-05-06"},
		{"openSUSE-SLE-15.6-2026-1840", "kernel-default-base", "6.4.0-150600.23.100.1.150600.12.46.2", "6.4.0-150600.23.103.1.150600.12.48.1", "security", "important", "2026-05-13"},
		{"curl", "curl", "8.6.0-150600.2.2", "8.14.1-150600.4.40.1", "update", "", ""},            // mais novo que o do aviso
		{"libcurl4", "libcurl4", "8.6.0-150600.4.21.1", "8.14.1-150600.4.40.1", "update", "", ""}, // sem aviso nenhum
	}
	for _, q := range quer {
		m := achado(l, q.id, q.pacote)
		if m == nil {
			t.Errorf("falta %s de %s", q.id, q.pacote)
			continue
		}
		if m.InstalledVersion != q.instalada || m.FixedVersion != q.corrige || m.Classification != q.tipo || m.Severity != q.gravidade || m.ReleasedAt != q.data || m.Arch != "x86_64" || m.Source != SourceZypper {
			t.Errorf("%s: %+v", q.id, m)
		}
	}
	if m := achado(l, "openSUSE-SLE-15.6-2024-2784", "curl"); m != nil && !slices.Equal(m.CVEs, []string{"CVE-2024-7264", "CVE-2024-6197"}) {
		t.Errorf("CVEs: %q", m.CVEs)
	}
	// O que o aviso já conta não volta como atualização comum, e o pacote que não está instalado não aparece.
	for _, x := range [][2]string{{"python3", "python3"}, {"cloud-init", "cloud-init"}, {"kernel-default-base", "kernel-default-base"}, {"openSUSE-SLE-15.6-2024-2784", "libcurl4"}, {"openSUSE-SLE-15.6-2024-2784", "libcurl-devel"}} {
		if m := achado(l, x[0], x[1]); m != nil {
			t.Errorf("sobrou: %+v", m)
		}
	}
	if len(l) != 11 { // 1 + 2 + 2 + 3 + 1 dos avisos, e o curl com a biblioteca
		t.Errorf("%d itens: %+v", len(l), l)
	}
}

func TestFaltaNoLeap160(t *testing.T) {
	rpm := "curl\t8.14.1-160000.2.2\tx86_64\nlibcurl4\t8.14.1-160000.9.1\tx86_64\npatterns-base-base\t20241218-lp160.5.1\tx86_64\n"
	l := zypperMissingFrom(resposta(t, "leap160-patches.xml"), resposta(t, "leap160-updates.xml"), parsePatchNeeds(testemunho(t, "leap160-info.txt")), readRPMList([]byte(rpm)))
	if m := achado(l, "openSUSE-Leap-16.0-1052", "curl"); m == nil || m.FixedVersion != "8.14.1-160000.7.1" || m.Classification != "bugfix" || len(m.CVEs) != 0 {
		t.Errorf("%+v", m)
	}
	if m := achado(l, "openSUSE-Leap-16.0-1187", "curl"); m == nil || m.Classification != "security" || len(m.CVEs) == 0 {
		t.Errorf("%+v", m)
	}
	if m := achado(l, "patterns-base-base", "patterns-base-base"); m == nil || m.FixedVersion != "20241218+leap-lp160.1.1" {
		t.Errorf("%+v", m)
	}
}

func TestPacotesDeCadaAviso(t *testing.T) {
	const texto = `Information for patch openSUSE-2026-1:
---------------------------------------
Conflicts   : [3]
    srcpackage:curl < 8.6.0-1
    curl.x86_64 < 8.6.0-1
    curl-doc < 8.6.0-1
Requires    : [1]
    outro < 1

Information for patch openSUSE-2026-2:
---------------------------------------
Conflicts   : vim.x86_64 < 9.1-2
`
	n := parsePatchNeeds(texto)
	if !slices.Equal(n["openSUSE-2026-1"], []patchNeed{{"curl.x86_64", "8.6.0-1"}, {"curl-doc", "8.6.0-1"}}) || !slices.Equal(n["openSUSE-2026-2"], []patchNeed{{"vim.x86_64", "9.1-2"}}) || len(n) != 2 {
		t.Errorf("%+v", n)
	}
	if got := parsePatchNeeds("package 'x' not found.\n"); len(got) != 0 {
		t.Errorf("%+v", got)
	}
}

func TestDistribuicaoPublicadaPorDia(t *testing.T) {
	for v, quer := range map[string]bool{"20261223": true, "15.6": false, "16.0": false, "": false, "20261399": false} {
		if got := snapshotRelease(v); got != quer {
			t.Errorf("%q: %v", v, got)
		}
	}
	for c, quer := range map[string]string{"security": "security", "recommended": "bugfix", "optional": "enhancement", "feature": "enhancement"} {
		if got := zypperKind(c); got != quer {
			t.Errorf("%q: %q", c, got)
		}
	}
}
