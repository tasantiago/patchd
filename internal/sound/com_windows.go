package sound

import (
	"errors"
	"syscall"
	"unsafe"

	ole "github.com/go-ole/go-ole"
	"golang.org/x/sys/windows"

	"github.com/tasantiago/patchd/internal/wincom"
)

// O áudio do Windows (Core Audio) só se alcança pelo COM sem IDispatch: cada função é uma posição na tabela do
// objeto. As posições são as dos cabeçalhos mmdeviceapi.h, endpointvolume.h e audiopolicy.h.

var (
	clsidEnumerator = ole.NewGUID("{BCDE0395-E52F-467C-8E3D-C4579291692E}")
	iidEnumerator   = ole.NewGUID("{A95664D2-9614-4F35-A746-DE8DB63617E6}")
	iidVolume       = ole.NewGUID("{5CDF2C82-841E-4546-9722-0CF74078229A}")
	iidSessions     = ole.NewGUID("{77AA99A0-1BD6-484F-8BC7-2C654C9A9B6F}")
	iidSession2     = ole.NewGUID("{BFB7FF88-7239-4FC9-8FA2-07C950BE9C6D}")
	iidAppVolume    = ole.NewGUID("{87CE5498-68D6-44E5-9215-6DA47EF883D8}")

	procClear = windows.NewLazySystemDLL("ole32.dll").NewProc("PropVariantClear")
)

const (
	flowOut, flowIn = 0, 1 // eRender, eCapture
	roleConsole     = 0
	stateActive     = 1  // DEVICE_STATE_ACTIVE
	clsctxAll       = 23 // CLSCTX_ALL
	notFound        = 0x80070490
	vtLPWSTR        = 31
	maxSteps        = 64 // de zero ao alto: o volume tem uns 50 passos
)

// object é um objeto COM: o começo dele aponta para a tabela de funções.
type object struct{ table *[32]uintptr }

// call chama a função da posição n.
//
//go:uintptrescapes
func (o *object) call(n int, args ...uintptr) error {
	r, _, _ := syscall.SyscallN(o.table[n], append([]uintptr{uintptr(unsafe.Pointer(o))}, args...)...) // #nosec G103 -- o próprio objeto é o primeiro argumento
	if hr := uint32(r); hr&0x80000000 != 0 {                                                           // #nosec G115 -- HRESULT de 32 bits
		return &wincom.Error{Op: "áudio do Windows", HResult: hr}
	}
	return nil
}

func (o *object) release() {
	if o != nil {
		_, _, _ = syscall.SyscallN(o.table[2], uintptr(unsafe.Pointer(o))) // #nosec G103 -- idem
	}
}

// as pede outra interface do mesmo objeto (QueryInterface).
func (o *object) as(iid *ole.GUID) (*object, error) {
	var out *object
	err := o.call(0, uintptr(unsafe.Pointer(iid)), uintptr(unsafe.Pointer(&out))) // #nosec G103 -- a API pede os endereços
	return out, err
}

type propertyKey struct {
	Format windows.GUID
	ID     uint32
}

type propVariant struct {
	Type uint16
	_    [3]uint16
	Val  [2]uintptr
}

// friendlyName: PKEY_Device_FriendlyName, "Fones de ouvido (Jabra)".
var friendlyName = propertyKey{windows.GUID{Data1: 0xa45c254e, Data2: 0xdf1c, Data3: 0x4efd, Data4: [8]byte{0x80, 0x20, 0x67, 0xd1, 0x46, 0xa8, 0x50, 0xe0}}, 14}

// enumerator é o que lista os aparelhos (IMMDeviceEnumerator).
func enumerator() (*object, error) {
	u, err := ole.CreateInstance(clsidEnumerator, iidEnumerator)
	if err != nil {
		return nil, err
	}
	return (*object)(unsafe.Pointer(u)), nil // #nosec G103 -- o mesmo objeto, com a tabela inteira
}

// endpoint é o aparelho padrão do lado; nil: não há nenhum.
func endpoint(e *object, flow uintptr) (*object, error) {
	var d *object
	err := e.call(4, flow, roleConsole, uintptr(unsafe.Pointer(&d))) // #nosec G103 -- GetDefaultAudioEndpoint
	var we *wincom.Error
	if errors.As(err, &we) && we.HResult == notFound {
		return nil, nil
	}
	return d, err
}

