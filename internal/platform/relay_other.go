//go:build !linux

package platform

import "os"

// relayNeeded: só no Linux.
func relayNeeded() string { return "" }

// Relay e RelayInside: só no Linux.
func Relay(args []string, stdin, stdout, stderr *os.File) int { return 2 }

func RelayInside(args []string, stdin, stdout, stderr *os.File) int { return 2 }
