package screens

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	user32          = windows.NewLazySystemDLL("user32.dll")
	procBufferSizes = user32.NewProc("GetDisplayConfigBufferSizes")
	procQuery       = user32.NewProc("QueryDisplayConfig")
	procSet         = user32.NewProc("SetDisplayConfig")
	procDeviceInfo  = user32.NewProc("DisplayConfigGetDeviceInfo")
	procSettings    = user32.NewProc("EnumDisplaySettingsExW")
	procChange      = user32.NewProc("ChangeDisplaySettingsExW")
	procMetrics     = user32.NewProc("GetSystemMetrics")
)

const (
	allPaths    = 1 // QDC_ALL_PATHS
	activePaths = 2 // QDC_ONLY_ACTIVE_PATHS

	topologyClone  = 2 // SDC_TOPOLOGY_CLONE
	topologyExtend = 4 // SDC_TOPOLOGY_EXTEND
	applyNow       = 0x80

	remoteSession = 0x1000 // SM_REMOTESESSION

	currentSettings = 0xffffffff // ENUM_CURRENT_SETTINGS
	keepIt          = 1          // CDS_UPDATEREGISTRY
	changesTurn     = 0x80       // DM_DISPLAYORIENTATION
	changesSize     = 0x180000   // DM_PELSWIDTH e DM_PELSHEIGHT
)

// device é um ponto da placa de vídeo: de onde a imagem sai (source) ou aonde chega (target).
type device struct {
	Adapter windows.LUID
	ID      uint32
}

// path é o DISPLAYCONFIG_PATH_INFO: uma imagem que vai até uma tela.
type path struct {
	Source      device
	SourceMode  uint32
	SourceFlags uint32
	Target      device
	TargetMode  uint32
	Technology  uint32
	Rotation    uint32
	Scaling     uint32
	RefreshNum  uint32
	RefreshDen  uint32
	ScanLine    uint32
	Available   int32
	TargetFlags uint32
	Flags       uint32
}

// mode é o DISPLAYCONFIG_MODE_INFO, que só se lê por inteiro.
type mode [64]byte

// targetName é o DISPLAYCONFIG_TARGET_DEVICE_NAME.
type targetName struct {
	Type, Size   uint32
	Adapter      windows.LUID
	ID           uint32
	Flags        uint32
	Technology   uint32
	Manufacturer uint16
	Product      uint16
	Connector    uint32
	Name         [64]uint16
	Path         [128]uint16
}

// sourceName é o DISPLAYCONFIG_SOURCE_DEVICE_NAME: "\\.\DISPLAY1".
type sourceName struct {
	Type, Size uint32
	Adapter    windows.LUID
	ID         uint32
	Name       [32]uint16
}

// preferred é o DISPLAYCONFIG_TARGET_PREFERRED_MODE: o tamanho que a tela pede.
type preferred struct {
	Type, Size    uint32
	Adapter       windows.LUID
	ID            uint32
	Width, Height uint32
	_             uint32
	_             [48]byte
}

// settings é o DEVMODEW de uma tela.
type settings struct {
	Name                                          [32]uint16
	SpecVersion, DriverVersion, Size, DriverExtra uint16
	Fields                                        uint32
	X, Y                                          int32
	Turn, FixedOutput                             uint32
	_                                             [5]uint16
	_                                             [32]uint16
	_                                             uint16
	BitsPerPel, Width, Height, Flags, Frequency   uint32
	_                                             [8]uint32
}

func query(flags uint32) ([]path, error) {
	for range 4 { // o número muda se alguém liga um cabo no meio
		var np, nm uint32
		if r, _, _ := procBufferSizes.Call(uintptr(flags), uintptr(unsafe.Pointer(&np)), uintptr(unsafe.Pointer(&nm))); r != 0 {
			return nil, fmt.Errorf("GetDisplayConfigBufferSizes: %w", windows.Errno(r))
		}
		if np == 0 {
			return nil, nil
		}
		paths, modes := make([]path, np), make([]mode, max(nm, 1))
		r, _, _ := procQuery.Call(uintptr(flags), uintptr(unsafe.Pointer(&np)), uintptr(unsafe.Pointer(&paths[0])), uintptr(unsafe.Pointer(&nm)), uintptr(unsafe.Pointer(&modes[0])), 0)
		switch windows.Errno(r) {
		case 0:
			return paths[:min(int(np), len(paths))], nil
		case windows.ERROR_INSUFFICIENT_BUFFER:
			continue
		}
		return nil, fmt.Errorf("QueryDisplayConfig: %w", windows.Errno(r))
	}
	return nil, errors.New("as telas não param de mudar")
}

