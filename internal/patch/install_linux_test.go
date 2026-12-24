package patch

import (
	"context"
	"errors"
	"io/fs"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/tasantiago/patchd/internal/jobs"
)

func instaladorFalso(osRelease string, run runnerFalso) linuxInstaller {
	return linuxInstaller{run: run, readFile: func(p string) ([]byte, error) {
		if p == "/etc/os-release" {
			return []byte(osRelease), nil
		}
		return nil, fs.ErrNotExist
	}}
}

const aptInstalar = "/usr/bin/systemd-run --unit=patchd-job-7 --wait --pipe --collect --quiet --setenv=LC_ALL=C " +
	"--setenv=DEBIAN_FRONTEND=noninteractive -- /usr/bin/apt-get install -y --only-upgrade -o DPkg::Lock::Timeout=300 " +
	"-o Dpkg::Options::=--force-confdef -o Dpkg::Options::=--force-confold libcares2 openssl"

func TestInstalarNoUbuntu(t *testing.T) {
	ctx := context.Background()
	run := runnerFalso{
		"/usr/bin/systemd-run --unit=patchd-job-7-listas --wait --pipe --collect --quiet --setenv=LC_ALL=C -- /usr/bin/apt-get update -o DPkg::Lock::Timeout=300": {},
		"/usr/bin/systemd-run --unit=patchd-job-8-listas --wait --pipe --collect --quiet --setenv=LC_ALL=C -- /usr/bin/apt-get update -o DPkg::Lock::Timeout=300": {},
		"/usr/bin/apt-get -s dist-upgrade": {saida: aptSimulacao},
		aptInstalar:                        {saida: "Reading package lists...\n2 upgraded, 0 newly installed, 0 to remove and 2 not upgraded.\nSetting up openssl ...\nProcessing triggers for libc-bin (2.39-0ubuntu8.9) ...\n"},
	}
	ubuntu := instaladorFalso("ID=ubuntu\nID_LIKE=debian\n", run)
	pedido := []jobs.Package{{Name: "libcares2", MinVersion: "1.34.6-1ubuntu0.1"}, {Name: "openssl", MinVersion: "3.5.0-1ubuntu1.1"}}
	det, err := ubuntu.Install(ctx, 7, pedido)
	if err != nil || !strings.Contains(det, "apt-get: 2 pacote(s) pedidos (libcares2, openssl); 2 upgraded") {
		t.Fatalf("instalar: %q %v", det, err)
	}

	// Recusas: nada é instalado (o runner falso não tem outro comando).
	for nome, p := range map[string][]jobs.Package{
		"não pendente":     {{Name: "bash", MinVersion: "5.2"}},
		"candidata velha":  {{Name: "libcares2", MinVersion: "1.34.6-1ubuntu0.2"}},
		"um bom e um ruim": {{Name: "openssl", MinVersion: "3.5.0-1ubuntu1.2"}, {Name: "bash", MinVersion: "5.2"}},
	} {
		_, err := ubuntu.Install(ctx, 8, p)
		if !errors.Is(err, jobs.ErrNotPending) {
			t.Errorf("%s: %v", nome, err)
		}
	}

	// Um repositório de fora com a chave vencida não segura as atualizações do sistema: instala, e avisa.
	listas := "/usr/bin/systemd-run --unit=patchd-job-7-listas --wait --pipe --collect --quiet --setenv=LC_ALL=C -- /usr/bin/apt-get update -o DPkg::Lock::Timeout=300"
	resposta := func(saida string, err error) struct {
		saida string
		err   error
	} {
		return struct {
			saida string
			err   error
		}{saida, err}
	}
	run[listas] = resposta("Hit:1 https://archive.exemplo.local\n", errors.New("/usr/bin/systemd-run: exit status 100 (stderr: W: GPG error: https://pacotes.exemplo.local estavel InRelease: NO_PUBKEY 0123\nE: The repository 'https://pacotes.exemplo.local estavel InRelease' is not signed.)"))
	if det, err := ubuntu.Install(ctx, 7, pedido); err != nil || !strings.Contains(det, "2 upgraded") || !strings.Contains(det, "atenção: as listas de pacotes não foram renovadas por inteiro") || !strings.Contains(det, "https://pacotes.exemplo.local") {
		t.Errorf("repositório de fora com defeito: %q %v", det, err)
	}
	// O que o pedido quer não está nas listas que há: a recusa diz também que elas não foram renovadas.
	if _, err := ubuntu.Install(ctx, 7, []jobs.Package{{Name: "libcares2", MinVersion: "1.34.6-1ubuntu0.2"}}); !errors.Is(err, jobs.ErrNotPending) || !strings.Contains(err.Error(), "não foram renovadas por inteiro") {
		t.Errorf("listas velhas: %v", err)
	}
	run[listas] = resposta("", nil)

	// Falha do apt: erro comum (vira "falhou"), com o fim da saída.
	run[aptInstalar] = struct {
		saida string
		err   error
	}{saida: "E: Could not get lock /var/lib/dpkg/lock-frontend\n", err: errors.New("exit status 100")}
	if det, err := ubuntu.Install(ctx, 7, pedido); err == nil || errors.Is(err, jobs.ErrNotPending) || !strings.Contains(det, "Could not get lock") {
		t.Errorf("falha do apt: %q %v", det, err)
	}
}

