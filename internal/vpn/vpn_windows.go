package vpn

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"

	"github.com/tasantiago/patchd/internal/platform"
	"github.com/tasantiago/patchd/internal/texto"
	"github.com/tasantiago/patchd/internal/wevt"
)

// client é um programa de VPN: como a placa de rede dele se descreve, e o serviço sem o qual ele não conecta.
type client struct {
	name     string
	adapters []string
	services []string
}

var clients = []client{
	{"FortiClient", []string{"fortinet"}, []string{"FA_Scheduler"}},
	{"GlobalProtect", []string{"pangp"}, []string{"PanGPS"}},
	{"Cisco Secure Client", []string{"cisco anyconnect", "cisco secure client"}, []string{"csc_vpnagent", "vpnagent"}},
	{"OpenVPN", []string{"tap-windows", "openvpn"}, []string{"OpenVPNServiceInteractive"}},
	{"WireGuard", []string{"wireguard"}, nil},
	{"Check Point", []string{"check point virtual"}, []string{"TracSrvWrapper"}},
	{"Ivanti Secure Access", []string{"juniper networks virtual", "pulse secure", "ivanti"}, []string{"PulseSecureService"}},
	{"SonicWall", []string{"sonicwall"}, nil},
	{"Sophos Connect", []string{"sophos"}, nil},
	{"F5 BIG-IP Edge Client", []string{"f5 networks vpn"}, nil},
}

// lastFor: até quando uma tentativa que falhou ainda interessa.
const lastFor = 7 * 24 * time.Hour

// Read lê as VPNs do Windows e as dos programas conhecidos.
func Read(ctx context.Context) ([]VPN, error) {
	nets, err := adapters()
	up := func(match func(adapter) bool) bool {
		return slices.ContainsFunc(nets, func(a adapter) bool { return a.up && match(a) })
	}
	var l []VPN
	for _, v := range phonebooks() {
		v.Up = up(func(a adapter) bool { return a.name == v.Name })
		l = append(l, v)
	}
	if len(l) > 0 {
		failed := rasFailures(rasEvents(ctx))
		for i := range l {
			if f, ok := failed[l[i].Name]; ok && !l[i].Up {
				l[i].Last = &f
			}
		}
	}
	found := map[string][]VPN{"FortiClient": fortinet(), "GlobalProtect": globalProtect(), "Cisco Secure Client": cisco(), "OpenVPN": openVPN()}
	for _, c := range clients {
		connected := up(func(a adapter) bool {
			return slices.ContainsFunc(c.adapters, func(w string) bool { return strings.Contains(strings.ToLower(a.desc), w) })
		})
		exists, stopped := services(c.services)
		conns := found[c.name]
		if len(conns) == 0 && (connected || exists) {
			conns = []VPN{{}}
		}
		for i, v := range conns {
			v.Client, v.Stopped = c.name, stopped
			v.Up = connected && (i == 0 || len(conns) == 1) // a placa não diz qual das conexões do programa é
			l = append(l, v)
		}
	}
	return tidy(l), err
}

type adapter struct {
	name, desc string
	up         bool
}

func adapters() (out []adapter, err error) {
	size := uint32(15000)
	var buf []byte
	for range 4 {
		buf = make([]byte, size)
		err = windows.GetAdaptersAddresses(windows.AF_UNSPEC, windows.GAA_FLAG_SKIP_ANYCAST|windows.GAA_FLAG_SKIP_MULTICAST|windows.GAA_FLAG_SKIP_DNS_SERVER, 0,
			(*windows.IpAdapterAddresses)(unsafe.Pointer(&buf[0])), &size)
		if !errors.Is(err, windows.ERROR_BUFFER_OVERFLOW) {
			break
		}
	}
	if err != nil {
		return nil, fmt.Errorf("GetAdaptersAddresses: %w", err)
	}
	for a := (*windows.IpAdapterAddresses)(unsafe.Pointer(&buf[0])); a != nil; a = a.Next {
		out = append(out, adapter{windows.UTF16PtrToString(a.FriendlyName), windows.UTF16PtrToString(a.Description), a.OperStatus == windows.IfOperStatusUp})
	}
	return out, nil
}

// services: se algum dos serviços existe, e se o que existe está parado.
func services(names []string) (exists, stopped bool) {
	m, err := windows.OpenSCManager(nil, nil, windows.SC_MANAGER_CONNECT)
	if err != nil {
		return false, false
	}
	defer func() { _ = windows.CloseServiceHandle(m) }()
	for _, n := range names {
		p, err := windows.UTF16PtrFromString(n)
		if err != nil {
			continue
		}
		s, err := windows.OpenService(m, p, windows.SERVICE_QUERY_STATUS)
		if err != nil {
			exists = exists || errors.Is(err, windows.ERROR_ACCESS_DENIED)
			continue
		}
		var st windows.SERVICE_STATUS
		err = windows.QueryServiceStatus(s, &st)
		_ = windows.CloseServiceHandle(s)
		return true, err == nil && st.CurrentState == windows.SERVICE_STOPPED
	}
	return exists, false
}

