//go:build !windows

package errcode

// System é o que o próprio Windows diz deste código: aqui, nada.
func System(uint32) string { return "" }
