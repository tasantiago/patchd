package macrestart

import (
	"context"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/hoststate"
	"github.com/tasantiago/patchd/internal/macsession"
	"github.com/tasantiago/patchd/internal/platform"
)

// Marca um reinício de verdade para daqui a 50 minutos, confere que ele espera fora do agente e o cancela.
func TestMarcarECancelarDeVerdade(t *testing.T) {
	if os.Geteuid() != 0 || os.Getenv("PATCHD_TEST_CORRECOES") != "1" {
		t.Skip("precisa de root e de PATCHD_TEST_CORRECOES=1: marca um reinício de verdade")
	}
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()
	run := platform.ExecRunner{}
	r := &Restarter{Run: run, Mac: macsession.Mac{Run: run, Users: hoststate.LoggedUsers}, Now: time.Now, Sleep: Sleep, Log: func(msg string, args ...any) { t.Log(append([]any{msg}, args...)...) },
		Tell: func(_ context.Context, _, text string) (string, error) { t.Log(text); return "", nil },
		Start: func(ctx context.Context, name string, args ...string) error {
			cmd := exec.CommandContext(ctx, name, args...)
			return cmd.Run() // sem a saída, como o startDetached do agente
		}}
	t.Logf("FileVault: %t", r.fileVault(ctx))
	if err := r.Schedule(ctx, 1, 50*time.Minute, true); err != nil {
		t.Fatal(err)
	}
	esperando := func() string {
		out, _ := exec.CommandContext(ctx, "/bin/ps", "-axo", "pid=,ppid=,command=").Output()
		for _, l := range strings.Split(string(out), "\n") {
			if strings.Contains(l, "/sbin/shutdown -r +50") {
				return strings.TrimSpace(l)
			}
		}
		return ""
	}
	time.Sleep(time.Second)
	l := esperando()
	t.Logf("esperando a hora: %q", l)
	if err := r.Abort(ctx); err != nil {
		t.Errorf("cancelar: %v", err)
	}
	time.Sleep(time.Second)
	if l == "" || esperando() != "" {
		t.Errorf("marcado: %q; depois de cancelar: %q", l, esperando())
	}
}
