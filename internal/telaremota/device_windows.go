package telaremota

import (
	"errors"
	"flag"
	"fmt"
	"image"
	"io"
	"os"
	"runtime"
	"sync/atomic"
	"time"
	"unicode/utf16"
	"unsafe"

	"golang.org/x/sys/windows"

	"github.com/tasantiago/patchd/internal/protocol"
)

// O auxiliar (patchd-agent.exe tela-auxiliar), na sessão do usuário: captura a tela principal
// pela GDI, injeta o mouse e o teclado pelo SendInput e mostra o aviso fixo com o botão
// Encerrar. Antes de cada captura e de cada entrada, a thread vai para a área de trabalho que
// está recebendo a entrada (a normal, a do UAC ou a de bloqueio).

var (
	user32 = windows.NewLazySystemDLL("user32.dll")
	gdi32  = windows.NewLazySystemDLL("gdi32.dll")

	procGetDC                    = user32.NewProc("GetDC")
	procReleaseDC                = user32.NewProc("ReleaseDC")
	procGetSystemMetrics         = user32.NewProc("GetSystemMetrics")
	procOpenInputDesktop         = user32.NewProc("OpenInputDesktop")
	procOpenDesktopW             = user32.NewProc("OpenDesktopW")
	procSetThreadDesktop         = user32.NewProc("SetThreadDesktop")
	procCloseDesktop             = user32.NewProc("CloseDesktop")
	procOpenWindowStationW       = user32.NewProc("OpenWindowStationW")
	procSetProcessWindowStation  = user32.NewProc("SetProcessWindowStation")
	procSetProcessDpiAwarenessCt = user32.NewProc("SetProcessDpiAwarenessContext")
	procSetProcessDPIAware       = user32.NewProc("SetProcessDPIAware")
	procSendInput                = user32.NewProc("SendInput")
	procGetCursorInfo            = user32.NewProc("GetCursorInfo")
	procGetIconInfo              = user32.NewProc("GetIconInfo")
	procDrawIconEx               = user32.NewProc("DrawIconEx")

	procCreateCompatibleDC     = gdi32.NewProc("CreateCompatibleDC")
	procCreateCompatibleBitmap = gdi32.NewProc("CreateCompatibleBitmap")
	procSelectObject           = gdi32.NewProc("SelectObject")
	procBitBlt                 = gdi32.NewProc("BitBlt")
	procGetDIBits              = gdi32.NewProc("GetDIBits")
	procDeleteObject           = gdi32.NewProc("DeleteObject")
	procDeleteDC               = gdi32.NewProc("DeleteDC")
)

const (
	smCxScreen      = 0
	smCyScreen      = 1
	srcCopy         = 0x00CC0020
	captureBlt      = 0x40000000
	dibRGBColors    = 0
	biRGB           = 0
	maximumAllowed  = 0x02000000
	cursorShowing   = 0x00000001
	diNormal        = 0x0003
	inputMouse      = 0
	inputKeyboard   = 1
	mouseMove       = 0x0001
	mouseLeftDown   = 0x0002
	mouseLeftUp     = 0x0004
	mouseRightDown  = 0x0008
	mouseRightUp    = 0x0010
	mouseWheel      = 0x0800
	mouseAbsolute   = 0x8000
	keyExtended     = 0x0001
	keyUp           = 0x0002
	keyUnicode      = 0x0004
	wheelDelta      = 120
	dpiPerMonitorV2 = ^uintptr(3) // DPI_AWARENESS_CONTEXT_PER_MONITOR_AWARE_V2 = (HANDLE)-4
)

type bitmapInfoHeader struct {
	Size          uint32
	Width         int32
	Height        int32
	Planes        uint16
	BitCount      uint16
	Compression   uint32
	SizeImage     uint32
	XPelsPerMeter int32
	YPelsPerMeter int32
	ClrUsed       uint32
	ClrImportant  uint32
}

type cursorInfo struct {
	Size   uint32
	Flags  uint32
	Cursor windows.Handle
	X, Y   int32
}

type iconInfo struct {
	Icon     int32
	XHotspot uint32
	YHotspot uint32
	Mask     windows.Handle
	Color    windows.Handle
}

