package sysproxy

import (
	"context"
	"net/url"
	"runtime"
	"unsafe"

	"golang.org/x/sys/windows"
)

// O que o Windows guarda em Configurações › Rede › Proxy, na conta da pessoa, e o script (PAC), que o próprio
// Windows roda.

var (
	winhttp        = windows.NewLazySystemDLL("winhttp.dll")
	procOpen       = winhttp.NewProc("WinHttpOpen")
	procClose      = winhttp.NewProc("WinHttpCloseHandle")
	procTimeouts   = winhttp.NewProc("WinHttpSetTimeouts")
	procUserConfig = winhttp.NewProc("WinHttpGetIEProxyConfigForCurrentUser")
	procForURL     = winhttp.NewProc("WinHttpGetProxyForUrl")
	procGlobalFree = windows.NewLazySystemDLL("kernel32.dll").NewProc("GlobalFree")
)

const (
	accessNoProxy    = 1
	accessNamed      = 3
	autoDetect       = 1
	autoConfigURL    = 2
	detectDHCPAndDNS = 3
	scriptWait       = 5000 // ms, em cada etapa
)

type userConfig struct {
	AutoDetect                        int32
	AutoConfigURL, Proxy, ProxyBypass *uint16
}

type autoOptions struct {
	Flags, DetectFlags uint32
	ConfigURL          *uint16
	reserved1          uintptr
	reserved2          uint32
	AutoLogon          int32
}

type proxyInfo struct {
	Access        uint32
	Proxy, Bypass *uint16
}

// take copia o texto que o WinHTTP alocou e o devolve ao sistema.
func take(p *uint16) string {
	if p == nil {
		return ""
	}
	s := windows.UTF16PtrToString(p)
	_, _, _ = procGlobalFree.Call(uintptr(unsafe.Pointer(p))) // #nosec G103 -- a memória é do WinHTTP, e quem libera é quem recebeu
	return s
}

// For: o proxy para este endereço. nil: direto.
func For(ctx context.Context, u *url.URL) (*url.URL, error) {
	type answer struct {
		u   *url.URL
		err error
	}
	ch := make(chan answer, 1) // o script pode demorar mais que quem espera
	go func() {
		p, err := forURL(u)
		ch <- answer{p, err}
	}()
	select {
	case a := <-ch:
		return a.u, a.err
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

func forURL(u *url.URL) (*url.URL, error) {
	var cfg userConfig
	if r, _, _ := procUserConfig.Call(uintptr(unsafe.Pointer(&cfg))); r == 0 { // #nosec G103 -- a API pede o endereço da estrutura
		return nil, nil // sem configuração: direto
	}
	script, list, bypass := take(cfg.AutoConfigURL), take(cfg.Proxy), take(cfg.ProxyBypass)
	if script != "" || cfg.AutoDetect != 0 {
		if info, ok := runScript(u, script, cfg.AutoDetect != 0); ok {
			if info.access != accessNamed || bypassed(info.bypass, u.Hostname()) {
				return nil, nil
			}
			return pick(info.proxy, u.Scheme), nil
		}
		if script != "" && list == "" { // há um script, e ele não respondeu: dizer "direto" seria chute
			return nil, ErrScript
		}
	}
	if list == "" || bypassed(bypass, u.Hostname()) {
		return nil, nil
	}
	return pick(list, u.Scheme), nil
}

type scriptAnswer struct {
	access        uint32
	proxy, bypass string
}

func runScript(u *url.URL, script string, detect bool) (scriptAnswer, bool) {
	agent, err1 := windows.UTF16PtrFromString("patchd")
	target, err2 := windows.UTF16PtrFromString((&url.URL{Scheme: u.Scheme, Host: u.Host, Path: "/"}).String())
	if err1 != nil || err2 != nil {
		return scriptAnswer{}, false
	}
	h, _, _ := procOpen.Call(uintptr(unsafe.Pointer(agent)), accessNoProxy, 0, 0, 0) // #nosec G103 -- ponteiro só durante a chamada
	if h == 0 {
		return scriptAnswer{}, false
	}
	defer func() { _, _, _ = procClose.Call(h) }()
	_, _, _ = procTimeouts.Call(h, scriptWait, scriptWait, scriptWait, scriptWait)
	opts := autoOptions{AutoLogon: 1}
	if script != "" {
		p, err := windows.UTF16PtrFromString(script)
		if err != nil {
			return scriptAnswer{}, false
		}
		opts.Flags, opts.ConfigURL = autoConfigURL, p
	} else if detect {
		opts.Flags, opts.DetectFlags = autoDetect, detectDHCPAndDNS
	}
	var info proxyInfo
	r, _, _ := procForURL.Call(h, uintptr(unsafe.Pointer(target)), uintptr(unsafe.Pointer(&opts)), uintptr(unsafe.Pointer(&info))) // #nosec G103 -- idem
	runtime.KeepAlive(&opts)
	if r == 0 {
		return scriptAnswer{}, false
	}
	return scriptAnswer{info.Access, take(info.Proxy), take(info.Bypass)}, true
}
