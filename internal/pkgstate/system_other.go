//go:build !linux

package pkgstate

func kernelRelease() string   { return "" }
func lockHolder(string) *Busy { return nil }
func bootSpace() *Space       { return nil }
func bootKernels() []string   { return nil }
