//go:build !windows && !darwin

package tempadmin

// New: nil, porque no Linux o administrador é outra coisa (o sudo).
func New(string, func(string, ...any)) *Keeper { return nil }