func readText(path string) string {
	fi, err := os.Stat(path) // #nosec G703 -- a pasta vem do ambiente da própria pessoa, e a leitura é com a conta dela
	if err != nil || !fi.Mode().IsRegular() || fi.Size() > maxFile {
		return ""
	}
	b, err := os.ReadFile(path) // #nosec G304 G703 -- idem: a configuração da VPN dela
	if err != nil {
		return ""
	}
	return texto.Clean(string(b))
}

func phonebooks() (out []VPN) {
	for _, base := range []string{os.Getenv("APPDATA"), os.Getenv("PROGRAMDATA")} {
		if base != "" {
			out = append(out, parsePhonebook(readText(filepath.Join(base, `Microsoft\Network\Connections\Pbk\rasphone.pbk`)))...)
		}
	}
	return out
}

// rasEvents: as tentativas das VPNs do Windows, da mais nova para a mais velha.
func rasEvents(ctx context.Context) []wevt.Event {
	sys, err := windows.GetSystemDirectory()
	if err != nil {
		return nil
	}
	q := fmt.Sprintf("*[System[Provider[@Name='RasClient'] and (EventID=20225 or EventID=20227) and TimeCreated[timediff(@SystemTime) <= %d]]]", lastFor.Milliseconds())
	out, _ := platform.ExecRunner{Timeout: readTimeout}.Run(ctx, filepath.Join(sys, "wevtutil.exe"), "qe", "Application", "/q:"+q, "/f:XML", "/rd:true", "/c:60", "/uni:true")
	return wevt.Parse(wevt.Decode(out))
}

// fortinet: os túneis SSL e IPsec do FortiClient, os da máquina e os da pessoa.
func fortinet() (out []VPN) {
	for _, root := range []registry.Key{registry.LOCAL_MACHINE, registry.CURRENT_USER} {
		subkeys(root, `SOFTWARE\Fortinet\FortiClient\Sslvpn\Tunnels`, func(name string, k registry.Key) {
			v := VPN{Name: name}
			if s, _, err := k.GetStringValue("Server"); err == nil {
				for _, one := range strings.Split(s, ";") { // o de reserva vem depois do ponto e vírgula
					if x, ok := parseServer(one, 443); ok {
						v.Servers = append(v.Servers, x)
					}
				}
			}
			out = append(out, v)
		})
		subkeys(root, `SOFTWARE\Fortinet\FortiClient\IPSec\Tunnels`, func(name string, _ registry.Key) { out = append(out, VPN{Name: name}) })
	}
	return out
}

func subkeys(root registry.Key, path string, each func(name string, k registry.Key)) {
	k, err := registry.OpenKey(root, path, registry.ENUMERATE_SUB_KEYS|registry.WOW64_64KEY)
	if err != nil {
		return
	}
	defer func() { _ = k.Close() }()
	names, _ := k.ReadSubKeyNames(maxVPNs)
	for _, n := range names {
		if s, err := registry.OpenKey(k, n, registry.QUERY_VALUE|registry.WOW64_64KEY); err == nil {
			each(n, s)
			_ = s.Close()
		}
	}
}

func globalProtect() []VPN {
	k, err := registry.OpenKey(registry.LOCAL_MACHINE, `SOFTWARE\Palo Alto Networks\GlobalProtect\PanSetup`, registry.QUERY_VALUE|registry.WOW64_64KEY)
	if err != nil {
		return nil
	}
	defer func() { _ = k.Close() }()
	v, _, _ := k.GetStringValue("Portal")
	s, ok := parseServer(v, 443)
	if !ok {
		return nil
	}
	return []VPN{{Servers: []Server{s}}}
}

func cisco() (out []VPN) {
	base := os.Getenv("PROGRAMDATA")
	if base == "" {
		return nil
	}
	for _, dir := range []string{`Cisco\Cisco Secure Client\VPN\Profile`, `Cisco\Cisco AnyConnect Secure Mobility Client\Profile`} {
		for _, f := range list(filepath.Join(base, dir), "*.xml") {
			out = append(out, parseCisco([]byte(readText(f)))...)
		}
	}
	return out
}

func openVPN() (out []VPN) {
	var files []string
	for _, base := range []string{filepath.Join(os.Getenv("ProgramFiles"), `OpenVPN\config`), filepath.Join(os.Getenv("ProgramFiles"), `OpenVPN\config-auto`), filepath.Join(os.Getenv("USERPROFILE"), `OpenVPN\config`)} {
		if filepath.IsAbs(base) {
			files = append(append(files, list(base, "*.ovpn")...), list(base, `*\*.ovpn`)...)
		}
	}
	for _, f := range files {
		out = append(out, VPN{Name: strings.TrimSuffix(filepath.Base(f), filepath.Ext(f)), Servers: parseOpenVPN(readText(f))})
	}
	return out
}

func list(dir, pattern string) []string {
	l, _ := filepath.Glob(filepath.Join(dir, pattern))
	return l[:min(len(l), maxVPNs)]
}
