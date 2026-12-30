package main

import (
	"context"

	"github.com/tasantiago/patchd/internal/jobs"
	"github.com/tasantiago/patchd/internal/localadmin"
	"github.com/tasantiago/patchd/internal/machinebox"
)

// newLocalAdmin: o executor do job admin-local (docs/admin-local.md), com a caixa deste computador.
// nil: o agente não anuncia, e recusa. support, no Linux: quem troca a senha e guarda como a conta ficou.
func newLocalAdmin(boxPriv []byte, support *localadmin.Watch, rotating func(guard int64) (bool, error)) func(context.Context, int64, jobs.LocalAdminParams) (string, error) {
	if !localadmin.Supported || boxPriv == nil || localadmin.Refusal() != "" {
		return nil
	}
	pub, err := machinebox.Public(boxPriv)
	if err != nil {
		return nil
	}
	set := localadmin.SetSupport
	if support != nil {
		set = support.Set
	}
	return localadmin.Runner{
		BoxKeyID:   machinebox.KeyID(pub),
		Open:       func(purpose string, sealed []byte) ([]byte, error) { return machinebox.Open(boxPriv, purpose, sealed) },
		Refusal:    localadmin.Refusal,
		Set:        localadmin.Set,
		SetSupport: set,
		Rotating:   rotating,
	}.Run
}
