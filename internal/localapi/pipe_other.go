//go:build !windows && !linux && !darwin

package localapi

import (
	"context"
	"errors"
	"os"
)

// ErrUnsupported: o canal local só existe no Windows (a loja é de programas do Windows).
var ErrUnsupported = errors.New("o autoatendimento local só existe no Windows")

// Address é onde o canal escuta (para o log).
func Address() string { return PipeName }

// Listen não faz nada fora do Windows.
func Listen(ctx context.Context, handle func(Conn)) error { return ErrUnsupported }

func dial(ctx context.Context) (*os.File, error) { return nil, ErrUnsupported }
