//go:build !windows && !darwin

package localadmin

import (
	"context"
	"errors"

	"github.com/tasantiago/patchd/internal/protocol"
)

const (
	// Supported: no Linux não há a conta de administrador de fábrica com senha compartilhada: o root do Ubuntu nasce sem
	// senha.
	Supported = false
	// Capability: o que o agente anuncia.
	Capability = protocol.CapabilityLocalAdmin
)

// SetMac: só no Mac.
var SetMac func(ctx context.Context, account, pw string, old []string) (string, error)

// Refusal: este sistema não troca.
func Refusal() string { return "só o Windows e o macOS trocam a senha do administrador local" }

// Set não existe aqui.
func Set(string) (string, bool, error) { return "", false, errors.New(Refusal()) }
