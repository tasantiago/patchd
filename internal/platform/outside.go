package platform

import (
	"context"
	"fmt"
	"math"
	"os"
	"runtime"
	"strings"
	"sync/atomic"
	"time"
)

// Fora das proteções do serviço (docs/linux.md). No Linux, a unidade do agente (cmd/agent/systemd.go) vê /home só para leitura e um /tmp
// que é só dela: bom para o agente, errado para o que a TI manda fazer no computador da pessoa. Um comando do terminal não apagava um
// arquivo da pasta dela, e o /tmp aparecia vazio. O que precisa do computador como ele é roda numa unidade transitória do systemd, como
// as instalações de pacote (internal/patch).

const (
	systemdRunPath = "/usr/bin/systemd-run"
	systemctlPath  = "/usr/bin/systemctl"
	systemBusPath  = "/run/dbus/system_bus_socket" // o systemd-run --wait fala por ele; um contêiner mínimo não o tem
)

// Unit descreve a unidade em que o comando roda.
type Unit struct {
	Dir     string        // a pasta em que ele começa; vazio: a raiz
	Env     []string      // NOME=valor
	Timeout time.Duration // passado ele, o systemd encerra a unidade inteira, mesmo que o agente tenha saído; 0: sem prazo
}

// Command é o que se executa para rodar um programa fora das proteções do serviço, ou o próprio programa quando não há de que sair.
type Command struct {
	Name string
	Args []string
	unit string
}

var unitSeq atomic.Uint64

// Outside monta o comando. Só muda alguma coisa no serviço do Linux: num terminal, no Windows e no macOS, é o próprio programa.
func Outside(u Unit, name string, args ...string) Command {
	if !confined() {
		return Command{Name: name, Args: args}
	}
	return outside(u, fmt.Sprintf("patchd-fora-%d-%d", os.Getpid(), unitSeq.Add(1)), relayNeeded(), name, args)
}

func confined() bool {
	if runtime.GOOS != "linux" || os.Getenv("PATCHD_SERVICE_MANAGER") != "systemd" {
		return false
	}
	for _, p := range []string{systemdRunPath, systemctlPath, systemBusPath} {
		if _, err := os.Stat(p); err != nil {
			return false
		}
	}
	return true
}

// outside: self é o agente, quando é preciso passar por ele (relayNeeded).
func outside(u Unit, unit, self, name string, args []string) Command {
	// --pipe: a saída vem direto; --wait: o código de saída também; --collect: a unidade que falhou não fica na lista de quebradas.
	run := []string{"--quiet", "--wait", "--pipe", "--collect", "--unit=" + unit, "--description=patchd: comando pedido pela TI",
		"--property=TimeoutStopSec=5"}
	if u.Dir != "" {
		run = append(run, "--property=WorkingDirectory="+u.Dir) // e não --working-directory: o systemd 239 (RHEL 8) não o conhece
	}
	if u.Timeout > 0 {
		run = append(run, fmt.Sprintf("--property=RuntimeMaxSec=%d", int(math.Ceil(u.Timeout.Seconds()))))
	}
	for _, e := range u.Env {
		run = append(run, "--setenv="+e)
	}
	run = append(run, "--")
	if self != "" {
		run = append(run, self, relayInsideCommand)
	}
	run = append(run, name)
	for _, a := range args {
		// O systemd troca ${NOME} pelo valor da variável dele antes de rodar: num script, o ${arquivo} viraria vazio.
		run = append(run, strings.ReplaceAll(a, "$", "$$"))
	}
	c := Command{Name: systemdRunPath, Args: run, unit: unit}
	if self != "" {
		c.Name, c.Args = self, append([]string{relayCommand}, run...)
	}
	return c
}

// Os comandos do agente que fazem o intermediário (relay_linux.go).
const (
	relayCommand       = "fora"
	relayInsideCommand = "fora-dentro"
)

// SystemdRun é o systemd-run com estes argumentos, do jeito que funciona neste computador: com o SELinux ligado, passa pelo próprio agente. Para quem
// monta a unidade por conta própria e lê a saída (--pipe).
func SystemdRun(args ...string) (name string, argv []string) {
	if self := relayNeeded(); self != "" {
		return self, append([]string{relayCommand}, args...)
	}
	return systemdRunPath, args
}

// Stop encerra o que ainda roda na unidade. Falso: não há unidade, e quem chama encerra o processo dele.
func (c Command) Stop() bool {
	if c.unit == "" {
		return false
	}
	// Fora do contexto de quem chama: é justamente quando ele acabou.
	_, err := ExecRunner{Timeout: 15 * time.Second}.Run(context.Background(), systemctlPath, "stop", c.unit+".service")
	return err == nil
}

// OutsideRunner roda cada comando fora das proteções do serviço, com o prazo dado e o LC_ALL=C do ExecRunner.
type OutsideRunner struct {
	Timeout time.Duration
}

// Run é o do ExecRunner.
func (r OutsideRunner) Run(ctx context.Context, name string, args ...string) ([]byte, error) {
	if !isAbs(name) {
		return nil, fmt.Errorf("comando %q: use o caminho absoluto do executável", name)
	}
	c := Outside(Unit{Env: []string{"LC_ALL=C", "LANG=C"}, Timeout: r.Timeout}, name, args...)
	out, err := ExecRunner(r).Run(ctx, c.Name, c.Args...)
	if ctx.Err() != nil {
		c.Stop()
	}
	return out, err
}
