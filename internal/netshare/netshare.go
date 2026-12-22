// Package netshare diz se as pastas de rede de quem está conectado abrem, e por que não (docs/diagnostico.md,
// "Pastas de rede"). No Windows, as unidades mapeadas de cada pessoa, abertas com a identidade dela; no
// Linux e no macOS, o que está montado, só até a porta do servidor. Só leitura: nada do que há nelas sai
// daqui, nem o nome de um arquivo.
package netshare

import (
	"context"
	"errors"
	"net"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/tasantiago/patchd/internal/protocol"
)

const (
	dialTimeout = 3 * time.Second
	openTimeout = 15 * time.Second
	portSMB     = "445"
	portNFS     = "2049"
)

// Share é uma pasta a conferir.
type Share struct {
	Person, Drive, Path string
	Host, Port          string // Port vazio: não dá para conferir a porta (WebDAV)
}

// notServers: nomes que não são servidores: o disco de quem conectou por RDP, o Linux do WSL.
var notServers = []string{"tsclient", "wsl$", "wsl.localhost", "localhost", ".", "?"}

// smbShare lê \\servidor\pasta; ok falso: não é uma pasta de rede.
func smbShare(person, drive, path string) (s Share, ok bool) {
	rest, ok := strings.CutPrefix(strings.ReplaceAll(path, "/", `\`), `\\`)
	if !ok {
		return s, false
	}
	host, folder, _ := strings.Cut(rest, `\`)
	if host == "" || folder == "" || slices.ContainsFunc(notServers, func(n string) bool { return strings.EqualFold(n, host) }) {
		return s, false
	}
	s = Share{Person: person, Drive: drive, Path: path, Host: host, Port: portSMB}
	if name, _, dav := strings.Cut(host, "@"); dav { // \\servidor@SSL\DavWWWRoot
		s.Host, s.Port = name, ""
	}
	return s, true
}

// reach: o nome é encontrado e a porta responde? Vazio: sim.
func reach(ctx context.Context, host, port string) (problem, detail string) {
	ctx, cancel := context.WithTimeout(ctx, dialTimeout)
	defer cancel()
	var d net.Dialer
	c, err := d.DialContext(ctx, "tcp", net.JoinHostPort(host, port))
	if err == nil {
		_ = c.Close()
		return "", ""
	}
	var dns *net.DNSError
	if errors.As(err, &dns) {
		return protocol.ShareNoName, ""
	}
	return protocol.ShareNoServer, "a porta " + port + " não respondeu"
}

// check confere todas ao mesmo tempo: cada servidor uma vez só e, no que respondeu, open em cada pasta (nil:
// a porta basta).
func check(ctx context.Context, list []Share, open func(context.Context, Share) (problem, detail string)) []protocol.DiagShare {
	list = list[:min(len(list), protocol.MaxDiagShares)]
	type server struct {
		once            sync.Once
		problem, detail string
	}
	servers := map[string]*server{}
	for _, s := range list {
		k := strings.ToLower(s.Host) + " " + s.Port
		if servers[k] == nil {
			servers[k] = &server{}
		}
	}
	out := make([]protocol.DiagShare, len(list))
	var wg sync.WaitGroup
	for i, s := range list {
		wg.Go(func() {
			x := protocol.DiagShare{Person: s.Person, Drive: s.Drive, Path: s.Path}
			if s.Port != "" {
				sv := servers[strings.ToLower(s.Host)+" "+s.Port]
				sv.once.Do(func() { sv.problem, sv.detail = reach(ctx, s.Host, s.Port) })
				x.Problem, x.Detail = sv.problem, sv.detail
			}
			if x.Problem == "" && open != nil {
				octx, cancel := context.WithTimeout(ctx, openTimeout)
				defer cancel()
				start := time.Now()
				if x.Problem, x.Detail = open(octx, s); x.Problem == "" {
					x.Millis = float64(time.Since(start).Milliseconds())
				}
			}
			out[i] = x
		})
	}
	wg.Wait()
	return out
}

// winProblem traduz o erro do Windows ao abrir uma pasta de rede.
func winProblem(code uint32) string {
	switch code {
	case 5, 1314:
		return protocol.ShareDenied
	case 2, 3, 67, 1200:
		return protocol.ShareGone
	case 51, 53, 54, 64, 121, 1222, 1231, 1232, 1236:
		return protocol.ShareNoServer
	case 86, 1326, 2202:
		return protocol.SharePassword
	case 1330, 1907:
		return protocol.ShareExpired
	case 1331, 1909:
		return protocol.ShareLocked
	case 1219:
		return protocol.ShareConflict
	case 1398:
		return protocol.ShareClock
	case 1311, 1355:
		return protocol.ShareNoDomain
	}
	return protocol.ShareOther
}

// linuxMounts: as pastas de rede de /proc/mounts.
func linuxMounts(text string) (out []Share) {
	unescape := strings.NewReplacer(`\040`, " ", `\011`, " ", `\012`, " ", `\134`, `\`)
	for l := range strings.Lines(text) {
		f := strings.Fields(l)
		if len(f) < 3 {
			continue
		}
		if s, ok := unixShare(unescape.Replace(f[0]), unescape.Replace(f[1]), f[2]); ok {
			out = append(out, s)
		}
	}
	return out
}

// macMounts: as pastas de rede da saída do mount: "//ana@servidor/pasta on /Volumes/pasta (smbfs, ...)".
func macMounts(text string) (out []Share) {
	for l := range strings.Lines(text) {
		from, rest, ok := strings.Cut(strings.TrimSpace(l), " on ")
		i := strings.LastIndex(rest, " (")
		if !ok || i < 0 {
			continue
		}
		kind, _, _ := strings.Cut(strings.Trim(rest[i+2:], ")"), ",")
		if s, ok := unixShare(from, rest[:i], kind); ok {
			out = append(out, s)
		}
	}
	return out
}

func unixShare(from, at, kind string) (Share, bool) {
	switch kind {
	case "cifs", "smb3", "smbfs":
		if user, rest, ok := strings.Cut(strings.TrimPrefix(from, "//"), "@"); ok && !strings.Contains(user, "/") {
			from = "//" + rest // sem a conta
		}
		s, ok := smbShare("", at, strings.ReplaceAll(from, "/", `\`))
		return s, ok
	case "nfs", "nfs4":
		host, _, ok := strings.Cut(from, ":/")
		host = strings.Trim(host, "[]")
		return Share{Drive: at, Path: from, Host: host, Port: portNFS}, ok && host != ""
	}
	return Share{}, false
}
