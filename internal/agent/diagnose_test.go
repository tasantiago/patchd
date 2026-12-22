package agent

import (
	"context"
	"io"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/protocol"
)

// O diagnóstico (docs/diagnostico.md): uma coleta responde a todos os pedidos do ciclo, já
// cortada nos limites, e o detalhe diz quantos blocos faltaram.
func TestRunDiagnoses(t *testing.T) {
	coletas := 0
	a := &Agent{Logger: slog.New(slog.NewTextHandler(io.Discard, nil))}
	a.defaults()
	a.Diagnose = func(context.Context) protocol.Diagnosis {
		coletas++
		d := protocol.Diagnosis{CollectedAt: time.Now(), Errors: []string{"rede: falhou"}}
		for range 200 {
			d.Processes = append(d.Processes, protocol.DiagProcess{Name: "p"})
		}
		return d
	}
	out := a.runDiagnoses(t.Context(), []int64{4, 5})
	if coletas != 1 || len(out) != 2 || out[1].ID != 5 {
		t.Fatalf("%d coletas, %d resultados", coletas, len(out))
	}
	r := out[0].Result
	if r.Status != protocol.JobResultOK || !strings.Contains(r.Detail, "1 bloco(s) sem leitura") || r.Diagnosis == nil || len(r.Diagnosis.Processes) != protocol.MaxDiagProcesses {
		t.Errorf("%+v", r)
	}
}
