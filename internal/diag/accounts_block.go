//go:build windows || linux

package diag

import (
	"context"

	"github.com/tasantiago/patchd/internal/hoststate"
	"github.com/tasantiago/patchd/internal/protocol"
)

// accountBlock: o bloco das contas de quem está conectado. O macOS não tem por onde perguntar.
func accountBlock(ask func(ctx context.Context, c *Collector, account string) (protocol.DiagAccount, error)) func(context.Context, *Collector) (func(*protocol.Diagnosis), error) {
	return func(ctx context.Context, c *Collector) (func(*protocol.Diagnosis), error) {
		users, err := hoststate.LoggedUsers(ctx)
		if err != nil {
			return nil, err
		}
		names := make([]string, len(users))
		for i, u := range users {
			names[i] = u.Account
		}
		return askAccounts(ctx, c, names, ask)
	}
}
