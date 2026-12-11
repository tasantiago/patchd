//go:build linux

package cleanup

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/jobs"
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
	tem = map[string]bool{}
	if out, _ := c.Clean(context.Background(), jobs.CleanupParams{Items: []string{jobs.CleanupUpdateCache}}); !strings.Contains(out, "sem apt nem dnf") {
		t.Errorf("sem ferramenta: %s", out)
	}
	// A falha da ferramenta vai para o resumo.
	tem = map[string]bool{"/usr/bin/journalctl": true}
	run.err = errors.New("journalctl: permissão negada")
	if out, _ := c.Clean(context.Background(), jobs.CleanupParams{Items: []string{jobs.CleanupComponents}}); !strings.Contains(out, "1 MB; journalctl: permissão negada") {
		t.Errorf("falha: %s", out)
	}
}
