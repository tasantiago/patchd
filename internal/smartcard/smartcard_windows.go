package smartcard

import (
	"fmt"
	"unicode/utf16"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	winscard         = windows.NewLazySystemDLL("winscard.dll")
	procEstablish    = winscard.NewProc("SCardEstablishContext")
	procRelease      = winscard.NewProc("SCardReleaseContext")
	procListReaders  = winscard.NewProc("SCardListReadersW")
	procStatusChange = winscard.NewProc("SCardGetStatusChangeW")
)

const (
	scopeUser      = 0
	statePresent   = 0x20
	noService      = 0x8010001D // o serviço só sobe quando uma leitora é ligada
	serviceStopped = 0x8010001E
	noReaders      = 0x8010002E
	maxList        = 16 << 10
)

type readerState struct {
	Name           *uint16
	User           uintptr
	Current, Event uint32
	ATRLen         uint32
	ATR            [36]byte
}

// Readers: as leitoras e os tokens ligados agora. Vazia: nenhum.
func Readers() ([]Reader, error) {
	if err := winscard.Load(); err != nil {
		return nil, ErrUnsupported
	}
	var ctx uintptr
	switch r, _, _ := procEstablish.Call(scopeUser, 0, 0, uintptr(unsafe.Pointer(&ctx))); uint32(r) { // #nosec G103 G115 -- o código de erro tem 32 bits
	case 0:
	case noService, serviceStopped, noReaders:
		return nil, nil
	default:
		return nil, fmt.Errorf("leitoras de cartão: erro 0x%08X", uint32(r)) // #nosec G115 -- idem
	}
	defer func() { _, _, _ = procRelease.Call(ctx) }()
	buf := make([]uint16, maxList)
	size := uint32(maxList)
	switch r, _, _ := procListReaders.Call(ctx, 0, uintptr(unsafe.Pointer(&buf[0])), uintptr(unsafe.Pointer(&size))); uint32(r) { // #nosec G103 G115 -- idem
	case 0:
	case noService, serviceStopped, noReaders:
		return nil, nil
	default:
		return nil, fmt.Errorf("leitoras de cartão: erro 0x%08X", uint32(r)) // #nosec G115 -- idem
	}
	var out []Reader
	for _, name := range split(buf[:min(int(size), len(buf))]) {
		if !real(name) {
			continue
		}
		p, err := windows.UTF16PtrFromString(name)
		if err != nil {
			continue
		}
		st := readerState{Name: p}
		r, _, _ := procStatusChange.Call(ctx, 0, uintptr(unsafe.Pointer(&st)), 1) // #nosec G103 -- idem
		out = append(out, Reader{Name: name, Card: r == 0 && st.Event&statePresent != 0})
	}
	return out, nil
}

// split separa a lista do Windows: textos terminados em zero, e um zero no fim.
func split(b []uint16) (out []string) {
	for len(b) > 0 && b[0] != 0 {
		n := 0
		for n < len(b) && b[n] != 0 {
			n++
		}
		out = append(out, string(utf16.Decode(b[:n])))
		b = b[min(n+1, len(b)):]
	}
	return out
}
