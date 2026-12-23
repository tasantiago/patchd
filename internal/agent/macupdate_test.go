package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"strings"
	"testing"

	"github.com/tasantiago/patchd/internal/jobs"
	"github.com/tasantiago/patchd/internal/protocol"
)

// docs/macos.md: o job entrega a encomenda a quem cuida dela; fora do macOS, o agente recusa e diz por quê.
func TestEncomendaDaAtualizacaoDoMacOS(t *testing.T) {
	a := &Agent{Logger: slog.New(slog.NewTextHandler(io.Discard, nil)), MachineID: "m1"}
	a.defaults()
	a.MacUpdate = func(_ context.Context, id int64, p jobs.MacUpdateParams) (string, error) {
		switch id {
		case 2:
			return "", fmt.Errorf("%w: não está na lista", jobs.ErrNotPending)
		case 3:
			return "", fmt.Errorf("%w: troca de versão principal", jobs.ErrRefused)
		case 4:
			return "", errors.New("a Apple não respondeu")
		}
		return "encomenda aceita: " + p.Labels()[0], nil
	}
	p := jobs.MacUpdateParams{Updates: []jobs.MacUpdate{{Label: "macOS Tahoe 26.7.5-25G450"}}}
	out := a.runMacUpdates(t.Context(), []acceptedMacUpdate{{1, p}, {2, p}, {3, p}, {4, p}})
	for i, want := range []string{protocol.JobResultOK, protocol.JobResultRejected, protocol.JobResultRejected, protocol.JobResultFailed} {
		if out[i].ID != int64(i+1) || out[i].Result.Status != want || out[i].Result.Detail == "" {
			t.Errorf("job %d: %+v, quero %s", i+1, out[i], want)
		}
	}

	pub, priv, _ := jobs.GenerateKey()
	a.JobKey = pub
	raw, _ := json.Marshal(p)
	now := a.now()
	env, err := jobs.Sign(priv, jobs.Job{ID: 9, MachineID: "m1", Type: jobs.TypeMacUpdate, Params: raw, IssuedAt: now, NotAfter: now.Add(jobs.MinTTL)})
	if err != nil {
		t.Fatal(err)
	}
	var st State
	if acc := a.acceptJobs([]protocol.SignedJob{env}, &st); len(acc.macUpdates) != 1 || !acc.forceScan() || len(st.PendingJobResults) != 0 {
		t.Errorf("no Mac: %+v %+v", acc, st)
	}
	a.MacUpdate, st = nil, State{}
	if acc := a.acceptJobs([]protocol.SignedJob{env}, &st); len(acc.macUpdates) != 0 || len(st.PendingJobResults) != 1 ||
		st.PendingJobResults[0].Result.Status != protocol.JobResultRejected || !strings.Contains(st.PendingJobResults[0].Result.Detail, "só o agente do macOS") {
		t.Errorf("fora do Mac: %+v %+v", acc, st)
	}
}
