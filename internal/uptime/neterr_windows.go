package uptime

import (
	"syscall"

	"golang.org/x/sys/windows"
)

var netFailures = map[failure][]syscall.Errno{
	refused: {windows.WSAECONNREFUSED},
	noPath:  {windows.WSAENETUNREACH, windows.WSAEHOSTUNREACH, windows.WSAENETDOWN, windows.WSAEHOSTDOWN},
	cut:     {windows.WSAECONNRESET, windows.WSAECONNABORTED},
	blocked: {windows.WSAEACCES},
}
