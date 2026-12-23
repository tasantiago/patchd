//go:build !windows && !linux && !darwin

package screens

import "context"

// Read não sabe ver as telas neste sistema.
func Read(context.Context) (State, error) { return State{}, ErrUnknown }

// Set não troca o modo aqui.
func Set(context.Context, string) error { return ErrUnknown }
