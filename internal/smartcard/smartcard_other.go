//go:build !windows

package smartcard

// Readers: só no Windows.
func Readers() ([]Reader, error) { return nil, ErrUnsupported }
