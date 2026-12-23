package main

import (
	"log/slog"

	"github.com/tasantiago/patchd/internal/filevault"
	"github.com/tasantiago/patchd/internal/hoststate"
	"github.com/tasantiago/patchd/internal/machinebox"
)

// newFileVault: quem cuida do FileVault deste Mac (docs/filevault.md). nil: o agente está sem a caixa deste computador.
func newFileVault(dataDir, machineID string, boxPriv []byte, logger *slog.Logger) *filevault.Keeper {
	pub, err := machinebox.Public(boxPriv)
	if err != nil {
		return nil
	}
	k := filevault.New(dataDir)
	k.Machine, k.BoxKeyID, k.Warn = machineID, machinebox.KeyID(pub), logger.Warn
	k.Open = func(purpose string, sealed []byte) ([]byte, error) { return machinebox.Open(boxPriv, purpose, sealed) }
	k.Users, k.Tell = hoststate.LoggedUsers, macTell()
	return k
}
