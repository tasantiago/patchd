//go:build !windows && !darwin && !linux

package localadmin

import (
	"context"
	"errors"

	"github.com/tasantiago/patchd/internal/protocol"
)

const (
	// Supported: um sistema que o patchd não conhece.
	Supported = false
	// Capability: o que o agente anuncia.
	Capability = protocol.CapabilityLocalAdmin
)

// SetSupport: só no Mac e no Linux.
var SetSupport func(ctx context.Context, account, pw string, old []string) (string, error)

// Refusal: este sistema não troca.
func Refusal() string { return "este sistema não troca a senha do administrador local" }

// Set não existe aqui.
func Set(string) (string, bool, error) { return "", false, errors.New(Refusal()) }