// mouseInput e keybdInput: o MOUSEINPUT e o KEYBDINPUT. input: o INPUT, com o tamanho do
// maior dos dois (o alinhamento do Go é o mesmo do C em 32 e 64 bits).
type mouseInput struct {
	DX, DY    int32
	MouseData uint32
	Flags     uint32
	Time      uint32
	Extra     uintptr
}

type keybdInput struct {
	VK, Scan uint16
	Flags    uint32
	Time     uint32
	Extra    uintptr
}

type input struct {
	Type uint32
	Mi   mouseInput
}

func keyEvent(vk, scan uint16, flags uint32) input {
	in := input{Type: inputKeyboard}
	*(*keybdInput)(unsafe.Pointer(&in.Mi)) = keybdInput{VK: vk, Scan: scan, Flags: flags}
	return in
}

// winDevice: a tela e a entrada de verdade.
type winDevice struct {
	desk     uintptr // a área de trabalho em que a thread está
	ended    *atomic.Bool
	viewOnly bool // modo ver: o auxiliar recusa toda entrada (o agente já não manda)
}

// follow põe a thread na área de trabalho que recebe a entrada agora.
func (d *winDevice) follow() {
	h, _, _ := procOpenInputDesktop.Call(0, 0, maximumAllowed)
	if h == 0 {
		return
	}
	if r, _, _ := procSetThreadDesktop.Call(h); r == 0 {
		_, _, _ = procCloseDesktop.Call(h)
		return
	}
	if d.desk != 0 {
		_, _, _ = procCloseDesktop.Call(d.desk)
	}
	d.desk = h
}

func screenSize() (int, int) {
	w, _, _ := procGetSystemMetrics.Call(smCxScreen)
	h, _, _ := procGetSystemMetrics.Call(smCyScreen)
	return int(w), int(h)
}

// Capture: a tela principal, com o cursor desenhado.
func (d *winDevice) Capture() (*image.RGBA, error) {
	if d.ended.Load() {
		return nil, ErrEndedByUser
	}
	d.follow()
	w, h := screenSize()
	return grab(0, 0, w, h, drawCursor)
}

// grab copia um retângulo da área de trabalho. over, se houver, desenha por cima da cópia.
func grab(x, y, w, h int, over func(dc uintptr)) (*image.RGBA, error) {
	if w <= 0 || h <= 0 || w > 16384 || h > 16384 {
		return nil, fmt.Errorf("tamanho de tela inválido: %dx%d", w, h)
	}
	screen, _, _ := procGetDC.Call(0)
	if screen == 0 {
		return nil, errors.New("sem acesso à tela (GetDC)")
	}
	defer procReleaseDC.Call(0, screen) //nolint:errcheck
	mem, _, _ := procCreateCompatibleDC.Call(screen)
	if mem == 0 {
		return nil, errors.New("CreateCompatibleDC falhou")
	}
	defer procDeleteDC.Call(mem) //nolint:errcheck
	bmp, _, _ := procCreateCompatibleBitmap.Call(screen, uintptr(w), uintptr(h))
	if bmp == 0 {
		return nil, errors.New("CreateCompatibleBitmap falhou")
	}
	defer procDeleteObject.Call(bmp) //nolint:errcheck
	old, _, _ := procSelectObject.Call(mem, bmp)
	if r, _, e := procBitBlt.Call(mem, 0, 0, uintptr(w), uintptr(h), screen, uintptr(x), uintptr(y), srcCopy|captureBlt); r == 0 {
		_, _, _ = procSelectObject.Call(mem, old)
		return nil, fmt.Errorf("copiar a tela (BitBlt): %v", e)
	}
	if over != nil {
		over(mem)
	}
	_, _, _ = procSelectObject.Call(mem, old)
	bi := bitmapInfoHeader{Size: uint32(unsafe.Sizeof(bitmapInfoHeader{})), Width: int32(w), Height: -int32(h), Planes: 1, BitCount: 32, Compression: biRGB} // #nosec G115 -- tamanho conferido acima
	pix := make([]byte, w*h*4)
	if r, _, e := procGetDIBits.Call(mem, bmp, 0, uintptr(h), uintptr(unsafe.Pointer(&pix[0])), uintptr(unsafe.Pointer(&bi)), dibRGBColors); r == 0 {
		return nil, fmt.Errorf("ler a imagem (GetDIBits): %v", e)
	}
	return FromBGRA(pix, w, h), nil
}

