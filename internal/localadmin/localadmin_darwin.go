package localadmin

import (
	"context"
	"errors"
	"os/exec"
	"strings"
	"time"

	"github.com/tasantiago/patchd/internal/hoststate"
	"github.com/tasantiago/patchd/internal/protocol"
)

const (
	// Supported: o Mac não tem conta de fábrica; a de suporte vem no pedido.
	Supported = true
	// Capability: o que o agente anuncia.
	Capability = protocol.CapabilityLocalAdminMac
)

var mac = macSupport{exec: runInput, users: hoststate.LoggedUsers}

// SetSupport põe a senha na conta de suporte.
var SetSupport = mac.set

// Valid confere que a senha sorteada vale agora na conta de suporte.
var Valid = mac.valid

// Refusal: todo Mac troca; o que impede é da conta, e quem diz é o SetSupport.
func Refusal() string { return "" }

// Set é do Windows.
func Set(string) (string, bool, error) { return "", false, errors.New("só no Windows") }

// runInput roda um comando do sistema com a entrada dada e devolve o que ele escreveu, nas duas saídas.
func runInput(ctx context.Context, stdin, name string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute) // com o disco sendo cifrado, a troca passa de 15 s
	defer cancel()
	cmd := exec.CommandContext(ctx, name, args...) // #nosec G204 -- programas fixos do sistema
	cmd.Stdin = strings.NewReader(stdin)
	cmd.Env = []string{"PATH=/usr/bin:/bin:/usr/sbin:/sbin", "LC_ALL=C", "HOME=/var/root"}
	cmd.WaitDelay = 3 * time.Second
	out, err := cmd.CombinedOutput()
	return string(out), err
}
