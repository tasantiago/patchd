package screens

import (
	"context"
	"errors"
	"fmt"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	user32          = windows.NewLazySystemDLL("user32.dll")
	procBufferSizes = user32.NewProc("GetDisplayConfigBufferSizes")
	procQuery       = user32.NewProc("QueryDisplayConfig")
	procSet         = user32.NewProc("SetDisplayConfig")
	procDeviceInfo  = user32.NewProc("DisplayConfigGetDeviceInfo")
	procMetrics     = user32.NewProc("GetSystemMetrics")
)

const (
	allPaths    = 1 // QDC_ALL_PATHS
	activePaths = 2 // QDC_ONLY_ACTIVE_PATHS

	topologyClone  = 2 // SDC_TOPOLOGY_CLONE
	topologyExtend = 4 // SDC_TOPOLOGY_EXTEND
	applyNow       = 0x80

	remoteSession = 0x1000 // SM_REMOTESESSION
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
			out = append(out, route{source: key(p.Source), target: key(p.Target), tech: p.Technology, there: p.Available != 0})
		}
		return out
	}
	s := join(routes(active), routes(all), nameOf)
	s.CanSet = true
	return s, nil
}

func key(d device) point { return point{d.Adapter.LowPart, d.Adapter.HighPart, d.ID} }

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
