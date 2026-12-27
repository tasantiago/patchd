package api_test

import (
	"context"
	"errors"
	"time"

	"github.com/tasantiago/patchd/internal/integrations/applebusiness"
)

// sincronizaApple espera a vez: a trava da sincronização é do banco inteiro, e os testes de outro pacote usam o mesmo.
func sincronizaApple(ctx context.Context, svc *applebusiness.Service, by string) error {
	for i := 0; ; i++ {
		err := svc.Sync(ctx, by)
		if !errors.Is(err, applebusiness.ErrBusy) || i == 300 {
			return err
		}
		time.Sleep(100 * time.Millisecond)
	}
}
