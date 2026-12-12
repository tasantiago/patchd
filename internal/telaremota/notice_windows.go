package telaremota

import (
	"runtime"
	"sync/atomic"
	"unsafe"

	"golang.org/x/sys/windows"
)

// O aviso fixo no alto da tela, enquanto a sessão durar: quem vê, até quando, e o botão
// Encerrar. Fechar o aviso também encerra. Se o aviso não abrir (uma área de trabalho
// estranha), a sessão segue: o aceite já foi dado, e o fim do prazo vale do mesmo jeito.

var (
	procRegisterClassExW = user32.NewProc("RegisterClassExW")
	procCreateWindowExW  = user32.NewProc("CreateWindowExW")
	procDefWindowProcW   = user32.NewProc("DefWindowProcW")
	procDestroyWindow    = user32.NewProc("DestroyWindow")
	procGetMessageW      = user32.NewProc("GetMessageW")
	procTranslateMessage = user32.NewProc("TranslateMessage")
	procDispatchMessageW = user32.NewProc("DispatchMessageW")
	procPostQuitMessage  = user32.NewProc("PostQuitMessage")
	procLoadCursorW      = user32.NewProc("LoadCursorW")
	procGetSysColorBrush = user32.NewProc("GetSysColorBrush")
)

const (
	wsPopup        = 0x80000000
	wsVisible      = 0x10000000
	wsChild        = 0x40000000
	wsBorder       = 0x00800000
	wsExTopmost    = 0x00000008
	wsExToolWindow = 0x00000080
	bsPushButton   = 0x00000000
	ssLeft         = 0x00000000
	ssCenterImage  = 0x00000200
	wmCommand      = 0x0111
	wmClose        = 0x0010
	wmDestroy      = 0x0002
	idcArrow       = 32512
	colorInfoBk    = 24
	noticeW        = 640
	noticeH        = 40
	buttonID       = 1
)

type wndClassEx struct {
	Size       uint32
	Style      uint32
	WndProc    uintptr
	ClsExtra   int32
	WndExtra   int32
	Instance   windows.Handle
	Icon       windows.Handle
	Cursor     windows.Handle
	Background windows.Handle
	MenuName   *uint16
	ClassName  *uint16
	IconSm     windows.Handle
}

type winMsg struct {
	HWnd    uintptr
	Message uint32
	WParam  uintptr
	LParam  uintptr
	Time    uint32
	X, Y    int32
	Private uint32
}

func showNotice(text string, ended *atomic.Bool) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	// A janela fica na área de trabalho normal da sessão.
	d16, _ := windows.UTF16PtrFromString("Default")
	if desk, _, _ := procOpenDesktopW.Call(uintptr(unsafe.Pointer(d16)), 0, 0, maximumAllowed); desk != 0 {
		_, _, _ = procSetThreadDesktop.Call(desk)
	}
	class, _ := windows.UTF16PtrFromString("patchdTelaAviso")
	var hwnd uintptr
	proc := windows.NewCallback(func(h, m, wp, lp uintptr) uintptr {
		switch uint32(m) { // #nosec G115 -- o número da mensagem do Windows é de 32 bits
		case wmCommand:
			if wp&0xffff == buttonID {
				ended.Store(true)
				_, _, _ = procDestroyWindow.Call(h)
				return 0
			}
		case wmClose:
			ended.Store(true)
			_, _, _ = procDestroyWindow.Call(h)
			return 0
		case wmDestroy:
			_, _, _ = procPostQuitMessage.Call(0)
			return 0
		}
		r, _, _ := procDefWindowProcW.Call(h, m, wp, lp)
		return r
	})
	cursor, _, _ := procLoadCursorW.Call(0, idcArrow)
	brush, _, _ := procGetSysColorBrush.Call(colorInfoBk)
	wc := wndClassEx{Size: uint32(unsafe.Sizeof(wndClassEx{})), WndProc: proc, Cursor: windows.Handle(cursor), Background: windows.Handle(brush), ClassName: class}
	if r, _, _ := procRegisterClassExW.Call(uintptr(unsafe.Pointer(&wc))); r == 0 {
		return
	}
	sw, _ := screenSize()
	x := max((sw-noticeW)/2, 0)
	title, _ := windows.UTF16PtrFromString("patchd: Tela remota")
	hwnd, _, _ = procCreateWindowExW.Call(wsExTopmost|wsExToolWindow, uintptr(unsafe.Pointer(class)), uintptr(unsafe.Pointer(title)),
		wsPopup|wsVisible|wsBorder, uintptr(x), 0, noticeW, noticeH, 0, 0, 0, 0)
	if hwnd == 0 {
		return
	}
	static, _ := windows.UTF16PtrFromString("STATIC")
	button, _ := windows.UTF16PtrFromString("BUTTON")
	t16, _ := windows.UTF16PtrFromString(text)
	b16, _ := windows.UTF16PtrFromString("Encerrar")
	_, _, _ = procCreateWindowExW.Call(0, uintptr(unsafe.Pointer(static)), uintptr(unsafe.Pointer(t16)), wsChild|wsVisible|ssLeft|ssCenterImage,
		4, 4, noticeW-120, noticeH-10, hwnd, 0, 0, 0)
	_, _, _ = procCreateWindowExW.Call(0, uintptr(unsafe.Pointer(button)), uintptr(unsafe.Pointer(b16)), wsChild|wsVisible|bsPushButton,
		noticeW-108, 6, 100, noticeH-14, hwnd, buttonID, 0, 0)
	var m winMsg
	for {
		r, _, _ := procGetMessageW.Call(uintptr(unsafe.Pointer(&m)), 0, 0, 0)
		if int32(r) <= 0 { // #nosec G115 -- GetMessage devolve -1, 0 ou positivo
			return
		}
		_, _, _ = procTranslateMessage.Call(uintptr(unsafe.Pointer(&m)))
		_, _, _ = procDispatchMessageW.Call(uintptr(unsafe.Pointer(&m)))
	}
}
