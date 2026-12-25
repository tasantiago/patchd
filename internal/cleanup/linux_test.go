//go:build linux

package cleanup

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/jobs"
	"github.com/tasantiago/patchd/internal/linuxapps"
	"github.com/tasantiago/patchd/internal/linuxapps/lojasfalsas"
)

type runnerGravador struct {
	chamadas []string
	err      error
	livre    *int64
}

func (r *runnerGravador) Run(_ context.Context, name string, args ...string) ([]byte, error) {
	r.chamadas = append(r.chamadas, strings.Join(append([]string{name}, args...), " "))
	*r.livre += 1 << 20 // a ferramenta liberou 1 MiB
	return nil, r.err
}

// Os itens do Linux: cada um chama a ferramenta do sistema (com o caminho absoluto), o espaço
// liberado é o que o disco ganhou; sem a ferramenta, o motivo; e a falha da ferramenta aparece.
func TestItensDoLinux(t *testing.T) {
	livre := int64(10 << 30)
	run := &runnerGravador{livre: &livre}
	c := &Cleaner{DataDir: t.TempDir(), Run: run, now: time.Now, free: func() int64 { return livre }}
	tem := map[string]bool{"/usr/bin/systemd-tmpfiles": true, "/usr/bin/dnf": true, "/bin/journalctl": true}
	old := lookTool
	t.Cleanup(func() { lookTool = old })
	lookTool = func(paths ...string) string {
		for _, p := range paths {
			if tem[p] {
				return p
			}
		}
		return ""
	}
	out, err := c.Clean(context.Background(), jobs.CleanupParams{Items: []string{jobs.CleanupSystemTemp, jobs.CleanupUserTemp, jobs.CleanupUpdateCache, jobs.CleanupComponents}})
	if err != nil {
		t.Fatal(err)
	}
	quer := []string{"/usr/bin/systemd-tmpfiles --clean", "/usr/bin/dnf clean packages", "/bin/journalctl --vacuum-size=200M"}
	if !slices.Equal(run.chamadas, quer) {
		t.Errorf("chamadas: %q", run.chamadas)
	}
	for _, q := range []string{"(+3 MB)", "temporários do sistema: 1 MB", "não se aplica no Linux", "cache de download de atualizações: 1 MB"} {
		if !strings.Contains(out, q) {
			t.Errorf("resumo sem %q: %s", q, out)
		}
	}
	// Com apt, o apt-get; sem nenhuma ferramenta, o motivo de cada item.
	tem = map[string]bool{"/usr/bin/apt-get": true}
	run.chamadas = nil
	if out, _ := c.Clean(context.Background(), jobs.CleanupParams{Items: []string{jobs.CleanupUpdateCache, jobs.CleanupSystemTemp, jobs.CleanupComponents}}); !slices.Equal(run.chamadas, []string{"/usr/bin/apt-get clean"}) ||
		!strings.Contains(out, "sem o systemd-tmpfiles") || !strings.Contains(out, "sem o journalctl") {
		t.Errorf("com apt: %q\n%s", run.chamadas, out)
	}
	// O openSUSE pode ter o dnf ao lado: quem baixa os pacotes dele é o zypper.
	tem = map[string]bool{"/usr/bin/zypper": true, "/usr/bin/dnf": true}
	run.chamadas = nil
	if _, _ = c.Clean(context.Background(), jobs.CleanupParams{Items: []string{jobs.CleanupUpdateCache}}); !slices.Equal(run.chamadas, []string{"/usr/bin/env ZYPP_LOCK_TIMEOUT=330 /usr/bin/zypper --non-interactive clean"}) {
		t.Errorf("com o zypper: %q", run.chamadas)
	}
	tem = map[string]bool{}
	if out, _ := c.Clean(context.Background(), jobs.CleanupParams{Items: []string{jobs.CleanupUpdateCache}}); !strings.Contains(out, "sem apt, dnf nem zypper") {
		t.Errorf("sem ferramenta: %s", out)
	}
	// A falha da ferramenta vai para o resumo.
	tem = map[string]bool{"/usr/bin/journalctl": true}
	run.err = errors.New("journalctl: permissão negada")
	if out, _ := c.Clean(context.Background(), jobs.CleanupParams{Items: []string{jobs.CleanupComponents}}); !strings.Contains(out, "1 MB; journalctl: permissão negada") {
		t.Errorf("falha: %s", out)
	}
}

// Junto do journal saem a versão antiga de cada programa do Snap e as peças do Flatpak sem uso. O que está em uso não é tocado.
func TestSobrasDoSnapEDoFlatpak(t *testing.T) {
	s := lojasfalsas.Novo(t, lojasfalsas.Programa("firefox", "Firefox", "147.0-1"), lojasfalsas.Antiga("firefox", "19"), lojasfalsas.Peca("core24"), lojasfalsas.Antiga("core24", "4"),
		lojasfalsas.Antiga("de-arquivo", "x1"), lojasfalsas.Antiga("estranho", "3; rm"))
	livre := int64(10 << 30)
	run := &runnerGravador{livre: &livre}
	bin := filepath.Join(t.TempDir(), "flatpak")
	if err := os.WriteFile(bin, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	// A pasta de downloads: o arquivo da versão em uso tem dois nomes; o da que saiu, só este.
	cache, uso := t.TempDir(), t.TempDir()
	for p, n := range map[string]int{filepath.Join(uso, "firefox_20.snap"): 100, filepath.Join(cache, "da-que-saiu"): 3 << 20} {
		if err := os.WriteFile(p, make([]byte, n), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Link(filepath.Join(uso, "firefox_20.snap"), filepath.Join(cache, "da-em-uso")); err != nil {
		t.Fatal(err)
	}
	c := &Cleaner{DataDir: t.TempDir(), Run: run, SnapCache: cache, now: time.Now, free: func() int64 { return livre }, Stores: linuxapps.Stores{Run: run, Snapd: linuxapps.Snapd{Socket: s.Socket}, Flatpak: bin}}
	old := lookTool
	t.Cleanup(func() { lookTool = old })
	lookTool = func(paths ...string) string { return paths[0] }
	out, err := c.Clean(context.Background(), jobs.CleanupParams{Items: []string{jobs.CleanupComponents}})
	if err != nil {
		t.Fatal(err)
	}
	quer := []string{"/usr/bin/journalctl --vacuum-size=200M", "/usr/bin/snap remove core24 --revision=4", "/usr/bin/snap remove de-arquivo --revision=x1", "/usr/bin/snap remove firefox --revision=19",
		"/usr/bin/flatpak uninstall --system --unused -y --noninteractive"}
	if !slices.Equal(run.chamadas, quer) {
		t.Errorf("chamadas: %q", run.chamadas)
	}
	if !strings.Contains(out, "componentes antigos do sistema: 8 MB; 3 versão(ões) antiga(s) de programas do Snap") {
		t.Errorf("resumo: %s", out)
	}
	if l, _ := os.ReadDir(cache); len(l) != 1 || l[0].Name() != "da-em-uso" {
		t.Errorf("a pasta de downloads: %v", l)
	}
}