// drawCursor desenha o cursor do mouse na cópia (a GDI não o inclui).
func drawCursor(dc uintptr) {
	ci := cursorInfo{Size: uint32(unsafe.Sizeof(cursorInfo{}))}
	if r, _, _ := procGetCursorInfo.Call(uintptr(unsafe.Pointer(&ci))); r == 0 || ci.Flags&cursorShowing == 0 || ci.Cursor == 0 {
		return
	}
	var ii iconInfo
	if r, _, _ := procGetIconInfo.Call(uintptr(ci.Cursor), uintptr(unsafe.Pointer(&ii))); r == 0 {
		return
	}
	if ii.Mask != 0 {
		defer procDeleteObject.Call(uintptr(ii.Mask)) //nolint:errcheck
	}
	if ii.Color != 0 {
		defer procDeleteObject.Call(uintptr(ii.Color)) //nolint:errcheck
	}
	x, y := ci.X-int32(ii.XHotspot), ci.Y-int32(ii.YHotspot) // #nosec G115 -- o ponto quente é pequeno
	// #nosec G115 -- int do C: a coordenada negativa (cursor na borda) vai no registro como o Windows espera
	_, _, _ = procDrawIconEx.Call(dc, uintptr(x), uintptr(y), uintptr(ci.Cursor), 0, 0, 0, 0, diNormal)
}

// vkOf: as teclas da lista fechada (protocol.ScreenKeys): os modificadores e a tecla.
func vkOf(key string) (mods []uint16, vk uint16, ext bool, ok bool) {
	const ctrl, alt, win = 0x11, 0x12, 0x5B
	switch key {
	case "enter":
		return nil, 0x0D, false, true
	case "tab":
		return nil, 0x09, false, true
	case "esc":
		return nil, 0x1B, false, true
	case "backspace":
		return nil, 0x08, false, true
	case "delete":
		return nil, 0x2E, true, true
	case "up":
		return nil, 0x26, true, true
	case "down":
		return nil, 0x28, true, true
	case "left":
		return nil, 0x25, true, true
	case "right":
		return nil, 0x27, true, true
	case "home":
		return nil, 0x24, true, true
	case "end":
		return nil, 0x23, true, true
	case "pageup":
		return nil, 0x21, true, true
	case "pagedown":
		return nil, 0x22, true, true
	case "win":
		return nil, win, true, true
	case "f5":
		return nil, 0x74, false, true
	case "ctrl+a", "ctrl+c", "ctrl+v", "ctrl+x", "ctrl+z":
		return []uint16{ctrl}, uint16(key[len(key)-1] - 'a' + 'A'), false, true
	case "alt+tab":
		return []uint16{alt}, 0x09, false, true
	case "alt+f4":
		return []uint16{alt}, 0x73, false, true
	case "ctrl+shift+esc":
		return []uint16{ctrl, 0x10}, 0x1B, false, true
	case "win+d", "win+r", "win+e":
		return []uint16{win}, uint16(key[len(key)-1] - 'a' + 'A'), false, true
	}
	return nil, 0, false, false
}

func send(ins []input) error {
	if len(ins) == 0 {
		return nil
	}
	n, _, e := procSendInput.Call(uintptr(len(ins)), uintptr(unsafe.Pointer(&ins[0])), unsafe.Sizeof(ins[0]))
	if int(n) != len(ins) {
		return fmt.Errorf("SendInput aplicou %d de %d: %v", n, len(ins), e)
	}
	return nil
}