func TestInstalarNoFedora(t *testing.T) {
	run := runnerFalso{
		"/usr/bin/systemd-run --unit=patchd-job-9-listas --wait --pipe --collect --quiet --setenv=LC_ALL=C -- /usr/bin/dnf makecache --refresh": {},
		"/usr/bin/dnf --version":                       {saida: "dnf5 version 5.2.18.0\n"},
		"/usr/bin/dnf advisory list --security --json": {saida: dnfReal},
		"/usr/bin/systemd-run --unit=patchd-job-9 --wait --pipe --collect --quiet --setenv=LC_ALL=C -- /usr/bin/dnf upgrade -y openssl-libs curl": {saida: "Complete!\n"},
	}
	fedora := instaladorFalso("ID=fedora\n", run)
	det, err := fedora.Install(context.Background(), 9, []jobs.Package{{Name: "openssl-libs", MinVersion: "1:3.5.8-1.fc44"}, {Name: "curl", MinVersion: "8.18.0-9.fc44"}})
	if err != nil || !strings.Contains(det, "dnf: 2 pacote(s)") {
		t.Fatalf("fedora: %q %v", det, err)
	}
	// Sem a época, 3.5.9 é "mais nova" que 1:3.5.8? Não: a época vence, e a candidata fica velha.
	if _, err := fedora.Install(context.Background(), 9, []jobs.Package{{Name: "openssl-libs", MinVersion: "2:0.1-1.fc44"}}); !errors.Is(err, jobs.ErrNotPending) {
		t.Errorf("época: %v", err)
	}
	if _, err := instaladorFalso("ID=arch\n", run).Install(context.Background(), 1, []jobs.Package{{Name: "x", MinVersion: "1"}}); !errors.Is(err, jobs.ErrNotPending) {
		t.Errorf("distribuição sem suporte: %v", err)
	}
}

