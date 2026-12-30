package chatwin

import (
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

// Só o que o Windows oferece a qualquer programa com janela.
var (
	user32   = windows.NewLazySystemDLL("user32.dll")
	gdi32    = windows.NewLazySystemDLL("gdi32.dll")
	dwmapi   = windows.NewLazySystemDLL("dwmapi.dll")
	shcore   = windows.NewLazySystemDLL("shcore.dll")
	winmm    = windows.NewLazySystemDLL("winmm.dll")
	kernel32 = windows.NewLazySystemDLL("kernel32.dll")

	procBeginPaint          = user32.NewProc("BeginPaint")
	procCallWindowProc      = user32.NewProc("CallWindowProcW")
	procCreateWindowEx      = user32.NewProc("CreateWindowExW")
	procDefWindowProc       = user32.NewProc("DefWindowProcW")
	procDestroyWindow       = user32.NewProc("DestroyWindow")
	procDispatchMessage     = user32.NewProc("DispatchMessageW")
	procDrawText            = user32.NewProc("DrawTextW")
	procEndPaint            = user32.NewProc("EndPaint")
	procEnumDisplayMonitors = user32.NewProc("EnumDisplayMonitors")
	procFlashWindowEx       = user32.NewProc("FlashWindowEx")
	procGetClassName        = user32.NewProc("GetClassNameW")
	procGetClientRect       = user32.NewProc("GetClientRect")
	procGetCursorPos        = user32.NewProc("GetCursorPos")
	procGetDC               = user32.NewProc("GetDC")
	procGetFocus            = user32.NewProc("GetFocus")
	procGetForegroundWindow = user32.NewProc("GetForegroundWindow")
	procGetKeyState         = user32.NewProc("GetKeyState")
	procGetLastInputInfo    = user32.NewProc("GetLastInputInfo")
	procGetMessage          = user32.NewProc("GetMessageW")
	procGetMonitorInfo      = user32.NewProc("GetMonitorInfoW")
	procGetNextDlgTabItem   = user32.NewProc("GetNextDlgTabItem")
	procGetWindowRect       = user32.NewProc("GetWindowRect")
	procGetWindowText       = user32.NewProc("GetWindowTextW")
	procGetWindowTextLength = user32.NewProc("GetWindowTextLengthW")
	procInvalidateRect      = user32.NewProc("InvalidateRect")
	procIsWindowVisible     = user32.NewProc("IsWindowVisible")
	procKillTimer           = user32.NewProc("KillTimer")
	procLoadCursor          = user32.NewProc("LoadCursorW")
	procLoadImage           = user32.NewProc("LoadImageW")
	procMessageBeep         = user32.NewProc("MessageBeep")
	procMonitorFromPoint    = user32.NewProc("MonitorFromPoint")
	procMonitorFromWindow   = user32.NewProc("MonitorFromWindow")
	procMoveWindow          = user32.NewProc("MoveWindow")
	procNotifyWinEvent      = user32.NewProc("NotifyWinEvent")
	procPostMessage         = user32.NewProc("PostMessageW")
	procPostQuitMessage     = user32.NewProc("PostQuitMessage")
	procRegisterClassEx     = user32.NewProc("RegisterClassExW")
	procReleaseCapture      = user32.NewProc("ReleaseCapture")
	procReleaseDC           = user32.NewProc("ReleaseDC")
	procScreenToClient      = user32.NewProc("ScreenToClient")
	procSendMessage         = user32.NewProc("SendMessageW")
	procSetCapture          = user32.NewProc("SetCapture")
	procSetFocus            = user32.NewProc("SetFocus")
	procSetForegroundWindow = user32.NewProc("SetForegroundWindow")
	procSetThreadDpi        = user32.NewProc("SetThreadDpiAwarenessContext")
	procSetTimer            = user32.NewProc("SetTimer")
	procSetWindowLongPtr    = user32.NewProc("SetWindowLongPtrW")
	procSetWindowPos        = user32.NewProc("SetWindowPos")
	procSetWindowText       = user32.NewProc("SetWindowTextW")
	procShowWindow          = user32.NewProc("ShowWindow")
	procSystemParametersInf = user32.NewProc("SystemParametersInfoW")
	procTrackMouseEvent     = user32.NewProc("TrackMouseEvent")
	procTranslateMessage    = user32.NewProc("TranslateMessage")
	procUpdateLayeredWindow = user32.NewProc("UpdateLayeredWindow")

	procBitBlt                = gdi32.NewProc("BitBlt")
	procCreateCompatibleDC    = gdi32.NewProc("CreateCompatibleDC")
	procCreateDIBSection      = gdi32.NewProc("CreateDIBSection")
	procCreateFontIndirect    = gdi32.NewProc("CreateFontIndirectW")
	procCreateSolidBrush      = gdi32.NewProc("CreateSolidBrush")
	procDeleteDC              = gdi32.NewProc("DeleteDC")
	procDeleteObject          = gdi32.NewProc("DeleteObject")
	procGdiFlush              = gdi32.NewProc("GdiFlush")
	procSelectObject          = gdi32.NewProc("SelectObject")
	procSetBkColor            = gdi32.NewProc("SetBkColor")
	procSetBkMode             = gdi32.NewProc("SetBkMode")
	procSetTextColor          = gdi32.NewProc("SetTextColor")
	procDwmSetWindowAttribute = dwmapi.NewProc("DwmSetWindowAttribute")
	procGetDpiForMonitor      = shcore.NewProc("GetDpiForMonitor")
	procPlaySound             = winmm.NewProc("PlaySoundW")
	procGetTickCount          = kernel32.NewProc("GetTickCount")
	procGlobalAlloc           = kernel32.NewProc("GlobalAlloc")
)

const (
	wmDestroy        = 0x0002
	wmSize           = 0x0005
	wmSysCommand     = 0x0112
	wmActivate       = 0x0006
	wmSetFocus       = 0x0007
	wmKillFocus      = 0x0008
	wmPaint          = 0x000F
	wmClose          = 0x0010
	wmEraseBkgnd     = 0x0014
	wmMouseActivate  = 0x0021
	wmDrawItem       = 0x002B
	wmSetFont        = 0x0030
	wmGetObject      = 0x003D
	wmDisplayChange  = 0x007E
	wmNCHitTest      = 0x0084
	wmGetDlgCode     = 0x0087
	wmKeyDown        = 0x0100
	wmChar           = 0x0102
	wmCommand        = 0x0111
	wmTimer          = 0x0113
	wmCtlColorEdit   = 0x0133
	wmCtlColorStatic = 0x0138
	wmMouseMove      = 0x0200
	wmLButtonDown    = 0x0201
	wmLButtonUp      = 0x0202
	wmRButtonUp      = 0x0205
	wmMouseWheel     = 0x020A
	wmMouseHover     = 0x02A1
	wmMouseLeave     = 0x02A3
	wmDPIChanged     = 0x02E0
	wmSettingChange  = 0x001A
	wmApp            = 0x8000
	wmUpdate         = wmApp + 1 // chegou uma View
	wmReveal         = wmApp + 2 // mostrar a janela e pôr o teclado nela
	wmProblem        = wmApp + 3 // a mensagem não foi (ou foi)
	wmShrink         = wmApp + 4 // alguém minimizou a janela pelo Windows

	emGetLineCount = 0x00BA
	emLimitText    = 0x00C5
	emSetSel       = 0x00B1
	emSetMargins   = 0x00D3
	bmClick        = 0x00F5
	enChange       = 0x0300

	wsPopup        = 0x80000000
	wsChild        = 0x40000000
	wsVisible      = 0x10000000
	wsClipChildren = 0x02000000
	wsTabStop      = 0x00010000
	wsVScroll      = 0x00200000
	wsMinimizeBox  = 0x00020000
	wsSysMenu      = 0x00080000

	wsExTopmost     = 0x00000008
	wsExTransparent = 0x00000020
	wsExToolWindow  = 0x00000080
	wsExAppWindow   = 0x00040000
	wsExLayered     = 0x00080000
	wsExNoActivate  = 0x08000000

	esMultiline   = 0x0004
	esAutoVScroll = 0x0040
	bsOwnerDraw   = 0x000B

	csHRedraw    = 0x0002
	csVRedraw    = 0x0001
	csDropShadow = 0x00020000

	swHide           = 0
	swShowNoActivate = 4
	swShow           = 5

	swpNoSize     = 0x0001
	swpNoMove     = 0x0002
	swpNoZOrder   = 0x0004
	swpNoActivate = 0x0010
	hwndTopmost   = ^uintptr(0) // -1

	dtCenter      = 0x1
	dtRight       = 0x2
	dtVCenter     = 0x4
	dtWordBreak   = 0x10
	dtSingleLine  = 0x20
	dtCalcRect    = 0x400
	dtNoPrefix    = 0x800
	dtEditControl = 0x2000
	dtEndEllipsis = 0x8000

	vkTab    = 0x09
	vkReturn = 0x0D
	vkShift  = 0x10
	vkEscape = 0x1B
	vkPrior  = 0x21
	vkNext   = 0x22
	vkEnd    = 0x23
	vkHome   = 0x24
	vkUp     = 0x26
	vkDown   = 0x28

	odsSelected = 0x1
	odsDisabled = 0x4
	odsFocus    = 0x10

	htClient  = 1
	htCaption = 2
)

type (
	point struct{ X, Y int32 }
	size  struct{ CX, CY int32 }
	rect  struct{ Left, Top, Right, Bottom int32 }

	wndClassEx struct {
		Size, Style                        uint32
		WndProc                            uintptr
		ClsExtra, WndExtra                 int32
		Instance, Icon, Cursor, Background uintptr
		MenuName, ClassName                *uint16
		IconSm                             uintptr
	}
	message struct {
		Wnd     uintptr
		Message uint32
		WParam  uintptr
		LParam  uintptr
		Time    uint32
		Pt      point
		Private uint32
	}
	paintStruct struct {
		DC              uintptr
		Erase           int32
		Paint           rect
		Restore, Update int32
		Reserved        [32]byte
	}
	drawItem struct {
		CtlType, CtlID, ItemID, Action, State uint32
		Item, DC                              uintptr
		Rect                                  rect
		Data                                  uintptr
	}
	bitmapInfo struct {
		Size                       uint32
		Width, Height              int32
		Planes, BitCount           uint16
		Compression, SizeImage     uint32
		XPelsPerMeter, YPelsPerMet int32
		ClrUsed, ClrImportant      uint32
		Colors                     [1]uint32
	}
	logFont struct {
		Height, Width, Escapement, Orientation, Weight            int32
		Italic, Underline, StrikeOut, CharSet, OutPrecision, Clip byte
		Quality, PitchAndFamily                                   byte
		FaceName                                                  [32]uint16
	}
	monitorInfo struct {
		Size          uint32
		Monitor, Work rect
		Flags         uint32
	}
	flashInfo struct {
		Size           uint32
		Wnd            uintptr
		Flags          uint32
		Count, Timeout uint32
	}
	trackMouse struct {
		Size, Flags uint32
		Wnd         uintptr
		HoverTime   uint32
	}
	lastInput struct{ Size, Time uint32 }
)

func utf16(s string) *uint16 {
	p, err := windows.UTF16PtrFromString(s)
	if err != nil {
		p, _ = windows.UTF16PtrFromString("")
	}
	return p
}

func lo(v uintptr) int { return int(int16(v & 0xffff)) }       // #nosec G115 -- a palavra baixa, com sinal
func hi(v uintptr) int { return int(int16(v >> 16 & 0xffff)) } // #nosec G115 -- a palavra alta, com sinal

func (r rect) goRect() Rect { return Rect{int(r.Left), int(r.Top), int(r.Right), int(r.Bottom)} }

// ref: a cor como o GDI a quer (0xBBGGRR).
func (c Color) ref() uintptr { return uintptr(c&0xff)<<16 | uintptr(c&0xff00) | uintptr(c>>16&0xff) }

func windowRect(h uintptr) Rect {
	var r rect
	_, _, _ = procGetWindowRect.Call(h, uintptr(unsafe.Pointer(&r)))
	return r.goRect()
}

func clientSize(h uintptr) (w, ht int) {
	var r rect
	_, _, _ = procGetClientRect.Call(h, uintptr(unsafe.Pointer(&r)))
	return int(r.Right), int(r.Bottom)
}

func invalidate(h uintptr) { _, _, _ = procInvalidateRect.Call(h, 0, 0) }

func setTimer(h, id uintptr, ms int) { _, _, _ = procSetTimer.Call(h, id, uintptr(ms), 0) }
func killTimer(h, id uintptr)        { _, _, _ = procKillTimer.Call(h, id) }

func visible(h uintptr) bool {
	r, _, _ := procIsWindowVisible.Call(h)
	return r != 0
}

func windowText(h uintptr) string {
	n, _, _ := procGetWindowTextLength.Call(h)
	buf := make([]uint16, n+1)
	_, _, _ = procGetWindowText.Call(h, uintptr(unsafe.Pointer(&buf[0])), n+1)
	return windows.UTF16ToString(buf)
}

func setText(h uintptr, s string) {
	_, _, _ = procSetWindowText.Call(h, uintptr(unsafe.Pointer(utf16(s))))
}

func shiftDown() bool {
	r, _, _ := procGetKeyState.Call(vkShift)
	return r&0x8000 != 0
}

var monitorSink []Monitor // só a linha da janela lista os monitores

var monitorCallback = windows.NewCallback(func(h, _, _, _ uintptr) uintptr {
	mi := monitorInfo{}
	mi.Size = uint32(unsafe.Sizeof(mi))
	if r, _, _ := procGetMonitorInfo.Call(h, uintptr(unsafe.Pointer(&mi))); r != 0 {
		m := Monitor{Handle: h, Bounds: mi.Monitor.goRect(), Work: mi.Work.goRect(), DPI: 96}
		if procGetDpiForMonitor.Find() == nil {
			var dx, dy uint32
			if r, _, _ := procGetDpiForMonitor.Call(h, 0, uintptr(unsafe.Pointer(&dx)), uintptr(unsafe.Pointer(&dy))); r == 0 && dx > 0 {
				m.DPI = int(dx)
			}
		}
		monitorSink = append(monitorSink, m)
	}
	return 1
})

// monitors e preferDark são trocados nos testes, para simular a mesa de quem tem três telas, ou o tema escuro.
var (
	monitors   = readMonitors
	preferDark = darkApps
)

func readMonitors() []Monitor {
	monitorSink = nil
	_, _, _ = procEnumDisplayMonitors.Call(0, 0, monitorCallback, 0)
	return monitorSink
}

// whereThePersonIs: o monitor da janela em que ela está; sem janela nenhuma na frente, o do mouse.
func whereThePersonIs() uintptr {
	const nearest = 2
	if fg, _, _ := procGetForegroundWindow.Call(); fg != 0 {
		var name [64]uint16
		_, _, _ = procGetClassName.Call(fg, uintptr(unsafe.Pointer(&name[0])), uintptr(len(name)))
		switch windows.UTF16ToString(name[:]) {
		case "Progman", "WorkerW", "Shell_TrayWnd", "Shell_SecondaryTrayWnd": // a área de trabalho e a barra
		default:
			m, _, _ := procMonitorFromWindow.Call(fg, nearest)
			return m
		}
	}
	var p point
	_, _, _ = procGetCursorPos.Call(uintptr(unsafe.Pointer(&p)))
	m, _, _ := procMonitorFromPoint.Call(*(*uintptr)(unsafe.Pointer(&p)), nearest)
	return m
}

// idleTime: há quantos milissegundos ninguém usa o teclado nem o mouse.
func idleMillis() uint32 {
	li := lastInput{Size: uint32(unsafe.Sizeof(lastInput{}))}
	if r, _, _ := procGetLastInputInfo.Call(uintptr(unsafe.Pointer(&li))); r == 0 {
		return 0
	}
	now, _, _ := procGetTickCount.Call()
	return uint32(now) - li.Time // #nosec G115 -- os dois são o mesmo relógio de 32 bits, que dá a volta
}

// animated: a pessoa não desligou os efeitos do Windows (Acessibilidade).
func animated() bool {
	const spiGetClientAreaAnimation = 0x1042
	on := int32(1)
	_, _, _ = procSystemParametersInf.Call(spiGetClientAreaAnimation, 0, uintptr(unsafe.Pointer(&on)), 0)
	return on != 0
}

// highContrast: o tema de alto contraste, em que só valem as cores que a pessoa escolheu.
func highContrast() bool {
	const spiGetHighContrast = 0x0042
	v := struct {
		Size, Flags uint32
		Scheme      uintptr
	}{}
	v.Size = uint32(unsafe.Sizeof(v))
	_, _, _ = procSystemParametersInf.Call(spiGetHighContrast, uintptr(v.Size), uintptr(unsafe.Pointer(&v)), 0)
	return v.Flags&1 != 0
}

func sysColor(i uintptr) Color {
	r, _, _ := user32.NewProc("GetSysColor").Call(i)
	return Color(r&0xff<<16 | r&0xff00 | r>>16&0xff) // #nosec G115 -- uma cor tem 24 bits
}

// contrastTheme usa só as cores do sistema.
func contrastTheme() Theme {
	const window, windowText, highlight, highlightText, face, faceText = 5, 8, 13, 14, 15, 18
	b, t, h, ht, f, ft := sysColor(window), sysColor(windowText), sysColor(highlight), sysColor(highlightText), sysColor(face), sysColor(faceText)
	return Theme{Back: b, Panel: b, Text: t, Muted: t, Border: t, Head: h, Head2: h, HeadText: ht, HeadMuted: ht, Mine: h, Mine2: h, MineText: ht,
		Theirs: b, TheirsText: t, Safe: f, SafeText: ft, Warn: h, WarnText: ht, Accent: h, AccentText: ht, Badge: h, Ring: h}
}

func userDWORD(path, name string, def uint64) uint64 {
	k, err := registry.OpenKey(registry.CURRENT_USER, path, registry.QUERY_VALUE)
	if err != nil {
		return def
	}
	defer k.Close()
	if v, _, err := k.GetIntegerValue(name); err == nil {
		return v
	}
	return def
}

// darkApps: a pessoa usa os programas no modo escuro.
func darkApps() bool {
	return userDWORD(`Software\Microsoft\Windows\CurrentVersion\Themes\Personalize`, "AppsUseLightTheme", 1) == 0
}

// textScale: o "tamanho do texto" da Acessibilidade, de 1 a 2,25.
func textScale() float64 {
	v := userDWORD(`Software\Microsoft\Accessibility`, "TextScaleFactor", 100)
	return float64(min(max(v, 100), 225)) / 100
}

// ring toca o som de mensagem que a pessoa tem no Windows; com o som desligado, nada toca.
func ring() {
	const async, noDefault, system, alias = 0x1, 0x2, 0x200000, 0x10000
	if r, _, _ := procPlaySound.Call(uintptr(unsafe.Pointer(utf16("Notification.IM"))), 0, async|noDefault|system|alias); r == 0 {
		_, _, _ = procMessageBeep.Call(0x40)
	}
}

// flash pisca o botão da barra de tarefas até a janela vir para a frente.
func flash(h uintptr) {
	const all, untilForeground = 0x3, 0xC
	fi := flashInfo{Wnd: h, Flags: all | untilForeground, Count: 5}
	fi.Size = uint32(unsafe.Sizeof(fi))
	_, _, _ = procFlashWindowEx.Call(uintptr(unsafe.Pointer(&fi)))
}
