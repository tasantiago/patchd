package jobs_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/jobs"
)

// filaFechada: a página é fechada enquanto o job é gravado.
type filaFechada struct {
	filaFalsa
	fecha context.CancelFunc
}

func (f *filaFechada) CreateJob(ctx context.Context, r jobs.Record) error {
	f.fecha()
	if err := ctx.Err(); err != nil {
		return err
	}
	return f.filaFalsa.CreateJob(ctx, r)
}

// O job gravado com a página fechada no meio é respondido como gravado; com ela já fechada, nem começa.
func TestEmitirComAPaginaFechada(t *testing.T) {
	_, priv, _ := jobs.GenerateKey()
	agora := time.Date(2026, 12, 25, 12, 0, 0, 0, time.UTC)
	ctx, fecha := context.WithCancel(t.Context())
	f := &filaFechada{fecha: fecha}
	req := jobs.Request{MachineID: "maq-a", Type: jobs.TypeRescan, TTL: time.Hour, By: "ana"}
	if rec, err := jobs.Issue(ctx, f, priv, req, agora); err != nil || rec.ID != 1 || len(f.gravs) != 1 {
		t.Errorf("fechada no meio: %+v %v", rec, err)
	}
	if _, err := jobs.Issue(ctx, f, priv, req, agora); !errors.Is(err, context.Canceled) || len(f.gravs) != 1 {
		t.Errorf("já fechada: %v, %d gravados", err, len(f.gravs))
	}
}
