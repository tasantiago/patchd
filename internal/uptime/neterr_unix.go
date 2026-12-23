//go:build unix

package uptime

import "syscall"

var netFailures = map[failure][]syscall.Errno{
	refused: {syscall.ECONNREFUSED},
	noPath:  {syscall.ENETUNREACH, syscall.EHOSTUNREACH, syscall.ENETDOWN, syscall.EHOSTDOWN},
	cut:     {syscall.ECONNRESET, syscall.ECONNABORTED, syscall.EPIPE},
	blocked: {syscall.EPERM, syscall.EACCES},
}
