//go:build !windows && !linux && !darwin

package userapp

import (
	"context"
	"time"
)

// OpenRequests: o pedido de abrir a página entre execuções é do Windows (o atalho da área
// de trabalho), do Linux e do Mac (open_unix.go); nos outros, nenhum pedido chega.
func OpenRequests(context.Context) (<-chan struct{}, error) { return nil, nil }

// RequestOpen: só no Windows, no Linux e no Mac.
func RequestOpen(time.Duration) bool { return false }