// O repositório de um programa de fora que não responde sai da conta; o da distribuição, não.
func TestInstalarComRepositorioForaDoAr(t *testing.T) {
	semRepo := func(id string) error {
		return errors.New("/usr/bin/dnf: exit status 1 (stderr: Errors during downloading metadata for repository '" + id + "':\n  - Curl error (6)\nError: Failed to download metadata for repo '" + id + "': Cannot download repomd.xml)")
	}
	const unidade = "/usr/bin/systemd-run --unit=patchd-job-9"
	const opcoes = " --wait --pipe --collect --quiet --setenv=LC_ALL=C -- /usr/bin/dnf "
	run := runnerFalso{
		unidade + "-listas" + opcoes + "makecache --refresh":                                           {err: semRepo("exemplo")},
		unidade + "-listas" + opcoes + "--disablerepo=exemplo makecache --refresh":                     {err: semRepo("outro")},
		unidade + "-listas" + opcoes + "--disablerepo=exemplo --disablerepo=outro makecache --refresh": {},
		"/usr/bin/dnf --version":                                                               {saida: "4.14.0\n"},
		"/usr/bin/dnf -q updateinfo list --security":                                           {err: semRepo("exemplo")},
		"/usr/bin/dnf --disablerepo=exemplo -q updateinfo list --security":                     {err: semRepo("outro")},
		"/usr/bin/dnf --disablerepo=exemplo --disablerepo=outro -q updateinfo list --security": {saida: dnf4Real},
		unidade + opcoes + "--disablerepo=exemplo --disablerepo=outro upgrade -y curl-minimal": {saida: "Complete!\n"},
	}
	rocky := instaladorFalso("ID=\"rocky\"\nID_LIKE=\"rhel centos fedora\"\n", run)
	pedido := []jobs.Package{{Name: "curl-minimal", MinVersion: "7.76.1-35.el9_7.3"}}
	det, err := rocky.Install(context.Background(), 9, pedido)
	if err != nil || !strings.Contains(det, "Complete!") || !strings.Contains(det, "repo 'exemplo'") || !strings.Contains(det, "repo 'outro'") {
		t.Errorf("%q %v", det, err)
	}
	run[unidade+"-listas"+opcoes+"makecache --refresh"] = struct {
		saida string
		err   error
	}{err: semRepo("baseos")}
	if _, err := rocky.Install(context.Background(), 9, pedido); err == nil || !strings.Contains(err.Error(), "atualizar os metadados do dnf") || !strings.Contains(err.Error(), "baseos") {
		t.Errorf("sem o repositório da distribuição: %v", err)
	}
}

// No RHEL e nos parentes dele, a conferência antes de instalar também é a do dnf 4.
func TestInstalarNoRocky(t *testing.T) {
	run := runnerFalso{
		"/usr/bin/systemd-run --unit=patchd-job-9-listas --wait --pipe --collect --quiet --setenv=LC_ALL=C -- /usr/bin/dnf makecache --refresh": {},
		"/usr/bin/dnf --version":                     {saida: "4.14.0\n"},
		"/usr/bin/dnf -q updateinfo list --security": {saida: dnf4Real},
		"/usr/bin/systemd-run --unit=patchd-job-9 --wait --pipe --collect --quiet --setenv=LC_ALL=C -- /usr/bin/dnf upgrade -y curl-minimal shadow-utils": {saida: "Complete!\n"},
	}
	rocky := instaladorFalso("ID=\"rocky\"\nID_LIKE=\"rhel centos fedora\"\n", run)
	det, err := rocky.Install(context.Background(), 9, []jobs.Package{{Name: "curl-minimal", MinVersion: "7.76.1-35.el9_7.3"}, {Name: "shadow-utils", MinVersion: "2:4.9-17.el9_9.1"}})
	if err != nil || !strings.Contains(det, "dnf: 2 pacote(s)") {
		t.Fatalf("rocky: %q %v", det, err)
	}
	if _, err := rocky.Install(context.Background(), 9, []jobs.Package{{Name: "curl-minimal", MinVersion: "7.76.1-41.el9"}}); !errors.Is(err, jobs.ErrNotPending) {
		t.Errorf("mais nova que a dos repositórios: %v", err)
	}
}

// O resumo da saída era cortado em 400 bytes: com o corte no meio de um caractere (um caminho
// ou um nome de pacote com acento), o detalhe do resultado levava meio caractere.
func TestLastLinesSemPartirCaractere(t *testing.T) {
	out := []byte(strings.Repeat("a", 399) + "ção\n")
	s := lastLines(out, 3)
	if !utf8.ValidString(s) || s != strings.Repeat("a", 399)+"…" {
		t.Errorf("resumo: %q", s[len(s)-8:])
	}
}
