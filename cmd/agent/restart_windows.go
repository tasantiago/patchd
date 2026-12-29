package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"time"

	"github.com/tasantiago/patchd/internal/jobs"
	"github.com/tasantiago/patchd/internal/platform"
)

// shutdownExe: o caminho absoluto (o Runner recusa nomes soltos, que seriam resolvidos
// pelo PATH de um processo SYSTEM).
func shutdownExe() string {
	root := os.Getenv("SystemRoot")
	if root == "" {
		root = `C:\Windows`
	}
	return filepath.Join(root, "System32", "shutdown.exe")
}

// newRestart agenda o reinício do job reboot no Windows (Aula 8.7). Na frota do tribunal
// quem instala as atualizações do Windows é o WSUS (RF-30); o patchd cobra o reinício que
// o WSUS deixou pendente. shutdown /r /t: o Windows mostra o aviso a quem estiver logado,
// com o comentário (/c), e o prazo. /d p:2:17 registra no log de eventos (evento 1074) o
// motivo "Sistema operacional: hotfix (planejado)". Um administrador local cancela com
// "shutdown /a"; o agente então informa que o reinício não aconteceu.
// https://learn.microsoft.com/windows-server/administration/windows-commands/shutdown
func newRestart(run platform.Runner) func(ctx context.Context, jobID int64, delay time.Duration) error {
	return func(ctx context.Context, jobID int64, delay time.Duration) error {
		secs := int(delay / time.Second)
		min := int(delay / time.Minute)
		msg := fmt.Sprintf("patchd (job %d): este computador vai reiniciar em %d minuto(s) para concluir atualizações de segurança. Salve seu trabalho.", jobID, min)
		if delay > time.Hour { // hora escolhida pelo usuário (Aula 17.6): o aviso diz a hora
			msg = fmt.Sprintf("patchd (job %d): este computador vai reiniciar às %s para concluir atualizações de segurança, como você escolheu. Salve seu trabalho antes.",
				jobID, time.Now().Add(delay).Format("15:04"))
		}
		_, err := run.Run(ctx, shutdownExe(), "/r", "/t", fmt.Sprint(secs), "/d", "p:2:17", "/c", msg)
		return err
	}
}

// O que o shutdown devolve, conferido no Windows 11, no Server 2022 e no 2025 (docs/bios-config.md, seção 11).
const (
	shutdownNoVariable = 203  // a placa nunca tinha recebido um recado: ele o grava, e não marca o reinício. Na segunda vez, marca
	shutdownNone       = 1116 // nenhum reinício marcado para cancelar. Com /fw, o recado sai do mesmo jeito
	shutdownAlready    = 1190 // já há um reinício marcado, de outro programa. O recado é gravado do mesmo jeito
)

func shutdownCode(err error) int {
	var e *exec.ExitError
	if errors.As(err, &e) {
		return e.ExitCode()
	}
	return 0
}

// newRestartInto agenda o reinício que para na tela da BIOS. O /fw do próprio shutdown deixa um recado à placa (UEFI): na próxima partida, abrir a configuração dela.
// O recado fica mesmo quando o shutdown falha, e aí o próximo reinício, por outro motivo, pararia na BIOS sem ninguém na frente: quem não conseguiu marcar o apaga.
func newRestartInto(_ context.Context, run platform.Runner) (into func(ctx context.Context, jobID int64, delay time.Duration, screen string) error, stayOut func(ctx context.Context, screen string) error) {
	stayOut = func(ctx context.Context, _ string) error {
		if _, err := run.Run(ctx, shutdownExe(), "/a", "/fw"); err != nil && shutdownCode(err) != shutdownNone {
			return err
		}
		return nil
	}
	into = func(ctx context.Context, jobID int64, delay time.Duration, screen string) error {
		if screen != jobs.RebootIntoBIOS {
			return fmt.Errorf("%w: o reinício só sabe parar na tela da BIOS", jobs.ErrRefused)
		}
		msg := fmt.Sprintf("patchd (job %d): este computador vai reiniciar em %d minuto(s) e parar na tela da BIOS, para o atendimento da TI. Salve seu trabalho.", jobID, int(delay/time.Minute))
		mark := func() error {
			_, err := run.Run(ctx, shutdownExe(), "/r", "/fw", "/t", fmt.Sprint(int(delay/time.Second)), "/d", "p:2:4", "/c", msg)
			return err
		}
		err := mark()
		if shutdownCode(err) == shutdownNoVariable {
			err = mark()
		}
		if shutdownCode(err) == shutdownAlready { // quem pediu está na frente do computador: este toma o lugar do outro
			_, _ = run.Run(ctx, shutdownExe(), "/a")
			err = mark()
		}
		if err != nil {
			return errors.Join(fmt.Errorf("a placa deste computador não aceitou o pedido de abrir a BIOS (em modo antigo, sem UEFI, isso não existe): %w", err), stayOut(ctx, screen))
		}
		return nil
	}
	return into, stayOut
}

// newAbortRestart cancela o reinício agendado (Aula 17.6): um reinício pedido para mais
// cedo toma o lugar do que já estava marcado. shutdown /a só cancela o que está no prazo.
func newAbortRestart(run platform.Runner) func(ctx context.Context) error {
	return func(ctx context.Context) error {
		_, err := run.Run(ctx, shutdownExe(), "/a")
		return err
	}
}

// newShutdown agenda o desligar do job desligar (Aula 22.3), em jobs.ShutdownDelay. O agente
// só chama sem ninguém conectado; o comentário fica no log de eventos (evento 1074), com o
// motivo "Sistema operacional: hotfix (planejado)".
func newShutdown(run platform.Runner) func(ctx context.Context, jobID int64) error {
	return func(ctx context.Context, jobID int64) error {
		msg := fmt.Sprintf("patchd (job %d): desligando o computador que o patchd ligou pela rede para atualizar.", jobID)
		_, err := run.Run(ctx, shutdownExe(), "/s", "/t", fmt.Sprint(int(jobs.ShutdownDelay/time.Second)), "/d", "p:2:17", "/c", msg)
		return err
	}
}
