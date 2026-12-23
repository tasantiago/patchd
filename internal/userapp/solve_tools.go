package userapp

import (
	"context"
	"errors"
	"net"
	"net/http"
	"runtime"
	"time"

	"github.com/tasantiago/patchd/internal/deskapps"
	"github.com/tasantiago/patchd/internal/diag"
	"github.com/tasantiago/patchd/internal/ease"
	"github.com/tasantiago/patchd/internal/errcode"
	"github.com/tasantiago/patchd/internal/inuse"
	"github.com/tasantiago/patchd/internal/lostfile"
	"github.com/tasantiago/patchd/internal/netshare"
	"github.com/tasantiago/patchd/internal/pendrive"
	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/screens"
	"github.com/tasantiago/patchd/internal/smartcard"
	"github.com/tasantiago/patchd/internal/sound"
	"github.com/tasantiago/patchd/internal/sysproxy"
	"github.com/tasantiago/patchd/internal/uptime"
	"github.com/tasantiago/patchd/internal/vpn"
)

// SystemSolveTools lê este computador, com a conta de quem abriu a Central.
func SystemSolveTools() *SolveTools {
	c := diag.New("", nil, nil)
	t := &SolveTools{
		Diagnose: func(ctx context.Context, blocks ...string) protocol.Diagnosis { return c.Only(blocks...).Collect(ctx) },
		Shares:   netshare.ReadOwn, Readers: smartcard.Readers, Check: checkSite, Reach: reachPrintServer,
		Programs: diag.Programs, Sound: sound.Read, Unmute: sound.Unmute, Settings: sound.OpenSettings,
		VPNs: vpn.Read, ReachVPN: reachVPN, Files: lostfile.Look, ShowFile: lostfile.Show, ShowTrash: lostfile.ShowTrash, InUse: recentInUse,
		Screens: screens.Read, SetScreen: screens.Set, Upright: screens.Upright,
		Sticks: pendrive.Read, Ease: ease.Read, EaseOff: ease.Off, Layout: ease.Use, EasePage: ease.Open,
	}
	if runtime.GOOS == "windows" {
		t.Reconnect, t.Message = netshare.Reconnect, errcode.System
		t.Open, t.Close, t.Kill = deskapps.Open, deskapps.Close, deskapps.Kill
	}
	return t
}

// recentInUse confere os últimos arquivos que a pessoa abriu; ok falso: o sistema não diz quais foram.
func recentInUse(ctx context.Context, now time.Time) (out []inuse.File, ok bool) {
	r := lostfile.Look(ctx, "", now)
	var paths []string
	temp := map[string]bool{}
	for _, f := range r.Files {
		if f.Kind == lostfile.Opened && f.Path != "" {
			paths = append(paths, f.Path)
			temp[f.Path] = f.Temp
		}
	}
	out = inuse.Look(ctx, paths)
	for i := range out {
		out[i].Temp = temp[out[i].Path]
	}
	return out, r.OpenedOK
}

// checkSite abre o endereço pelo caminho do navegador. hidden: o caminho vem de um script, e o que se viu foi
// pelo caminho direto.
func checkSite(ctx context.Context, at uptime.Address) (r uptime.Result, hidden bool) {
	proxy, err := sysproxy.For(ctx, at.URL)
	return uptime.ForComputer(http.ProxyURL(proxy)).Check(ctx, at), errors.Is(err, sysproxy.ErrScript)
}

// reachVPN: o servidor da VPN atende, sem o proxy: o programa dela não passa por ele.
func reachVPN(ctx context.Context, at vpn.Server) uptime.Result {
	c := uptime.ForComputer(nil)
	if at.Port == 0 {
		return c.Name(ctx, at.Host)
	}
	return c.Check(ctx, uptime.Address{Host: at.String()})
}

// reachPrintServer: a porta do compartilhamento do servidor de impressão responde.
func reachPrintServer(ctx context.Context, host string) bool {
	d := net.Dialer{Timeout: 3 * time.Second}
	c, err := d.DialContext(ctx, "tcp", net.JoinHostPort(host, "445"))
	if err != nil {
		return false
	}
	_ = c.Close()
	return true
}
