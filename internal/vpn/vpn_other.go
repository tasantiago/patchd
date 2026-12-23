//go:build !windows && !linux && !darwin

package vpn

import "context"

// Read não sabe ler as VPNs neste sistema.
func Read(context.Context) ([]VPN, error) { return nil, ErrUnknown }
