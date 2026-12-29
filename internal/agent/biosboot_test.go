package agent

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/tasantiago/patchd/internal/jobs"
)

// docs/bios-inicializacao.md: a ordem muda uma por vez, a recusa e a falha dizem por quê, e a máquina relida vai antes do resultado.
func TestOrdemDeInicializacaoPorJob(t *testing.T) {
	srv, id, cred := novoServidor(t)
	pub, priv, _ := jobs.GenerateKey()
	var buscas atomic.Int32
	a := agenteDeTeste(t, srv, cred, &buscas, &bytes.Buffer{})
	a.MachineID, a.JobKey = id, pub
	ctx := context.Background()
	a.CheckIn(ctx)
	pede := func() (state, detail string) {
		t.Helper()
		criaJob(t, srv, priv, id, func(j *jobs.Job) { j.Type, j.Params = jobs.TypeBIOSBoot, json.RawMessage(`{"first":"disco"}`) })
		a.CheckIn(ctx)
		a.CheckIn(ctx)
		l, _ := srv.st.Jobs(ctx, id, 1)
		return l[0].State, l[0].Detail
	}
	if s, d := pede(); s != jobs.StateRejected || d == "" {
		t.Errorf("sem saber: %s %s", s, d)
	}
	var err error
	var pedido string
	a.BIOSBoot = func(_ context.Context, _ int64, p jobs.BIOSBootParams) (string, error) {
		pedido = p.First
		return "ordem gravada", err
	}
	if s, d := pede(); s != jobs.StateDone || pedido != "disco" || !strings.Contains(d, "ordem gravada") || !strings.Contains(d, "quando o computador reiniciar") {
		t.Errorf("%s %s %q", s, d, pedido)
	}
	err = fmt.Errorf("%w: não há entrada de disco", jobs.ErrRefused)
	if s, d := pede(); s != jobs.StateRejected || !strings.Contains(d, "não há entrada") {
		t.Errorf("%s %s", s, d)
	}
	err = errors.New("a placa não guardou")
	if s, d := pede(); s != jobs.StateFailed || !strings.Contains(d, "não guardou") {
		t.Errorf("%s %s", s, d)
	}
}
