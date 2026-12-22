package platform

import (
	"context"
	"fmt"
	"runtime"
	"slices"
	"strings"
	"unsafe"

	"golang.org/x/sys/windows"
)

// EachUserSession chama fn com a conta, o SID e o token de cada pessoa com sessão aberta, uma vez por
// conta, até most. O token se fecha quando fn volta.
func EachUserSession(ctx context.Context, most int, fn func(person, sid string, tok windows.Token)) error {
	var list *windows.WTS_SESSION_INFO
	var n uint32
	if err := windows.WTSEnumerateSessions(0, 0, 1, &list, &n); err != nil {
		return fmt.Errorf("WTSEnumerateSessions: %w", err)
	}
	defer windows.WTSFreeMemory(uintptr(unsafe.Pointer(list))) // #nosec G103 -- a memória é da WTSEnumerateSessions
	var seen []string
	for _, s := range unsafe.Slice(list, n) { // #nosec G103 -- idem, com a contagem que ela deu
		if s.SessionID == 0 || ctx.Err() != nil || len(seen) == most {
			continue
		}
		var tok windows.Token
		if windows.WTSQueryUserToken(s.SessionID, &tok) != nil {
			continue // a tela de login, ou uma sessão sem ninguém
		}
		if u, err := tok.GetTokenUser(); err == nil {
			account, domain, _, err := u.User.Sid.LookupAccount("")
			if person := domain + `\` + account; err == nil && !slices.ContainsFunc(seen, func(x string) bool { return strings.EqualFold(x, person) }) {
				seen = append(seen, person)
				fn(person, u.User.Sid.String(), tok)
			}
		}
		_ = tok.Close()
	}
	return ctx.Err()
}

// AsUser roda fn como a pessoa do token: o que é dela se lê com a identidade dela, e nunca com a do
// agente (SYSTEM). A thread fica presa à goroutine nesse meio-tempo; se o RevertToSelf falhar, ela
// continua presa e o Go a descarta com a goroutine. Passado o prazo de ctx, AsUser volta com o erro dele e
// o que fn fizer depois se perde.
func AsUser[T any](ctx context.Context, tok windows.Token, fn func() (T, error)) (T, error) {
	var none T
	var imp windows.Token
	if err := windows.DuplicateTokenEx(tok, windows.TOKEN_QUERY|windows.TOKEN_IMPERSONATE, nil, windows.SecurityImpersonation, windows.TokenImpersonation, &imp); err != nil {
		return none, fmt.Errorf("DuplicateTokenEx: %w", err)
	}
	type result struct {
		v   T
		err error
	}
	ch := make(chan result, 1)
	go func() { // goroutine própria: se a thread não voltar a ser SYSTEM, ela morre aqui
		defer imp.Close()
		runtime.LockOSThread()
		if err := windows.SetThreadToken(nil, imp); err != nil {
			runtime.UnlockOSThread()
			ch <- result{none, fmt.Errorf("SetThreadToken: %w", err)}
			return
		}
		v, err := fn()
		if rerr := windows.RevertToSelf(); rerr != nil {
			ch <- result{v, fmt.Errorf("RevertToSelf: %w", rerr)}
			return
		}
		runtime.UnlockOSThread()
		ch <- result{v, err}
	}()
	select {
	case r := <-ch:
		return r.v, r.err
	case <-ctx.Done():
		return none, ctx.Err()
	}
}
