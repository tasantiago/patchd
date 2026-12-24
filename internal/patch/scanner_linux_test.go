package patch

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"slices"
	"strings"
	"testing"
	"time"
)

// runnerFalso responde por linha de comando exata; comando não previsto é erro.
type runnerFalso map[string]struct {
	saida string
	err   error
}

func (r runnerFalso) Run(ctx context.Context, name string, args ...string) ([]byte, error) {
	linha := strings.Join(append([]string{name}, args...), " ")
	resp, ok := r[linha]
	if !ok {
		return nil, fmt.Errorf("comando não previsto no teste: %s", linha)
	}
	return []byte(resp.saida), resp.err
}

func scannerFalso(osRelease string, run runnerFalso) linuxScanner {
	return linuxScanner{
		run: run,
		readFile: func(p string) ([]byte, error) {
			if p == "/etc/os-release" {
				return []byte(osRelease), nil
			}
			return nil, fs.ErrNotExist
		},
		listDir: func(string) ([]string, error) { return nil, errors.New("sem listas no teste") },
		modTime: func(string) (time.Time, error) { return time.Time{}, errors.New("sem listas no teste") },
	}
}

// aptRenova: as listas, antes da busca.
const aptRenova = "/usr/bin/apt-get update -qq -o DPkg::Lock::Timeout=60 -o APT::Update::Error-Mode=any"

func TestLinuxScanUbuntuUsaApt(t *testing.T) {
	run := runnerFalso{aptRenova: {}, "/usr/bin/apt-get -s dist-upgrade": {saida: aptSimulacao}}
	r := scannerFalso("ID=ubuntu\nID_LIKE=debian\n", run).Scan(context.Background(), Options{})
	if len(r) != 1 || r[0].Source != SourceApt || len(r[0].Missing) != 4 || r[0].Error != "" {
		t.Errorf("esperado um resultado apt com 4 itens: %+v", r)
	}
}

func TestLinuxScanFedoraUsaDnf(t *testing.T) {
	run := runnerFalso{"/usr/bin/dnf --version": {saida: "dnf5 version 5.2.18.0\ndnf5 plugin API version 2.0\n"}, "/usr/bin/dnf advisory list --security --json": {saida: dnfReal}}
	r := scannerFalso("ID=fedora\n", run).Scan(context.Background(), Options{OfflineCatalog: "/x.cab"})
	if len(r) != 2 || r[0].Source != SourceDnf || len(r[0].Missing) != 5 || r[1].Source != SourceWUAOffline {
		t.Errorf("esperado o dnf com 5 itens e a recusa do catálogo offline: %+v", r)
	}
}

// O RHEL, o Rocky, o Alma e o Oracle têm o dnf 4, que não conhece o "advisory" nem o JSON.
func TestLinuxScanRHELUsaODnf4(t *testing.T) {
	for _, os := range []string{"ID=\"rhel\"\nID_LIKE=\"fedora\"\n", "ID=\"rocky\"\nID_LIKE=\"rhel centos fedora\"\n", "ID=\"almalinux\"\nID_LIKE=\"rhel centos fedora\"\n", "ID=\"ol\"\nID_LIKE=\"fedora\"\n"} {
		run := runnerFalso{"/usr/bin/dnf --version": {saida: "4.14.0\n  Installed: dnf-0:4.14.0-8.el9.noarch at Mon Nov 20 03:00:00 2023\n"},
			"/usr/bin/dnf -q updateinfo list --security": {saida: dnf4Real}}
		r := scannerFalso(os, run).Scan(context.Background(), Options{})
		if len(r) != 1 || r[0].Source != SourceDnf || len(r[0].Missing) != 6 || r[0].Error != "" || r[0].Missing[0].CVEs != nil {
			t.Errorf("%q: %+v", os, r)
		}
		run["/usr/bin/dnf -q -C updateinfo list --security --with-cve"] = struct {
			saida string
			err   error
		}{saida: dnf4CVEs}
		r = scannerFalso(os, run).Scan(context.Background(), Options{})
		if l := r[0].Missing; len(l) != 6 || !slices.Equal(l[4].CVEs, []string{"CVE-2026-127039", "CVE-2026-127040"}) || l[0].CVEs != nil {
			t.Errorf("%q, com as CVEs: %+v", os, r)
		}
	}
	// O dnf que não responde: a lista fica nula, e o motivo aparece.
	r := scannerFalso("ID=rocky\nID_LIKE=rhel\n", runnerFalso{"/usr/bin/dnf --version": {err: errors.New("exit status 1")}}).Scan(context.Background(), Options{})
	if r[0].Missing != nil || r[0].Error == "" {
		t.Errorf("dnf quebrado: %+v", r[0])
	}
	r = scannerFalso("ID=rocky\nID_LIKE=rhel\n", runnerFalso{"/usr/bin/dnf --version": {saida: "4.7.0\n"},
		"/usr/bin/dnf -q updateinfo list --security": {err: errors.New("Error: Failed to download metadata for repo 'baseos'")}}).Scan(context.Background(), Options{})
	if r[0].Missing != nil || !strings.Contains(r[0].Error, "baseos") {
		t.Errorf("sem os repositórios: %+v", r[0])
	}
}

