package quickfix

import (
	"context"
	"fmt"
	"time"

	"golang.org/x/sys/windows"

	"github.com/tasantiago/patchd/internal/platform"
)

var procWTSDisconnectSession = windows.NewLazySystemDLL("wtsapi32.dll").NewProc("WTSDisconnectSession")

// lockSessions desconecta as sessões ativas: o Windows volta à tela de entrada, e os programas de
// quem estava nelas continuam abertos. É o que dá para fazer de fora da sessão: o LockWorkStation
// só vale para quem o chama de dentro.
func lockSessions(ctx context.Context) (int, error) {
	all, err := platform.Sessions()
	if err != nil {
		return 0, err
	}
	n := 0
	for id, active := range all {
		if !active {
			continue
		}
		if r, _, e := procWTSDisconnectSession.Call(0, uintptr(id), 0); r == 0 {
			return n, fmt.Errorf("WTSDisconnectSession na sessão %d: %w", id, e)
		}
		n++
	}
	if n == 0 {
		return 0, nil
	}
	for range 20 { // confere: nenhuma sessão ativa
		if all, err = platform.Sessions(); err != nil {
			return n, err
		}
		open := false
		for _, active := range all {
			open = open || active
		}
		if !open {
			return n, nil
		}
		select {
		case <-ctx.Done():
			return n, ctx.Err()
		case <-time.After(250 * time.Millisecond):
		}
	}
	return n, fmt.Errorf("a sessão continua aberta")
}
