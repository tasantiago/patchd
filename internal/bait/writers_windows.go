package bait

import (
	"unsafe"

	"golang.org/x/sys/windows"

	"github.com/tasantiago/patchd/internal/platform"
)

var procGetProcessIoCounters = windows.NewLazySystemDLL("kernel32.dll").NewProc("GetProcessIoCounters")

// ioCounters é o IO_COUNTERS.
type ioCounters struct {
	ReadOps, WriteOps, OtherOps       uint64
	ReadBytes, WriteBytes, OtherBytes uint64
}

// writes: quanto cada processo já gravou (arquivos, rede e canais, juntos: é o que o Windows conta).
func writes() map[uint32]written {
	list, err := platform.Processes()
	if err != nil {
		return nil
	}
	out := map[uint32]written{}
	for _, p := range list {
		h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, p.PID)
		if err != nil {
			continue
		}
		var c ioCounters
		if r, _, _ := procGetProcessIoCounters.Call(uintptr(h), uintptr(unsafe.Pointer(&c))); r != 0 {
			out[p.PID] = written{p.Name, c.WriteBytes}
		}
		_ = windows.CloseHandle(h)
	}
	return out
}
