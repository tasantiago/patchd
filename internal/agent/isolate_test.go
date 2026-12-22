package agent

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/jobs"
	"github.com/tasantiago/patchd/internal/protocol"
)

func TestRunIsolations(t *testing.T) {
	a := &Agent{Logger: slog.New(slog.NewTextHandler(io.Discard, nil))}
	a.defaults()
	a.Isolate = func(_ context.Context, id int64, p jobs.IsolateParams) (string, error) {
		switch {
		case p.Release:
			return "de volta à rede", nil
		case id == 2:
			return "", fmt.Errorf("%w: este computador é o servidor", jobs.ErrRefused)
		case id == 3:
			return "", errors.New("sem alcance")
		}
		return "isolado", nil
	}
	until := jobs.IsolateParams{Until: time.Now().Add(time.Hour)}
	out := a.runIsolations(t.Context(), []acceptedIsolate{{1, until}, {2, until}, {3, until}, {4, jobs.IsolateParams{Release: true}}})
	for i, want := range []string{protocol.JobResultOK, protocol.JobResultRejected, protocol.JobResultFailed, protocol.JobResultOK} {
		if out[i].ID != int64(i+1) || out[i].Result.Status != want || out[i].Result.Detail == "" {
			t.Errorf("job %d: %+v, quero %s", i+1, out[i], want)
		}
	}
	if r, _ := a.wakeReason.Load().(string); r != ReasonIsolation {
		t.Errorf("o servidor só saberia no próximo check-in: %q", r)
	}
}
