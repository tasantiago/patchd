//go:build !windows

package platform

import "syscall"

const (
	noWait   = syscall.O_NONBLOCK // num cano, a abertura volta na hora
	noFollow = syscall.O_NOFOLLOW
)
