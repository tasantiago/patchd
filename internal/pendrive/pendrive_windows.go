package pendrive

import (
	"context"
	"errors"
	"strings"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"

	"github.com/tasantiago/patchd/internal/usbstore"
)

const (
	queryProperty = 0x002d1400                // IOCTL_STORAGE_QUERY_PROPERTY: vale sem direito nenhum sobre o disco
	busUSB        = 7                         // BusTypeUsb
	remoteSession = 0x1000                    // SM_REMOTESESSION
	sealed        = windows.Errno(0x80310000) // FVE_E_LOCKED_VOLUME

	policies  = `SOFTWARE\Policies\Microsoft\Windows\RemovableStorageDevices`
	diskClass = policies + `\{53f5630d-b6bf-11d0-94f2-00a0c91efb8b}` // os discos removíveis
)

var metrics = windows.NewLazySystemDLL("user32.dll").NewProc("GetSystemMetrics")

func read(ctx context.Context) (s State) {
	if r, _, _ := metrics.Call(remoteSession); r != 0 {
		return State{Read: true, Remote: true}
	}
	s.Blocked, s.NoWrite = rules()
	for _, v := range volumes() {
		if ctx.Err() != nil {
			return s
		}
		if d, ok := drive(v); ok {
			s.Drives = append(s.Drives, d)
		}
	}
	s.Read = true
	if len(s.Drives) == 0 { // ligado, e sem nada que o Windows entenda dentro
		l, _ := usbstore.Attached(ctx)
		for _, d := range l {
			s.Drives = append(s.Drives, Drive{Name: d.Name, Trouble: Unread})
		}
	}
	return s
}

// rules: o que a TI decidiu, pelas políticas do Windows ou pelo driver.
func rules() (blocked, noWrite bool) {
	is := func(root registry.Key, path, name string, want uint64) bool {
		k, err := registry.OpenKey(root, path, registry.QUERY_VALUE)
		if err != nil {
			return false
		}
		defer k.Close()
		v, _, err := k.GetIntegerValue(name)
		return err == nil && v == want
	}
	for _, root := range []registry.Key{registry.LOCAL_MACHINE, registry.CURRENT_USER} {
		blocked = blocked || is(root, policies, "Deny_All", 1) || is(root, diskClass, "Deny_Read", 1)
		noWrite = noWrite || is(root, diskClass, "Deny_Write", 1)
	}
	blocked = blocked || is(registry.LOCAL_MACHINE, `SYSTEM\CurrentControlSet\Services\USBSTOR`, "Start", 4) ||
		is(registry.LOCAL_MACHINE, `SOFTWARE\Policies\Microsoft\Windows\DeviceInstall\Restrictions`, "DenyRemovableDevices", 1)
	noWrite = noWrite || is(registry.LOCAL_MACHINE, `SYSTEM\CurrentControlSet\Control\StorageDevicePolicies`, "WriteProtect", 1)
	return blocked, noWrite
}

// volumes: \\?\Volume{...}\, com letra ou sem.
func volumes() (out []string) {
	buf := make([]uint16, 128)
	h, err := windows.FindFirstVolume(&buf[0], uint32(len(buf))) // #nosec G115 -- tamanho fixo
	if err != nil {
		return nil
	}
	defer func() { _ = windows.FindVolumeClose(h) }()
	for range 128 {
		out = append(out, windows.UTF16ToString(buf))
		if windows.FindNextVolume(h, &buf[0], uint32(len(buf))) != nil { // #nosec G115 -- idem
			break
		}
	}
	return out
}

// drive diz o que é um volume; falso: não é USB, ou é uma leitora sem cartão.
func drive(volume string) (d Drive, ok bool) {
	bus, name := device(strings.TrimSuffix(volume, `\`))
	if bus != busUSB {
		return d, false
	}
	d.Name = name
	root, err := windows.UTF16PtrFromString(volume)
	if err != nil {
		return d, false
	}
	buf, n := make([]uint16, 1024), uint32(0)
	if windows.GetVolumePathNamesForVolumeName(root, &buf[0], uint32(len(buf)), &n) == nil { // #nosec G115 -- idem
		d.At = windows.UTF16ToString(buf)
	}
	switch err := windows.GetVolumeInformation(root, nil, 0, nil, nil, nil, nil, 0); {
	case err == nil:
		if d.At == "" {
			d.Trouble = Closed
		}
	case errors.Is(err, windows.ERROR_NOT_READY), errors.Is(err, windows.ERROR_NO_MEDIA_IN_DRIVE):
		return d, false
	case errors.Is(err, sealed):
		d.Trouble = Sealed
	case errors.Is(err, windows.ERROR_ACCESS_DENIED): // a regra da TI, já dita
	default:
		d.Trouble = Unread
	}
	return d, true
}

// device pergunta ao driver por onde o disco está ligado e como se chama.
func device(path string) (bus uint32, name string) {
	p, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return 0, ""
	}
	h, err := windows.CreateFile(p, 0, windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE, nil, windows.OPEN_EXISTING, 0, 0)
	if err != nil {
		return 0, ""
	}
	defer func() { _ = windows.CloseHandle(h) }()
	query, out, n := [3]uint32{}, make([]byte, 1024), uint32(0)
	if windows.DeviceIoControl(h, queryProperty, (*byte)(unsafe.Pointer(&query[0])), uint32(unsafe.Sizeof(query)), &out[0], uint32(len(out)), &n, nil) != nil { // #nosec G103 G115 -- a API pede os endereços
		return 0, ""
	}
	return describe(out[:min(int(n), len(out))])
}
