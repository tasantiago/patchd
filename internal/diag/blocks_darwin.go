package diag

import (
	"context"
	"os"
	"regexp"
	"runtime"
	"time"

	"golang.org/x/sys/unix"

	"github.com/tasantiago/patchd/internal/platform"
	"github.com/tasantiago/patchd/internal/protocol"
)

var systemBlocks = []block{
	{protocol.DiagBlockNetwork, macNetwork}, {protocol.DiagBlockDomain, macDomain},
	{protocol.DiagBlockPrinting, macPrinting}, {protocol.DiagBlockShares, sharesBlock}, {protocol.DiagBlockCrashes, macCrashes},
	{protocol.DiagBlockDisks, macDisks}, {protocol.DiagBlockBattery, macBattery},
}

func cpuCount() int { return runtime.NumCPU() }

func uptime() (time.Duration, error) {
	tv, err := unix.SysctlTimeval("kern.boottime")
	if err != nil {
		return 0, err
	}
	return time.Since(time.Unix(tv.Unix())), nil
}

var (
	macGateway = regexp.MustCompile(`(?m)^\s*gateway:\s*(\S+)`)
	macDevice  = regexp.MustCompile(`(?m)^\s*interface:\s*([a-z0-9]{1,16})\s*$`)
	macADName  = regexp.MustCompile(`(?m)^Active Directory Domain\s*=\s*(\S+)`)
)

func macNetwork(ctx context.Context, c *Collector) (func(*protocol.Diagnosis), error) {
	gw, mbps := "", 0
	if out, err := c.Run.Run(ctx, "/sbin/route", "-n", "get", "default"); err == nil {
		if m := macGateway.FindSubmatch(out); m != nil {
			gw = string(m[1])
		}
		if m := macDevice.FindSubmatch(out); m != nil {
			if out, err := c.Run.Run(ctx, "/sbin/ifconfig", string(m[1])); err == nil {
				mbps = macLink(string(out))
			}
		}
	}
	dns, err := macDNS(ctx, c.Run)
	n := c.network(ctx, gw, dns, "", "/sbin/ping", "-n", "-c", "2", "-W", "2000")
	n.LinkMbps = mbps
	return func(d *protocol.Diagnosis) { d.Network = &n }, err
}

func macDNS(ctx context.Context, run platform.Runner) ([]string, error) {
	out, err := run.Run(ctx, "/usr/sbin/scutil", "--dns")
	return parseScutilDNS(string(out)), err
}

// DNSServers: os servidores de DNS que este Mac usa.
func DNSServers() []string {
	dns, _ := macDNS(context.Background(), platform.ExecRunner{Timeout: 10 * time.Second})
	return dns
}

func macDomain(ctx context.Context, c *Collector) (func(*protocol.Diagnosis), error) {
	out, err := c.Run.Run(ctx, "/usr/sbin/dsconfigad", "-show")
	if err != nil {
		return nil, err
	}
	m := protocol.DiagDomain{}
	if x := macADName.FindSubmatch(out); x != nil {
		m.Joined, m.Name = true, string(x[1])
	}
	return func(d *protocol.Diagnosis) { d.Domain = &m }, nil
}

func macPrinting(ctx context.Context, c *Collector) (func(*protocol.Diagnosis), error) {
	return lpstatBlock(ctx, c, "/usr/bin/lpstat")
}

func macCrashes(_ context.Context, c *Collector) (func(*protocol.Diagnosis), error) {
	entries, err := os.ReadDir("/Library/Logs/DiagnosticReports")
	if err != nil {
		return nil, err
	}
	var set crashSet
	for _, e := range entries {
		if kind, name, at, ok := macCrash(e.Name(), time.Local); ok && c.Now().Sub(at) < crashWindow {
			set.add(kind, name, at.UTC(), "")
		}
	}
	list := set.list()
	return func(d *protocol.Diagnosis) { d.Crashes = list }, nil
}

func macDisks(ctx context.Context, c *Collector) (func(*protocol.Diagnosis), error) {
	out, err := c.Run.Run(ctx, "/usr/sbin/diskutil", "info", "-plist", "disk0")
	if err != nil {
		return nil, err
	}
	list := []protocol.DiagDisk{}
	if d, ok := parseDiskutil(string(out)); ok {
		list = append(list, d)
	}
	return func(d *protocol.Diagnosis) { d.DiskHealth = list }, nil
}

func macBattery(ctx context.Context, c *Collector) (func(*protocol.Diagnosis), error) {
	out, err := c.Run.Run(ctx, "/usr/sbin/ioreg", "-rn", "AppleSmartBattery")
	if err != nil {
		return nil, err
	}
	b := parseIoregBattery(string(out))
	if b == nil {
		return nil, errNotHere
	}
	return func(d *protocol.Diagnosis) { d.Battery = b }, nil
}

func readProcesses(ctx context.Context) ([]proc, error) {
	out, err := platform.ExecRunner{}.Run(ctx, "/bin/ps", "-Aceo", "pid=,uid=,pcpu=,rss=,comm=")
	return parsePS(string(out), cpuCount(), os.Getuid()), err
}
