//go:build !windows

package meeting

// Supported: fora do Windows, o sistema não diz quem usa o microfone de um jeito confiável.
const Supported = false

// InCall: nunca, fora do Windows.
func InCall() bool { return false }

// Presenting: nunca, fora do Windows.
func Presenting() bool { return false }

// Using: ninguém, fora do Windows.
func Using(string) []string { return nil }
