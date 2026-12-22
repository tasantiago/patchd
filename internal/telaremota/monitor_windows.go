package telaremota

import (
	"errors"
	"image"
	"runtime"
	"unsafe"
)

var (
	procGetCursorPos             = user32.NewProc("GetCursorPos")
	procMonitorFromPoint         = user32.NewProc("MonitorFromPoint")
	procGetMonitorInfoW          = user32.NewProc("GetMonitorInfoW")
	procSetThreadDpiAwarenessCtx = user32.NewProc("SetThreadDpiAwarenessContext")
)

const monitorDefaultToPrimary = 1

type winRect struct{ Left, Top, Right, Bottom int32 }

type monitorInfo struct {
	Size          uint32
	Monitor, Work winRect
	Flags         uint32
}

// CaptureMonitor fotografa o monitor em que está o mouse, na sessão de quem chama (a foto da tela
// do pedido de ajuda). É a própria pessoa que pede, e ela confere antes de mandar.
var CaptureMonitor = func() (image.Image, error) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	if procSetThreadDpiAwarenessCtx.Find() == nil { // Windows 10 1607 em diante: o tamanho real da tela
		old, _, _ := procSetThreadDpiAwarenessCtx.Call(dpiPerMonitorV2)
		if old != 0 {
			defer procSetThreadDpiAwarenessCtx.Call(old) //nolint:errcheck
		}
	}
	var pt struct{ X, Y int32 }
	_, _, _ = procGetCursorPos.Call(uintptr(unsafe.Pointer(&pt)))
	// O POINT vai por valor: os dois inteiros de 32 bits num registro só.
	h, _, _ := procMonitorFromPoint.Call(uintptr(uint32(pt.X))|uintptr(uint32(pt.Y))<<32, monitorDefaultToPrimary) // #nosec G115 -- os bits, não o valor
	mi := monitorInfo{Size: uint32(unsafe.Sizeof(monitorInfo{}))}
	if r, _, _ := procGetMonitorInfoW.Call(h, uintptr(unsafe.Pointer(&mi))); h == 0 || r == 0 {
		return nil, errors.New("sem acesso ao monitor")
	}
	m := mi.Monitor
	return grab(int(m.Left), int(m.Top), int(m.Right-m.Left), int(m.Bottom-m.Top), nil)
}