func nameOf(d *object) string {
	var store *object
	if d.call(4, 0, uintptr(unsafe.Pointer(&store))) != nil { // #nosec G103 -- OpenPropertyStore, só leitura
		return ""
	}
	defer store.release()
	var v propVariant
	if store.call(5, uintptr(unsafe.Pointer(&friendlyName)), uintptr(unsafe.Pointer(&v))) != nil { // #nosec G103 -- GetValue
		return ""
	}
	defer func() { _, _, _ = procClear.Call(uintptr(unsafe.Pointer(&v))) }() // #nosec G103 -- devolve o texto ao sistema
	if v.Type != vtLPWSTR || v.Val[0] == 0 {
		return ""
	}
	return windows.UTF16PtrToString(*(**uint16)(unsafe.Pointer(&v.Val[0]))) // #nosec G103 -- o texto que o sistema alocou
}

// activate abre um serviço do aparelho (Activate).
func activate(d *object, iid *ole.GUID) (*object, error) {
	var out *object
	err := d.call(3, uintptr(unsafe.Pointer(iid)), clsctxAll, 0, uintptr(unsafe.Pointer(&out))) // #nosec G103 -- a API pede os endereços
	return out, err
}

func volumeOf(d *object) (muted bool, percent int, err error) {
	v, err := activate(d, iidVolume)
	if err != nil {
		return false, -1, err
	}
	defer v.release()
	var m int32
	if err := v.call(15, uintptr(unsafe.Pointer(&m))); err != nil { // #nosec G103 -- GetMute
		return false, -1, err
	}
	n, err := scalar(v)
	return m != 0, n, err
}

func scalar(v *object) (int, error) {
	var f float32
	if err := v.call(9, uintptr(unsafe.Pointer(&f))); err != nil { // #nosec G103 -- GetMasterVolumeLevelScalar
		return -1, err
	}
	return int(min(max(f, 0), 1)*100 + 0.5), nil
}

// raise liga o som do aparelho e sobe o volume, um passo por vez, até dar para ouvir.
func raise(d *object) error {
	v, err := activate(d, iidVolume)
	if err != nil {
		return err
	}
	defer v.release()
	if err := v.call(14, 0, 0); err != nil { // SetMute(FALSE)
		return err
	}
	for range maxSteps {
		if n, err := scalar(v); err != nil || n >= Audible {
			return err
		}
		if err := v.call(17, 0); err != nil { // VolumeStepUp
			return err
		}
	}
	return nil
}

// sessions passa por cada programa no mixer de volume do aparelho.
func sessions(d *object, each func(pid uint32, vol *object)) error {
	m, err := activate(d, iidSessions)
	if err != nil {
		return err
	}
	defer m.release()
	var list *object
	if err := m.call(5, uintptr(unsafe.Pointer(&list))); err != nil { // #nosec G103 -- GetSessionEnumerator
		return err
	}
	defer list.release()
	var n int32
	if err := list.call(3, uintptr(unsafe.Pointer(&n))); err != nil { // #nosec G103 -- GetCount
		return err
	}
	for i := range min(max(n, 0), 200) {
		var s *object
		if list.call(4, uintptr(i), uintptr(unsafe.Pointer(&s))) != nil { // #nosec G103 G115 -- GetSession; i nunca é negativo
			continue
		}
		func() {
			defer s.release()
			c, err := s.as(iidSession2)
			if err != nil {
				return
			}
			defer c.release()
			var pid uint32
			if c.call(14, uintptr(unsafe.Pointer(&pid))) != nil || pid == 0 { // #nosec G103 -- GetProcessId; 0: os sons do sistema
				return
			}
			vol, err := s.as(iidAppVolume)
			if err != nil {
				return
			}
			defer vol.release()
			each(pid, vol)
		}()
	}
	return nil
}

func appMuted(vol *object) bool {
	var m int32
	return vol.call(6, uintptr(unsafe.Pointer(&m))) == nil && m != 0 // #nosec G103 -- ISimpleAudioVolume.GetMute
}

func unmuteApp(vol *object) error { return vol.call(5, 0, 0) } // ISimpleAudioVolume.SetMute(FALSE)

// others: o nome das saídas ligadas.
func outputs(e *object) (names []string) {
	var list *object
	if e.call(3, flowOut, stateActive, uintptr(unsafe.Pointer(&list))) != nil { // #nosec G103 -- EnumAudioEndpoints
		return nil
	}
	defer list.release()
	var n uint32
	if list.call(3, uintptr(unsafe.Pointer(&n))) != nil { // #nosec G103 -- GetCount
		return nil
	}
	for i := range min(n, maxListed) {
		var d *object
		if list.call(4, uintptr(i), uintptr(unsafe.Pointer(&d))) == nil { // #nosec G103 -- Item
			if s := nameOf(d); s != "" {
				names = append(names, s)
			}
			d.release()
		}
	}
	return names
}
