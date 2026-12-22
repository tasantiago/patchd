//go:build !windows && !linux && !darwin

package quickfix

import "context"

type noSystem struct{}

func (noSystem) fix(context.Context, *Fixer, string) (string, error) { return "", ErrNotHere }

func newSystem() system { return noSystem{} }