// Read lê as telas que o Windows vê, e as que usa.
func Read(context.Context) (State, error) {
	if r, _, _ := procMetrics.Call(remoteSession); r != 0 {
		return State{Remote: true}, nil
	}
	active, err := query(activePaths)
	if err != nil {
		return State{}, err
	}
	all, err := query(allPaths)
	if err != nil {
		all = nil // sem saber das que estão ligadas e paradas, valem as em uso
	}
	routes := func(l []path) (out []route) {
		for _, p := range l {
			out = append(out, route{source: key(p.Source), target: key(p.Target), tech: p.Technology, there: p.Available != 0, rotation: p.Rotation})
		}
		return out
	}
	s := join(routes(active), routes(all), see)
	s.CanSet = true
	return s, nil
}

func key(d device) point { return point{d.Adapter.LowPart, d.Adapter.HighPart, d.ID} }

// see completa uma tela: o nome e, das em uso, o tamanho.
func see(r route, x *Screen) {
	x.Name = nameOf(r.target)
	if !x.Active {
		return
	}
	n := sourceName{Type: 1, Adapter: windows.LUID{LowPart: r.source.low, HighPart: r.source.high}, ID: r.source.id} // DISPLAYCONFIG_DEVICE_INFO_GET_SOURCE_NAME
	n.Size = uint32(unsafe.Sizeof(n))
	if e, _, _ := procDeviceInfo.Call(uintptr(unsafe.Pointer(&n))); e != 0 {
		return
	}
	device := strings.TrimPrefix(windows.UTF16ToString(n.Name[:]), devicePrefix)
	m, err := settingsOf(device)
	if err != nil {
		return
	}
	x.Device, x.Size = device, Size{int(m.Width), int(m.Height)}
	p := preferred{Type: 3, Adapter: windows.LUID{LowPart: r.target.low, HighPart: r.target.high}, ID: r.target.id} // DISPLAYCONFIG_DEVICE_INFO_GET_TARGET_PREFERRED_MODE
	p.Size = uint32(unsafe.Sizeof(p))
	if e, _, _ := procDeviceInfo.Call(uintptr(unsafe.Pointer(&p))); e == 0 {
		x.Best = Size{int(p.Width), int(p.Height)}
	}
}

const devicePrefix = `\\.\`

func settingsOf(device string) (m settings, err error) {
	name, err := windows.UTF16PtrFromString(devicePrefix + device)
	if err != nil {
		return m, err
	}
	m.Size = uint16(unsafe.Sizeof(m))
	if r, _, err := procSettings.Call(uintptr(unsafe.Pointer(name)), currentSettings, uintptr(unsafe.Pointer(&m)), 0); r == 0 {
		return m, fmt.Errorf("EnumDisplaySettingsEx: %w", err)
	}
	return m, nil
}

// upright põe a tela em pé, e deixa assim para os próximos inícios.
func upright(device string) error {
	m, err := settingsOf(device)
	if err != nil {
		return err
	}
	if m.Turn%2 == 1 { // de lado, a largura e a altura estão trocadas
		m.Width, m.Height = m.Height, m.Width
	}
	m.Turn, m.Fields = 0, changesTurn|changesSize
	name, err := windows.UTF16PtrFromString(devicePrefix + device)
	if err != nil {
		return err
	}
	if r, _, _ := procChange.Call(uintptr(unsafe.Pointer(name)), uintptr(unsafe.Pointer(&m)), 0, keepIt, 0); r != 0 {
		return fmt.Errorf("o Windows não mudou a tela (ChangeDisplaySettingsEx: %d)", int32(r)) // #nosec G115 -- os códigos são de -6 a 1
	}
	return nil
}

// nameOf pergunta à tela como ela se chama.
func nameOf(t point) string {
	n := targetName{Type: 2, Adapter: windows.LUID{LowPart: t.low, HighPart: t.high}, ID: t.id} // DISPLAYCONFIG_DEVICE_INFO_GET_TARGET_NAME
	n.Size = uint32(unsafe.Sizeof(n))
	if r, _, _ := procDeviceInfo.Call(uintptr(unsafe.Pointer(&n))); r != 0 {
		return ""
	}
	return windows.UTF16ToString(n.Name[:])
}

// Set repete ou estende, com o que o Windows já guardou destas telas. É o que o Windows+P faz.
func Set(_ context.Context, how string) error {
	topology := map[string]uintptr{Repeat: topologyClone, Extend: topologyExtend}[how]
	if topology == 0 {
		return ErrMode
	}
	if r, _, _ := procSet.Call(0, 0, 0, 0, applyNow|topology); r != 0 {
		return fmt.Errorf("SetDisplayConfig: %w", windows.Errno(r))
	}
	return nil
}
