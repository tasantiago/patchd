package ease

import (
	"cmp"
	"context"
	"fmt"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"

	"github.com/tasantiago/patchd/internal/platform"
)

var (
	user32       = windows.NewLazySystemDLL("user32.dll")
	shell32      = windows.NewLazySystemDLL("shell32.dll")
	procParams   = user32.NewProc("SystemParametersInfoW")
	procMetrics  = user32.NewProc("GetSystemMetrics")
	procKeyState = user32.NewProc("GetKeyState")
	procLayouts  = user32.NewProc("GetKeyboardLayoutList")
	procLayoutOf = user32.NewProc("GetKeyboardLayout")
	procDevices  = user32.NewProc("GetRawInputDeviceList")
	procDevice   = user32.NewProc("GetRawInputDeviceInfoW")
	procPost     = user32.NewProc("PostMessageW")
	procAppBar   = shell32.NewProc("SHAppBarMessage")
)

// Os números de SystemParametersInfo. O de gravar um recurso é o seguinte ao de ler.
const (
	getFilterKeys   = 0x32
	getMouseKeys    = 0x36
	getStickyKeys   = 0x3a
	getHighContrast = 0x42
	getDefaultInput = 0x59
	setDefaultInput = 0x5a
	setButtonSwap   = 0x21

	saveIt   = 1 // SPIF_UPDATEINIFILE: na conta da pessoa, para não voltar no próximo início
	tellThem = 2 // SPIF_SENDCHANGE

	swapButton    = 23     // SM_SWAPBUTTON
	remoteSession = 0x1000 // SM_REMOTESESSION
	capsLock      = 0x14
	numLock       = 0x90

	inputLangRequest = 0x50   // WM_INPUTLANGCHANGEREQUEST
	everyWindow      = 0xffff // HWND_BROADCAST

	barState, barPos = 4, 5 // ABM_GETSTATE, ABM_GETTASKBARPOS
	barAutoHide      = 1    // ABS_AUTOHIDE
	bottomEdge       = 3    // ABE_BOTTOM

	keyboardDevice = 1          // RIM_TYPEKEYBOARD
	deviceName     = 0x20000007 // RIDI_DEVICENAME

	layoutsKey = `SYSTEM\CurrentControlSet\Control\Keyboard Layouts`
	filterKey  = `Software\Microsoft\ColorFiltering`
	desktopKey = `Software\Microsoft\Windows\CurrentVersion\Explorer\Advanced`
)

// switches: os recursos cuja estrutura começa pelo tamanho e pelas marcas, em palavras de 4 bytes. A marca 1 é "ligado".
var switches = map[string]struct{ get, words uint32 }{SlowKeys: {getFilterKeys, 6}, Sticky: {getStickyKeys, 2}, MouseKeys: {getMouseKeys, 7}}

func pages() map[string]string {
	return map[string]string{
		PageKeyboard: "ms-settings:easeofaccess-keyboard", PageMouse: "ms-settings:mousetouchpad", PageLanguage: "ms-settings:regionlanguage", PageDisplay: "ms-settings:display",
		PageBar: "ms-settings:taskbar", Magnifier: "ms-settings:easeofaccess-magnifier", Reader: "ms-settings:easeofaccess-narrator",
		Contrast: "ms-settings:easeofaccess-highcontrast", Gray: "ms-settings:easeofaccess-colorfilter", Colors: "ms-settings:easeofaccess-colorfilter", OnScreen: "osk.exe",
	}
}

func parameters(get, words uint32) ([]uint32, error) {
	b := make([]uint32, words)
	b[0] = words * 4
	if r, _, err := procParams.Call(uintptr(get), uintptr(b[0]), uintptr(unsafe.Pointer(&b[0])), 0); r == 0 { // #nosec G103 -- a API pede o endereço da estrutura
		return nil, err
	}
	return b, nil
}

func metric(n uintptr) bool {
	r, _, _ := procMetrics.Call(n)
	return r != 0
}

func read(context.Context) (s State) {
	s.Read = true
	if metric(remoteSession) {
		s.Remote = true
		return s
	}
	add := func(on bool, what string) {
		if on {
			s.On = append(s.On, what)
		}
	}
	for _, what := range []string{SlowKeys, Sticky, MouseKeys} {
		b, err := parameters(switches[what].get, switches[what].words)
		add(err == nil && b[1]&1 != 0, what)
	}
	add(metric(swapButton), Swapped)
	aloud, zoom := helpers()
	add(zoom, Magnifier)
	add(aloud, Reader)
	add(highContrast(), Contrast)
	if on, _ := number(filterKey, "Active"); on == 1 {
		if kind, _ := number(filterKey, "FilterType"); kind == 0 {
			add(true, Gray)
		} else {
			add(true, Colors)
		}
	}
	hidden, _ := number(desktopKey, "HideIcons")
	add(hidden == 1, NoIcons)
	hides, edge, ok := taskbar()
	add(ok && hides, BarHides)
	add(ok && edge != bottomEdge, BarMoved)
	s.Caps, s.NumOff = locks()
	n, ok := keyboards()
	s.NoKeyboard = ok && n == 0
	s.Layout, s.Others = layouts()
	s.CanOff, s.CanUse = []string{SlowKeys, Sticky, MouseKeys, Swapped}, true
	return s
}