// runnerQueAnota guarda a ordem dos comandos.
type runnerQueAnota struct {
	runnerFalso
	linhas *[]string
}

func (r runnerQueAnota) Run(ctx context.Context, name string, args ...string) ([]byte, error) {
	*r.linhas = append(*r.linhas, strings.Join(append([]string{name}, args...), " "))
	return r.runnerFalso.Run(ctx, name, args...)
}

// O Ubuntu atualiza as listas sozinho todo dia; o Debian e o Mint de fábrica, não: sem isto a máquina pareceria em dia para sempre.
func TestLinuxScanAptAtualizaAsListasAntesDeBuscar(t *testing.T) {
	const busca = "/usr/bin/apt-get -s dist-upgrade"
	agora := time.Now()
	ha := func(d time.Duration) func(string) (time.Time, error) {
		return func(string) (time.Time, error) { return agora.Add(-d), nil }
	}
	nunca := func(string) (time.Time, error) { return time.Time{}, fs.ErrNotExist }
	recente := func(t *time.Time) bool { return t != nil && time.Since(*t) < time.Minute }
	semRede := errors.New("/usr/bin/apt-get: exit status 100 (stderr: E: Failed to fetch https://deb.exemplo.local/InRelease  Temporary failure resolving 'deb.exemplo.local')")
	for nome, c := range map[string]struct {
		carimbo   func(string) (time.Time, error)
		listas    bool // há listas de antes no disco
		falha     error
		comandos  []string
		conferida func(*time.Time) bool
		itens     int
	}{
		"nunca":                {nunca, true, nil, []string{aptRenova, busca}, recente, 4},
		"de ontem":             {ha(24 * time.Hour), true, nil, []string{aptRenova, busca}, recente, 4},
		"de há pouco":          {ha(10 * time.Minute), true, nil, []string{busca}, func(t *time.Time) bool { return t != nil && time.Since(*t) > 9*time.Minute }, 4},
		"sem a rede":           {ha(24 * time.Hour), true, semRede, []string{aptRenova, busca}, func(t *time.Time) bool { return t != nil && time.Since(*t) > 23*time.Hour }, 4},
		"sem rede e sem lista": {nunca, false, semRede, []string{aptRenova}, func(t *time.Time) bool { return t == nil }, -1},
	} {
		var linhas []string
		run := runnerFalso{busca: {saida: aptSimulacao}, aptRenova: {err: c.falha}}
		s := scannerFalso("ID=debian\n", run)
		s.run, s.modTime = runnerQueAnota{run, &linhas}, c.carimbo
		if c.listas {
			le := s.readFile
			s.listDir = func(string) ([]string, error) {
				return []string{"deb.exemplo.local_dists_bookworm-security_InRelease"}, nil
			}
			s.readFile = func(p string) ([]byte, error) {
				if strings.HasSuffix(p, "_InRelease") {
					return []byte("Date: Tue, 22 Dec 2026 08:12:33 UTC\n"), nil
				}
				return le(p)
			}
		}
		r := s.Scan(context.Background(), Options{})
		if !slices.Equal(linhas, c.comandos) || len(r) != 1 || !c.conferida(r[0].CatalogCheckedAt) || (r[0].Error != "") != (c.falha != nil) ||
			c.itens < 0 && r[0].Missing != nil || c.itens >= 0 && len(r[0].Missing) != c.itens {
			t.Errorf("%s: %v\n%+v (%v)", nome, linhas, r, r[0].CatalogCheckedAt)
		}
		if c.falha != nil && !strings.HasSuffix(r[0].Error, "pode faltar o que saiu agora: E: Failed to fetch https://deb.exemplo.local/InRelease Temporary failure resolving 'deb.exemplo.local'") {
			t.Errorf("%s: o aviso: %q", nome, r[0].Error)
		}
	}
}

