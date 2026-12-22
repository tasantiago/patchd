package agent

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/jobs"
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

// A correção rápida: recusada (nada mudou), falha e sucesso voltam cada uma com o seu estado.
func TestRunQuickFixes(t *testing.T) {
	a := &Agent{Logger: slog.New(slog.NewTextHandler(io.Discard, nil))}
	a.defaults()
	a.QuickFix = func(_ context.Context, p jobs.QuickFixParams) (string, error) {
		switch p.Fix {
		case jobs.QuickFixPolicy:
			return "", fmt.Errorf("%w: outro sistema", jobs.ErrRefused)
		case jobs.QuickFixDNS:
			return "até aqui", errors.New("quebrou")
		}
		return "fila vazia", nil
	}
	out := a.runQuickFixes(t.Context(), []acceptedQuickFix{{1, jobs.QuickFixParams{Fix: jobs.QuickFixPolicy}}, {2, jobs.QuickFixParams{Fix: jobs.QuickFixDNS}}, {3, jobs.QuickFixParams{Fix: jobs.QuickFixPrint}}})
	quer := []string{protocol.JobResultRejected, protocol.JobResultFailed, protocol.JobResultOK}
	for i, q := range quer {
		if out[i].Result.Status != q || out[i].ID != int64(i+1) {
			t.Errorf("%d: %+v", i, out[i])
		}
	}
	if d := out[1].Result.Detail; !strings.Contains(d, "quebrou") || !strings.Contains(d, "até aqui") {
		t.Errorf("detalhe: %q", d)
	}
	// A de segurança adianta o check-in, com a leitura nova; a do atendimento, não.
	select {
	case <-a.wakeChan():
		t.Error("a correção do atendimento não adianta o check-in")
	default:
	}
	a.runQuickFixes(t.Context(), []acceptedQuickFix{{4, jobs.QuickFixParams{Fix: jobs.SecurityFixFirewall}}})
	select {
	case <-a.wakeChan():
		if r, _ := a.wakeReason.Load().(string); r != ReasonSecurity {
			t.Errorf("motivo: %q", r)
		}
	default:
		t.Error("a correção de segurança adianta o check-in")
	}
}

// O recado: vai à tela, e o resultado diz a quem; a tela sem ninguém é falha.
func TestRunMessages(t *testing.T) {
	a := &Agent{Logger: slog.New(slog.NewTextHandler(io.Discard, nil))}
	a.defaults()
	a.Message = func(_ context.Context, p jobs.MessageParams) (string, error) {
		if p.Text == "ninguém" {
			return "", errors.New("ninguém com a sessão aberta")
		}
		return "ana", nil
	}
	out := a.runMessages(t.Context(), []acceptedMessage{{1, jobs.MessageParams{Text: "bom dia", By: "bia"}}, {2, jobs.MessageParams{Text: "ninguém", By: "bia"}}})
	if len(out) != 2 || out[0].Result.Status != protocol.JobResultOK || out[0].Result.Detail != "na tela de ana" || out[1].Result.Status != protocol.JobResultFailed || out[1].ID != 2 {
		t.Errorf("%+v", out)
	}
}
