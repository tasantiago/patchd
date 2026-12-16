package agent

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/cmdexec"
	"github.com/tasantiago/patchd/internal/jobs"
	"github.com/tasantiago/patchd/internal/protocol"
)

// O terminal pelo Telegram (docs/terminal.md): a pergunta vai para a tela; com o sim, o
// comando que traz a permissão roda até o prazo; com o não, sem resposta, sem ninguém, outra
// permissão ou depois do prazo, o comando é recusado e nada roda. O comando do painel (sem
// permissão) continua como antes.
func TestPermissaoDoTerminal(t *testing.T) {
	agora := time.Date(2026, 12, 16, 14, 0, 0, 0, time.UTC)
	a := &Agent{Logger: slog.New(slog.NewTextHandler(io.Discard, nil))}
	a.defaults()
	a.now = func() time.Time { return agora }
	rodou := []string{}
	a.Command = func(_ context.Context, p jobs.CommandParams) (cmdexec.Result, error) {
		rodou = append(rodou, p.Command)
		return cmdexec.Result{Output: "ok", ExitCode: 0}, nil
	}
	a.TerminalAsk = func(_ context.Context, p jobs.TerminalAskParams) (string, bool, error) {
		switch p.Reason {
		case "não":
			return `EXEMPLO\ana.souza`, false, nil
		case "ninguém":
			return "", false, errors.New("ninguém logado na máquina")
		}
		return `EXEMPLO\ana.souza`, true, nil
	}
	sim, nao := strings.Repeat("a1", 16), strings.Repeat("b2", 16)
	ask := func(id int64, sess, motivo string) acceptedAsk {
		return acceptedAsk{id: id, p: jobs.TerminalAskParams{Session: sess, Until: agora.Add(jobs.TerminalAskFor), By: "thyago", Reason: motivo}}
	}
	out := a.runTerminalAsks(context.Background(), []acceptedAsk{ask(1, sim, "chamado"), ask(2, nao, "não"), ask(3, strings.Repeat("c3", 16), "ninguém")})
	if len(out) != 3 {
		t.Fatalf("%+v", out)
	}
	if r := out[0].Result; r.Status != protocol.JobResultOK || !strings.Contains(r.Detail, `permitido por EXEMPLO\ana.souza até 2026-12-16T14:15:00Z`) {
		t.Errorf("sim: %+v", r)
	}
	if r := out[1].Result; r.Status != protocol.JobResultFailed || !strings.Contains(r.Detail, `não permitido por EXEMPLO\ana.souza`) {
		t.Errorf("não: %+v", r)
	}
	if r := out[2].Result; r.Status != protocol.JobResultFailed || !strings.Contains(r.Detail, "ninguém logado") {
		t.Errorf("ninguém: %+v", r)
	}

	cmd := func(id int64, consent, texto string) acceptedCommand {
		return acceptedCommand{id: id, p: jobs.CommandParams{Shell: jobs.ShellPowerShell, Command: texto, TimeoutSec: 60, Consent: consent}}
	}
	res := a.runCommands(context.Background(), []acceptedCommand{
		cmd(10, sim, "com-permissao"), cmd(11, nao, "permissao-negada"), cmd(12, strings.Repeat("d4", 16), "permissao-de-outra-maquina"), cmd(13, "", "do-painel"),
	})
	if res[0].Result.Status != protocol.JobResultOK || res[1].Result.Status != protocol.JobResultRejected ||
		res[2].Result.Status != protocol.JobResultRejected || res[3].Result.Status != protocol.JobResultOK {
		t.Fatalf("comandos: %+v", res)
	}
	if !strings.Contains(res[1].Result.Detail, "sem a permissão do usuário desta máquina") {
		t.Errorf("motivo da recusa: %q", res[1].Result.Detail)
	}
	if strings.Join(rodou, ",") != "com-permissao,do-painel" {
		t.Errorf("rodou: %v", rodou)
	}
	// Depois do prazo: recusado.
	agora = agora.Add(jobs.TerminalAskFor)
	if r := a.runCommands(context.Background(), []acceptedCommand{cmd(20, sim, "tarde")}); r[0].Result.Status != protocol.JobResultRejected {
		t.Errorf("depois do prazo: %+v", r)
	}
	if strings.Contains(strings.Join(rodou, ","), "tarde") {
		t.Error("rodou depois do prazo")
	}
}

// Aceitar o job: sem a pergunta (fora do Windows) ou com o terminal desligado, recusado; com o
// prazo vencido, recusado.
func TestAceitarPerguntaDoTerminal(t *testing.T) {
	agora := time.Date(2026, 12, 16, 14, 0, 0, 0, time.UTC)
	a := &Agent{Logger: slog.New(slog.NewTextHandler(io.Discard, nil))}
	a.defaults()
	a.now = func() time.Time { return agora }
	p := jobs.TerminalAskParams{Session: strings.Repeat("a1", 16), Until: agora.Add(jobs.TerminalAskFor), By: "thyago", Reason: "chamado"}
	if why := a.terminalAskRefusal(p); !strings.Contains(why, "não pergunta ao usuário") {
		t.Errorf("sem a pergunta: %q", why)
	}
	a.TerminalAsk = func(context.Context, jobs.TerminalAskParams) (string, bool, error) { return "", true, nil }
	if why := a.terminalAskRefusal(p); !strings.Contains(why, "não pergunta ao usuário") {
		t.Errorf("terminal desligado: %q", why)
	}
	a.Command = func(context.Context, jobs.CommandParams) (cmdexec.Result, error) { return cmdexec.Result{}, nil }
	if why := a.terminalAskRefusal(p); why != "" {
		t.Errorf("bom: %q", why)
	}
	p.Until = agora.Add(-time.Second)
	if why := a.terminalAskRefusal(p); !strings.Contains(why, "prazo pedido já passou") {
		t.Errorf("vencido: %q", why)
	}
}
