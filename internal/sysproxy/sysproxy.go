// Package sysproxy diz por qual proxy o navegador de quem usa o computador sai, para "Resolver um problema"
// (docs/resolver.md) conferir um site pelo mesmo caminho. Só lê a configuração: nenhuma senha passa por aqui.
package sysproxy

import (
	"errors"
	"net/netip"
	"net/url"
	"strings"
)

// ErrScript: o endereço do proxy vem de um script (PAC) que só o navegador sabe rodar.
var ErrScript = errors.New("o caminho até a internet vem de um script que só o navegador lê")

// parse monta o endereço do proxy: "proxy.exemplo.local:8080" ou "http://proxy.exemplo.local:8080". Usuário e
// senha, se alguém os escreveu ali, ficam de fora.
func parse(v string) *url.URL {
	v = strings.TrimSpace(v)
	if v == "" {
		return nil
	}
	if !strings.Contains(v, "://") {
		v = "http://" + v
	}
	u, err := url.Parse(v)
	if err != nil || u.Hostname() == "" || u.Scheme != "http" && u.Scheme != "https" && u.Scheme != "socks5" {
		return nil
	}
	if u.Port() == "" && u.Scheme == "http" {
		u.Host += ":80"
	}
	return &url.URL{Scheme: u.Scheme, Host: u.Host}
}

// pick escolhe o proxy numa lista do Windows: "proxy:8080", "http=a:8080;https=b:8080" ou "a:8080;b:8080" (o
// segundo é a reserva do primeiro).
func pick(list, scheme string) *url.URL {
	var all, own string
	for _, f := range strings.FieldsFunc(list, func(r rune) bool { return r == ';' || r == ' ' }) {
		kind, at, split := strings.Cut(f, "=")
		switch {
		case !split && all == "":
			all = f
		case split && strings.EqualFold(kind, scheme) && own == "":
			own = at
		case split && strings.EqualFold(kind, "socks") && all == "":
			all = "socks5://" + at
		}
	}
	if own != "" {
		return parse(own)
	}
	return parse(all)
}

// bypassed: o host está nas exceções ("*.exemplo.local;192.0.2.*;<local>")? Os do próprio computador sempre
// estão.
func bypassed(list, host string) bool {
	host = strings.ToLower(strings.TrimSuffix(host, "."))
	if a, err := netip.ParseAddr(host); err == nil && a.IsLoopback() || host == "localhost" {
		return true
	}
	for _, f := range strings.FieldsFunc(strings.ToLower(list), func(r rune) bool { return r == ';' || r == ',' || r == ' ' }) {
		if f == "<local>" {
			if !strings.ContainsAny(host, ".:") {
				return true
			}
			continue
		}
		if _, at, ok := strings.Cut(f, "://"); ok {
			f = at
		}
		if i := strings.LastIndexByte(f, ':'); i > 0 && strings.Count(f, ":") == 1 {
			f = f[:i] // a porta não muda o caminho de quem confere
		}
		if match(f, host) {
			return true
		}
	}
	return false
}

// match compara com os curingas do Windows (*).
func match(pattern, s string) bool {
	head, rest, star := strings.Cut(pattern, "*")
	if !star {
		return pattern == s
	}
	if !strings.HasPrefix(s, head) {
		return false
	}
	for s = s[len(head):]; ; s = s[1:] {
		if match(rest, s) {
			return true
		}
		if s == "" {
			return false
		}
	}
}

// scutil lê a saída do "scutil --proxy" (macOS).
func scutil(text string, u *url.URL) (*url.URL, error) {
	v, exceptions, inList := map[string]string{}, []string{}, false
	for l := range strings.Lines(text) {
		k, x, ok := strings.Cut(l, " : ")
		k, x = strings.TrimSpace(k), strings.TrimSpace(x)
		switch {
		case strings.TrimSpace(l) == "}":
			inList = false
		case ok && k == "ExceptionsList":
			inList = true
		case ok && inList:
			exceptions = append(exceptions, x)
		case ok:
			v[k] = x
		}
	}
	host := u.Hostname()
	if v["ExcludeSimpleHostnames"] == "1" {
		exceptions = append(exceptions, "<local>")
	}
	if bypassed(strings.Join(exceptions, ";"), host) {
		return nil, nil
	}
	if v["ProxyAutoConfigEnable"] == "1" {
		return nil, ErrScript
	}
	k := strings.ToUpper(u.Scheme)
	if v[k+"Enable"] != "1" || v[k+"Proxy"] == "" {
		return nil, nil
	}
	at := v[k+"Proxy"]
	if p := v[k+"Port"]; p != "" && p != "0" {
		at += ":" + p
	}
	return parse(at), nil
}