func number(key, name string) (uint64, bool) {
	k, err := registry.OpenKey(registry.CURRENT_USER, key, registry.QUERY_VALUE)
	if err != nil {
		return 0, false
	}
	defer k.Close()
	v, _, err := k.GetIntegerValue(name)
	return v, err == nil
}

func highContrast() bool {
	x := struct {
		Size, Flags uint32
		Scheme      *uint16
	}{}
	x.Size = uint32(unsafe.Sizeof(x))
	r, _, _ := procParams.Call(getHighContrast, uintptr(x.Size), uintptr(unsafe.Pointer(&x)), 0) // #nosec G103 -- idem
	return r != 0 && x.Flags&1 != 0
}

// helpers: o Narrador e a Lupa, abertos na sessão desta pessoa.
func helpers() (aloud, zoom bool) {
	var mine uint32
	if windows.ProcessIdToSessionId(windows.GetCurrentProcessId(), &mine) != nil {
		return false, false
	}
	list, _ := platform.Processes()
	for _, p := range list {
		if p.Session == mine {
			aloud = aloud || strings.EqualFold(p.Name, "Narrator.exe")
			zoom = zoom || strings.EqualFold(p.Name, "Magnify.exe")
		}
	}
	return aloud, zoom
}

func taskbar() (hides bool, edge uint32, ok bool) {
	x := struct {
		Size     uint32
		Window   uintptr
		Callback uint32
		Edge     uint32
		Rect     [4]int32
		Param    uintptr
	}{}
	x.Size = uint32(unsafe.Sizeof(x))
	if r, _, _ := procAppBar.Call(barPos, uintptr(unsafe.Pointer(&x))); r == 0 { // #nosec G103 -- idem
		return false, 0, false
	}
	state, _, _ := procAppBar.Call(barState, uintptr(unsafe.Pointer(&x))) // #nosec G103 -- idem
	return state&barAutoHide != 0, x.Edge, true
}

// locks lê o Caps Lock e o Num Lock. O Windows responde pela fila de cada thread, que só anda com as mensagens dela: uma
// thread nova começa com o estado de agora.
func locks() (caps, numOff bool) {
	done := make(chan struct{})
	go func() {
		defer close(done)
		runtime.LockOSThread() // sem soltar: a thread acaba junto
		c, _, _ := procKeyState.Call(capsLock)
		n, _, _ := procKeyState.Call(numLock)
		caps, numOff = c&1 != 0, n&1 == 0
	}()
	<-done
	return caps, numOff
}

// keyboards conta os teclados de verdade; os que os programas de acesso remoto criam não contam.
func keyboards() (n int, ok bool) {
	type device struct {
		Handle windows.Handle
		Kind   uint32
	}
	size, count := unsafe.Sizeof(device{}), uint32(0)
	if r, _, _ := procDevices.Call(0, uintptr(unsafe.Pointer(&count)), size); int32(r) < 0 { // #nosec G103 G115 -- idem; a API devolve -1 na falha
		return 0, false
	}
	list := make([]device, count+4)
	count = uint32(len(list))                                                                             // #nosec G115 -- dezenas
	r, _, _ := procDevices.Call(uintptr(unsafe.Pointer(&list[0])), uintptr(unsafe.Pointer(&count)), size) // #nosec G103 -- idem
	if int32(r) < 0 {                                                                                     // #nosec G115 -- idem
		return 0, false
	}
	for _, d := range list[:min(int(r), len(list))] {
		if d.Kind == keyboardDevice && !strings.Contains(strings.ToUpper(nameOf(d.Handle)), "ROOT#") {
			n++
		}
	}
	return n, true
}

func nameOf(h windows.Handle) string {
	b := make([]uint16, 512)
	n := uint32(len(b))                                                                                             // #nosec G115 -- tamanho fixo
	r, _, _ := procDevice.Call(uintptr(h), deviceName, uintptr(unsafe.Pointer(&b[0])), uintptr(unsafe.Pointer(&n))) // #nosec G103 -- idem
	if int32(r) <= 0 {                                                                                              // #nosec G115 -- a API devolve -1 na falha
		return ""
	}
	return windows.UTF16ToString(b)
}

