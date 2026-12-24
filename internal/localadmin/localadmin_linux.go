package localadmin

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"strings"
	"time"

	"github.com/tasantiago/patchd/internal/platform"
	"github.com/tasantiago/patchd/internal/protocol"
)

const (
	// Supported: o Linux não tem conta de fábrica com senha; a de suporte vem no pedido.
	Supported = true
	// Capability: o que o agente anuncia.
	Capability = protocol.CapabilityLocalAdminLinux
)

const commandTime = time.Minute

var linux = linuxSupport{root: "/", run: platform.OutsideRunner{Timeout: commandTime}, input: runInput, now: time.Now}

// SetSupport põe a senha na conta de suporte.
var SetSupport = linux.set

// Refusal: por que este computador não troca. O que impede numa conta, quem diz é o SetSupport.
func Refusal() string { return linux.refusal() }

// Set é do Windows.
func Set(string) (string, bool, error) { return "", false, errors.New("só no Windows") }

// runInput roda um programa do sistema fora das proteções do serviço, com a entrada dada, e devolve o que ele escreveu, nas duas saídas.
func runInput(ctx context.Context, stdin, name string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, commandTime)
	defer cancel()
	c := platform.Outside(platform.Unit{Env: []string{"LC_ALL=C", "LANG=C"}, Timeout: commandTime}, name, args...)
	cmd := exec.CommandContext(ctx, c.Name, c.Args...) // #nosec G204 -- programas fixos do sistema
	cmd.Stdin = strings.NewReader(stdin)
	cmd.Env = append(os.Environ(), "LC_ALL=C", "LANG=C")
	cmd.WaitDelay = 3 * time.Second
	out, err := cmd.CombinedOutput()
	if ctx.Err() != nil {
		c.Stop()
	}
	return string(out), err
}