// Input aplica a entrada (já conferida pelo ServeHelper).
func (d *winDevice) Input(in protocol.ScreenInput) error {
	if d.ended.Load() {
		return ErrEndedByUser
	}
	if d.viewOnly {
		return errors.New("sessão só para ver: entrada recusada")
	}
	d.follow()
	switch in.Kind {
	case protocol.ScreenClick:
		w, h := screenSize()
		if w <= 1 || h <= 1 {
			return errors.New("tamanho de tela inválido")
		}
		x, y := min(in.X, w-1), min(in.Y, h-1)
		nx, ny := int32(x*65535/(w-1)), int32(y*65535/(h-1)) // #nosec G115 -- até 65535
		move := input{Type: inputMouse, Mi: mouseInput{DX: nx, DY: ny, Flags: mouseMove | mouseAbsolute}}
		down, up := uint32(mouseLeftDown), uint32(mouseLeftUp)
		if in.Button == protocol.ScreenRight {
			down, up = mouseRightDown, mouseRightUp
		}
		click := []input{move, {Type: inputMouse, Mi: mouseInput{DX: nx, DY: ny, Flags: down | mouseAbsolute}},
			{Type: inputMouse, Mi: mouseInput{DX: nx, DY: ny, Flags: up | mouseAbsolute}}}
		if in.Button == protocol.ScreenDouble {
			click = append(click, click[1], click[2])
		}
		return send(click)
	case protocol.ScreenScroll:
		return send([]input{{Type: inputMouse, Mi: mouseInput{MouseData: uint32(int32(in.Delta * wheelDelta)), Flags: mouseWheel}}}) // #nosec G115 -- -10 a 10 dentes
	case protocol.ScreenText:
		var ins []input
		for _, u := range utf16.Encode([]rune(in.Text)) {
			ins = append(ins, keyEvent(0, u, keyUnicode), keyEvent(0, u, keyUnicode|keyUp))
		}
		return send(ins)
	case protocol.ScreenKey:
		mods, vk, ext, ok := vkOf(in.Key)
		if !ok {
			return fmt.Errorf("tecla %q sem código", in.Key)
		}
		var fl uint32
		if ext {
			fl = keyExtended
		}
		var ins []input
		for _, m := range mods {
			ins = append(ins, keyEvent(m, 0, 0))
		}
		ins = append(ins, keyEvent(vk, 0, fl), keyEvent(vk, 0, fl|keyUp))
		for i := len(mods) - 1; i >= 0; i-- {
			ins = append(ins, keyEvent(mods[i], 0, keyUp))
		}
		return send(ins)
	}
	return fmt.Errorf("entrada %q desconhecida", in.Kind)
}

// RunHelper é o "patchd-agent.exe tela-auxiliar": liga-se à estação de janelas da sessão,
// abre o aviso na tela e atende o agente por stdin e stdout até o fim.
func RunHelper(args []string, in io.Reader, out io.Writer) error {
	fs := flag.NewFlagSet("tela-auxiliar", flag.ContinueOnError)
	by := fs.String("por", "", "quem vê a tela")
	mode := fs.String("modo", "", "ver ou controlar")
	until := fs.String("ate", "", "o fim da sessão (RFC 3339)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	end, err := time.Parse(time.RFC3339, *until)
	if err != nil {
		return fmt.Errorf("-ate inválido: %w", err)
	}
	// Garantia: o auxiliar não passa do fim da sessão, nem se o agente esquecer dele.
	go func() {
		time.Sleep(time.Until(end) + time.Minute)
		os.Exit(3)
	}()
	if r, _, _ := procSetProcessDpiAwarenessCt.Call(dpiPerMonitorV2); r == 0 {
		_, _, _ = procSetProcessDPIAware.Call() // Windows mais antigo: o tamanho real da tela
	}
	ws16, _ := windows.UTF16PtrFromString("WinSta0")
	if ws, _, e := procOpenWindowStationW.Call(uintptr(unsafe.Pointer(ws16)), 0, maximumAllowed); ws == 0 {
		return fmt.Errorf("abrir a estação de janelas: %v", e)
	} else if r, _, e := procSetProcessWindowStation.Call(ws); r == 0 {
		return fmt.Errorf("usar a estação de janelas: %v", e)
	}
	ended := &atomic.Bool{}
	what := "vendo"
	if *mode == "controlar" {
		what = "vendo e controlando"
	}
	go showNotice(fmt.Sprintf("  patchd: %s está %s a sua tela, até as %s.", sanitize(*by), what, end.Local().Format("15:04")), ended)
	runtime.LockOSThread() // a captura e a entrada ficam numa thread só (a área de trabalho é da thread)
	defer runtime.UnlockOSThread()
	return ServeHelper(in, out, &winDevice{ended: ended, viewOnly: *mode != "controlar"})
}