// loaded são os arranjos desta sessão, como o Windows os numera.
func loaded() []uintptr {
	l := make([]uintptr, 32)
	n, _, _ := procLayouts.Call(uintptr(len(l)), uintptr(unsafe.Pointer(&l[0]))) // #nosec G103 -- idem
	return l[:min(int(n), len(l))]
}

func layoutID(h uintptr) string { return fmt.Sprintf("%08x", uint32(h)) } // #nosec G115 -- o que vale são os 32 bits de baixo

// layouts: o arranjo da janela em uso (o Windows muda todas juntas) e os outros da conta.
func layouts() (now *Layout, others []Layout) {
	var current uintptr
	if w := windows.GetForegroundWindow(); w != 0 {
		if tid, err := windows.GetWindowThreadProcessId(w, nil); err == nil && tid != 0 {
			current, _, _ = procLayoutOf.Call(uintptr(tid))
		}
	}
	if current == 0 {
		_, _, _ = procParams.Call(getDefaultInput, 0, uintptr(unsafe.Pointer(&current)), 0) // #nosec G103 -- idem
	}
	number := numbers()
	of := func(h uintptr) Layout {
		id := layoutNumber(uint32(h), number) // #nosec G115 -- idem
		return Layout{ID: layoutID(h), Name: cmp.Or(layoutNames[id], layoutText(id)), Ours: strings.HasSuffix(id, "0416")}
	}
	if current != 0 {
		l := of(current)
		if l.Name != "" {
			now = &l
		}
	}
	for _, h := range loaded() {
		others = append(others, of(h))
	}
	return now, others
}

// numbers: do número curto ("Layout Id") ao do arranjo. Só os variantes o têm.
func numbers() map[uint32]string {
	out := map[uint32]string{}
	k, err := registry.OpenKey(registry.LOCAL_MACHINE, layoutsKey, registry.ENUMERATE_SUB_KEYS)
	if err != nil {
		return out
	}
	defer k.Close()
	list, _ := k.ReadSubKeyNames(2000)
	for _, id := range list {
		if n, err := strconv.ParseUint(layoutValue(id, "Layout Id"), 16, 32); err == nil {
			out[uint32(n)] = strings.ToLower(id)
		}
	}
	return out
}

func layoutValue(id, name string) string {
	k, err := registry.OpenKey(registry.LOCAL_MACHINE, layoutsKey+`\`+id, registry.QUERY_VALUE)
	if err != nil {
		return ""
	}
	defer k.Close()
	s, _, _ := k.GetStringValue(name)
	return s
}

func layoutText(id string) string {
	if id == "" {
		return ""
	}
	return layoutValue(id, "Layout Text")
}

func off(_ context.Context, what string) error {
	if what == Swapped {
		if r, _, err := procParams.Call(setButtonSwap, 0, 0, saveIt|tellThem); r == 0 {
			return err
		}
		return nil
	}
	x, ok := switches[what]
	if !ok {
		return ErrUnsupported
	}
	b, err := parameters(x.get, x.words)
	if err != nil {
		return err
	}
	b[1] &^= 1
	if r, _, err := procParams.Call(uintptr(x.get+1), uintptr(b[0]), uintptr(unsafe.Pointer(&b[0])), saveIt|tellThem); r == 0 { // #nosec G103 -- idem
		return err
	}
	return nil
}

// use troca o arranjo na sessão toda, como o Windows+Espaço: o das janelas que abrirem e o das abertas.
func use(_ context.Context, id string) error {
	list := loaded()
	i := slices.IndexFunc(list, func(h uintptr) bool { return layoutID(h) == id })
	if i < 0 {
		return ErrUnknown
	}
	h := list[i]
	if r, _, err := procParams.Call(setDefaultInput, 0, uintptr(unsafe.Pointer(&h)), tellThem); r == 0 { // #nosec G103 -- idem
		return err
	}
	if r, _, err := procPost.Call(everyWindow, inputLangRequest, 0, h); r == 0 {
		return err
	}
	return nil
}

func open(_ context.Context, page string) error {
	if page == pages()[OnScreen] {
		dir, err := windows.GetSystemDirectory()
		if err != nil {
			return err
		}
		page = dir + `\` + page
	}
	verb, _ := windows.UTF16PtrFromString("open")
	what, err := windows.UTF16PtrFromString(page)
	if err != nil {
		return err
	}
	return windows.ShellExecute(0, verb, what, nil, nil, windows.SW_SHOWNORMAL)
}
