package isolate

import (
	"errors"
	"fmt"
	"path/filepath"
	"time"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"

	"github.com/tasantiago/patchd/internal/platform"
)

func newFirewall() firewall {
	sys, err := windows.GetSystemDirectory()
	if err != nil {
		return nil
	}
	return winFirewall{run: platform.ExecRunner{Timeout: time.Minute}, netsh: filepath.Join(sys, "netsh.exe"), enable: "yes", profiles: readProfiles, role: controllerRole}
}

// readProfiles lê as três redes do firewall. O perfil "particular" é o StandardProfile no
// Registro do sistema e o PrivateProfile (ou o StandardProfile) na política.
func readProfiles() ([]winProfile, error) {
	const local = `SYSTEM\CurrentControlSet\Services\SharedAccess\Parameters\FirewallPolicy\`
	const gpo = `SOFTWARE\Policies\Microsoft\WindowsFirewall\`
	var out []winProfile
	for _, p := range []struct {
		name, local string
		gpo         []string
	}{
		{"domainprofile", "DomainProfile", []string{"DomainProfile"}},
		{"privateprofile", "StandardProfile", []string{"PrivateProfile", "StandardProfile"}},
		{"publicprofile", "PublicProfile", []string{"PublicProfile"}},
	} {
		x := winProfile{Name: p.name}
		v, ok, err := dword(local+p.local, "EnableFirewall")
		if err != nil {
			return nil, err
		}
		x.Off = ok && v == 0
		for _, g := range p.gpo {
			if v, ok, err := dword(gpo+g, "EnableFirewall"); err != nil {
				return nil, err
			} else if ok {
				x.OffByGPO, x.Off = v == 0, v == 0
			}
			if v, ok, err := dword(gpo+g, "AllowLocalPolicyMerge"); err != nil {
				return nil, err
			} else if ok && v == 0 {
				x.OnlyByGPO = true
			}
		}
		out = append(out, x)
	}
	return out, nil
}

func dword(key, name string) (v uint64, ok bool, err error) {
	k, err := registry.OpenKey(registry.LOCAL_MACHINE, key, registry.QUERY_VALUE|registry.WOW64_64KEY)
	if errors.Is(err, registry.ErrNotExist) {
		return 0, false, nil
	}
	if err != nil {
		return 0, false, fmt.Errorf("ler o Registro (%s): %w", key, err)
	}
	defer k.Close()
	v, _, err = k.GetIntegerValue(name)
	if errors.Is(err, registry.ErrNotExist) {
		return 0, false, nil
	}
	return v, err == nil, err
}

// controllerRole: o controlador de domínio sem rede para o login de todo mundo.
func controllerRole() string {
	k, err := registry.OpenKey(registry.LOCAL_MACHINE, `SYSTEM\CurrentControlSet\Control\ProductOptions`, registry.QUERY_VALUE)
	if err != nil {
		return ""
	}
	defer k.Close()
	if v, _, err := k.GetStringValue("ProductType"); err == nil && v == "LanmanNT" {
		return "este computador é um controlador de domínio: isolado, ele pararia o login de todos"
	}
	return ""
}

// refusedHere: o firewall da própria máquina recusou a conexão (WSAEACCES).
func refusedHere(err error) bool { return errors.Is(err, windows.WSAEACCES) }

func noRouteHere(err error) bool {
	return errors.Is(err, windows.WSAENETUNREACH) || errors.Is(err, windows.WSAEHOSTUNREACH)
}