// O Kali e o Deepin não têm repositório só de segurança: sem dizer isso, o servidor contaria zero correções e a máquina pareceria em dia.
func TestLinuxScanAptSemRepositorioDeSeguranca(t *testing.T) {
	for lista, sem := range map[string]bool{
		"http.kali.org_kali_dists_kali-rolling_InRelease":                                        true,
		"community-packages.deepin.com_beige_dists_crimson_InRelease":                            true,
		"security.ubuntu.com_ubuntu_dists_noble-security_InRelease":                              false,
		"mirror.parrot.sh_direct_parrot_dists_echo-security_main_binary-amd64_Packages":          false,
		"deb.debian.org_debian-security_dists_trixie-security_main_binary-arm64_Packages.lz4":    false,
		"archive.debian.org_debian-security_dists_buster_updates_InRelease":                      false,
		"apt.pop-os.org_ubuntu_dists_resolute-security_InRelease":                                false,
		"repo.exemplo.local_ubuntu_dists_noble_main_binary-amd64_Packages (só o da instituição)": true,
	} {
		s := scannerFalso("ID=kali\nID_LIKE=debian\n", runnerFalso{aptRenova: {}, "/usr/bin/apt-get -s dist-upgrade": {saida: aptSimulacao}})
		s.listDir = func(string) ([]string, error) { return []string{"lock", "partial", lista}, nil }
		if r := s.Scan(context.Background(), Options{}); len(r) != 1 || r[0].NoSecurityRepo != sem || len(r[0].Missing) != 4 {
			t.Errorf("%s: %+v", lista, r)
		}
	}
	// Sem conseguir ler as listas, não se afirma nada.
	if r := scannerFalso("ID=debian\n", runnerFalso{aptRenova: {}, "/usr/bin/apt-get -s dist-upgrade": {saida: aptSimulacao}}).Scan(context.Background(), Options{}); r[0].NoSecurityRepo {
		t.Error("sem ler as listas")
	}
}

func TestLinuxScanAptSemNadaEhListaVazia(t *testing.T) {
	run := runnerFalso{aptRenova: {}, "/usr/bin/apt-get -s dist-upgrade": {saida: "0 upgraded, 0 newly installed.\n"}}
	r := scannerFalso("ID=ubuntu\n", run).Scan(context.Background(), Options{})
	if r[0].Missing == nil || len(r[0].Missing) != 0 {
		t.Errorf("nada faltando deveria ser [] e não null: %+v", r[0])
	}
}

func TestLinuxScanFalhaNoComando(t *testing.T) {
	run := runnerFalso{aptRenova: {}, "/usr/bin/apt-get -s dist-upgrade": {err: errors.New("E: dpkg was interrupted")}}
	r := scannerFalso("ID=ubuntu\n", run).Scan(context.Background(), Options{})
	if r[0].Missing != nil || !strings.Contains(r[0].Error, "dpkg was interrupted") {
		t.Errorf("falha do apt-get: lista nula e motivo: %+v", r[0])
	}
}

func TestLinuxScanDistribuicaoSemSuporte(t *testing.T) {
	r := scannerFalso("ID=opensuse-leap\nID_LIKE=\"suse opensuse\"\n", runnerFalso{}).Scan(context.Background(), Options{})
	if r[0].Missing != nil || !strings.Contains(r[0].Error, "opensuse-leap") {
		t.Errorf("distribuição sem suporte: lista nula e motivo: %+v", r[0])
	}
}
