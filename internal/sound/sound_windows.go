package sound

import (
	"context"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"

	"github.com/tasantiago/patchd/internal/meeting"
	"github.com/tasantiago/patchd/internal/wincom"
)

var settings = map[string]string{Out: "ms-settings:sound", Mic: "ms-settings:privacy-microphone", Cam: "ms-settings:privacy-webcam"}

const (
	consentKey = `Software\Microsoft\Windows\CurrentVersion\CapabilityAccessManager\ConsentStore\`
	policyKey  = `Software\Policies\Microsoft\Windows\AppPrivacy`
	denyPolicy = 2 // "Forçar negação"
)

func read(ctx context.Context) State {
	s := State{Settings: true, MicAccess: access("microphone", "LetAppsAccessMicrophone"), CamAccess: access("webcam", "LetAppsAccessCamera")}
	for _, k := range meeting.Using("webcam") {
		if n := appOf(k); !slices.Contains(s.CamUse, n) {
			s.CamUse = append(s.CamUse, n)
		}
	}
	s.Cameras, s.CamRead = cameras()
	var mu sync.Mutex // a chamada COM que passa do prazo termina depois
	var got State
	err := wincom.Do(ctx, func() error {
		x := audio()
		mu.Lock()
		got = x
		mu.Unlock()
		return nil
	})
	if err != nil {
		return s
	}
	mu.Lock()
	defer mu.Unlock()
	s.OutRead, s.Out, s.Others, s.MutedApps, s.MicRead, s.Mic = got.OutRead, got.Out, got.Others, got.MutedApps, got.MicRead, got.Mic
	return s
}

func audio() (s State) {
	e, err := enumerator()
	if err != nil {
		return s
	}
	defer e.release()
	device := func(flow uintptr) (*Device, bool, *object) {
		d, err := endpoint(e, flow)
		if err != nil || d == nil {
			return nil, err == nil, nil
		}
		x := &Device{Name: nameOf(d)}
		if x.Muted, x.Volume, err = volumeOf(d); err != nil {
			d.release()
			return nil, false, nil
		}
		return x, true, d
	}
	var out, mic *object
	s.Out, s.OutRead, out = device(flowOut)
	s.Mic, s.MicRead, mic = device(flowIn)
	mic.release()
	if out == nil {
		return s
	}
	defer out.release()
	for _, n := range outputs(e) {
		if n != s.Out.Name {
			s.Others = append(s.Others, n)
		}
	}
	_ = sessions(out, func(pid uint32, vol *object) {
		if n := exeOf(pid); n != "" && appMuted(vol) && len(s.MutedApps) < maxListed && !slices.Contains(s.MutedApps, n) {
			s.MutedApps = append(s.MutedApps, n)
		}
	})
	return s
}

func unmute(ctx context.Context, side string) error {
	return wincom.Do(ctx, func() error {
		e, err := enumerator()
		if err != nil {
			return err
		}
		defer e.release()
		flow := uintptr(flowOut)
		if side == Mic {
			flow = flowIn
		}
		d, err := endpoint(e, flow)
		if err != nil {
			return err
		}
		if d == nil {
			return ErrUnsupported
		}
		defer d.release()
		if side == Out {
			_ = sessions(d, func(_ uint32, vol *object) {
				if appMuted(vol) {
					_ = unmuteApp(vol)
				}
			})
		}
		return raise(d)
	})
}

func open(_ context.Context, page string) error {
	verb, _ := windows.UTF16PtrFromString("open")
	uri, err := windows.UTF16PtrFromString(page)
	if err != nil {
		return err
	}
	return windows.ShellExecute(0, verb, uri, nil, nil, windows.SW_SHOWNORMAL)
}

func exeOf(pid uint32) string {
	h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, pid)
	if err != nil {
		return ""
	}
	defer windows.CloseHandle(h)
	buf := make([]uint16, 1024)
	n := uint32(len(buf)) // #nosec G115 -- tamanho fixo
	if err := windows.QueryFullProcessImageName(h, 0, &buf[0], &n); err != nil {
		return ""
	}
	return filepath.Base(windows.UTF16ToString(buf[:n]))
}

// access: a chave "Acesso ao microfone" das Configurações: a do computador, a da pessoa e a dos programas comuns.
func access(device, policy string) string {
	denied := func(root registry.Key, path string) bool {
		k, err := registry.OpenKey(root, path, registry.QUERY_VALUE)
		if err != nil {
			return false
		}
		defer k.Close()
		v, _, err := k.GetStringValue("Value")
		return err == nil && strings.EqualFold(v, "Deny")
	}
	if denied(registry.LOCAL_MACHINE, consentKey+device) {
		return DeniedAll
	}
	if k, err := registry.OpenKey(registry.LOCAL_MACHINE, policyKey, registry.QUERY_VALUE); err == nil {
		v, _, err := k.GetIntegerValue(policy)
		_ = k.Close()
		if err == nil && v == denyPolicy {
			return DeniedAll
		}
	}
	if denied(registry.CURRENT_USER, consentKey+device) || denied(registry.CURRENT_USER, consentKey+device+`\NonPackaged`) {
		return DeniedHere
	}
	return Allowed
}

// As classes das câmeras: a própria e, em drivers antigos, a dos scanners, onde só vale o driver de vídeo USB.
var (
	classCamera = windows.GUID{Data1: 0xca3e7ab9, Data2: 0xb4c3, Data3: 0x4ae6, Data4: [8]byte{0x82, 0x51, 0x57, 0x9e, 0xf9, 0x33, 0x89, 0x0f}}
	classImage  = windows.GUID{Data1: 0x6bdd1fc6, Data2: 0x810f, Data3: 0x11d0, Data4: [8]byte{0xbe, 0xc7, 0x08, 0x00, 0x2b, 0xe2, 0x09, 0x2f}}
)

const (
	hasProblem   = 0x00000400 // DN_HAS_PROBLEM
	probDisabled = 22         // CM_PROB_DISABLED
)

func cameras() (out []Camera, ok bool) {
	for _, class := range []*windows.GUID{&classCamera, &classImage} {
		set, err := windows.SetupDiGetClassDevsEx(class, "", 0, windows.DIGCF_PRESENT, 0, "")
		if err != nil {
			continue
		}
		ok = true
		for i := 0; len(out) < maxListed; i++ {
			d, err := set.EnumDeviceInfo(i)
			if err != nil {
				break
			}
			text := func(p windows.SPDRP) string {
				v, err := set.DeviceRegistryProperty(d, p)
				s, _ := v.(string)
				if err != nil {
					return ""
				}
				return strings.TrimSpace(s)
			}
			if class == &classImage && !strings.EqualFold(text(windows.SPDRP_SERVICE), "usbvideo") {
				continue
			}
			c := Camera{Name: text(windows.SPDRP_FRIENDLYNAME)}
			if c.Name == "" {
				c.Name = text(windows.SPDRP_DEVICEDESC)
			}
			var status, problem uint32
			if err := windows.CM_Get_DevNode_Status(&status, &problem, d.DevInst, 0); err == nil && status&hasProblem != 0 {
				if c.Problem = fmt.Sprintf("com defeito no driver (código %d)", problem); problem == probDisabled {
					c.Problem = "desativada"
				}
			}
			out = append(out, c)
		}
		_ = set.Close()
	}
	return out, ok
}
