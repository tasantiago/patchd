package diag

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/tasantiago/patchd/internal/inventory"
	"github.com/tasantiago/patchd/internal/pkgstate"
	"github.com/tasantiago/patchd/internal/protocol"
)

var systemBlocks = []block{
	{protocol.DiagBlockNetwork, linuxNetwork}, {protocol.DiagBlockDomain, linuxDomain}, {protocol.DiagBlockAccounts, accountBlock(linuxAccount)}, {protocol.DiagBlockServices, linuxServices},
	{protocol.DiagBlockPrinting, linuxPrinting}, {protocol.DiagBlockEvents, linuxEvents}, {protocol.DiagBlockDisks, linuxDisks},
	{protocol.DiagBlockBattery, linuxBattery}, {protocol.DiagBlockBoot, linuxBoot}, {protocol.DiagBlockShares, sharesBlock}, {protocol.DiagBlockLinux, linuxHealth},
}

func cpuCount() int { return runtime.NumCPU() }

func uptime() (time.Duration, error) {
	b, err := os.ReadFile("/proc/uptime")
	if err != nil {
		return 0, err
	}
	f := strings.Fields(string(b))
	if len(f) == 0 {
		return 0, fmt.Errorf("/proc/uptime vazio")
	}
	s, err := strconv.ParseFloat(f[0], 64)
	return time.Duration(s * float64(time.Second)), err
}

func first(paths ...string) string {
	for _, p := range paths {
		if _, err := os.Stat(p); err == nil {
			return p
		}
	}
	return ""
}

func readText(path string) string {
	b, err := os.ReadFile(path) // #nosec G304 -- caminhos fixos do sistema
	if err != nil {
		return ""
	}
	return string(b)
}

// DNSServers: os servidores de DNS que esta máquina usa.
func DNSServers() []string {
	dns := parseResolvConf(readText("/etc/resolv.conf"))
	if len(dns) == 1 && dns[0] == "127.0.0.53" { // o systemd-resolved na frente: os de verdade
		if up := parseResolvConf(readText("/run/systemd/resolve/resolv.conf")); len(up) > 0 {
			dns = up
		}
	}
	return dns
}

func linuxNetwork(ctx context.Context, c *Collector) (func(*protocol.Diagnosis), error) {
	conf := readText("/etc/resolv.conf")
	dns := DNSServers()
	domain := ""
	for _, l := range strings.Split(conf, "\n") {
		if f := strings.Fields(l); len(f) >= 2 && (f[0] == "search" || f[0] == "domain") && f[1] != "." {
			domain = f[1]
			break
		}
	}
	gw, dev := parseProcRoute(readText("/proc/net/route"))
	n := c.network(ctx, gw, dns, domain,
		first("/usr/bin/ping", "/bin/ping", "/usr/sbin/ping"), "-n", "-c", "2", "-W", "2")
	n.WiFi = parseWireless(readText("/proc/net/wireless"))
	if dev != "" && filepath.Base(dev) == dev {
		if _, err := os.Stat(filepath.Join("/sys/class/net", dev, "wireless")); err != nil {
			if v, err := strconv.Atoi(strings.TrimSpace(readText(filepath.Join("/sys/class/net", dev, "speed")))); err == nil && v > 0 {
				n.LinkMbps = v
			}
		}
	}
	n.Drops = readLinuxDrops(ctx, c)
	if nmcli := first("/usr/bin/nmcli", "/bin/nmcli"); nmcli != "" {
		if out, err := c.Run.Run(ctx, nmcli, "networking", "connectivity"); err == nil {
			n.Internet = parseConnectivity(string(out))
		}
	}
	return func(d *protocol.Diagnosis) { d.Network = &n }, nil
}

// readLinuxDrops: as quedas da rede, pelo registro do NetworkManager ou do systemd-networkd.
func readLinuxDrops(ctx context.Context, c *Collector) *protocol.DiagDrops {
	jctl := first("/usr/bin/journalctl", "/bin/journalctl")
	if jctl == "" {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, dropLimit)
	defer cancel()
	out, err := c.Run.Run(ctx, jctl, "-u", "NetworkManager", "-u", "systemd-networkd", "--since", fmt.Sprintf("-%dd", protocol.DiagDropDays), "-o", "short-unix", "-n", "20000", "--no-pager", "-q")
	if err != nil || len(out) == 0 { // sem nenhuma linha, ninguém anota: não é o mesmo que nenhuma queda
		return nil
	}
	return linuxDrops(string(out))
}

func linuxDomain(ctx context.Context, c *Collector) (func(*protocol.Diagnosis), error) {
	realm := first("/usr/sbin/realm", "/usr/bin/realm")
	if realm == "" {
		return nil, errNotHere
	}
	out, err := c.Run.Run(ctx, realm, "list", "--name-only")
	if err != nil {
		return nil, err
	}
	m := protocol.DiagDomain{Name: strings.TrimSpace(strings.SplitN(string(out), "\n", 2)[0])}
	m.Joined = m.Name != ""
	return func(d *protocol.Diagnosis) { d.Domain = &m }, nil
}

func linuxServices(ctx context.Context, c *Collector) (func(*protocol.Diagnosis), error) {
	ctl := first("/usr/bin/systemctl", "/bin/systemctl")
	if ctl == "" || first("/run/systemd/system") == "" {
		return nil, errNotHere
	}
	out, err := c.Run.Run(ctx, ctl, "list-units", "--state=failed", "--plain", "--no-legend", "--no-pager", "--full")
	if err != nil {
		return nil, err
	}
	list := parseFailedUnits(string(out))
	return func(d *protocol.Diagnosis) { d.Services = list }, nil
}

func linuxPrinting(ctx context.Context, c *Collector) (func(*protocol.Diagnosis), error) {
	if first("/usr/sbin/cupsd") == "" { // só os comandos do CUPS, que vêm com outros programas: não há serviço para estar parado
		return nil, errNotHere
	}
	return lpstatBlock(ctx, c, first("/usr/bin/lpstat"))
}

func linuxEvents(ctx context.Context, c *Collector) (func(*protocol.Diagnosis), error) {
	jctl := first("/usr/bin/journalctl", "/bin/journalctl")
	if jctl == "" {
		return nil, errNotHere
	}
	read := func(since string) (string, error) {
		out, err := c.Run.Run(ctx, jctl, "-p", "3", "--since", since, "-o", "json", "-n", "3000", "--no-pager", "-q")
		return string(out), err
	}
	week, err := read("-7d")
	if err != nil {
		return nil, err
	}
	_, crashes := parseJournal(week)
	day, err := read("-24h")
	if err != nil {
		return nil, err
	}
	events, _ := parseJournal(day)
	return func(d *protocol.Diagnosis) {
		d.Events, d.Crashes = events, crashes
		d.Done[protocol.DiagBlockCrashes] = true
	}, nil
}

// linuxBoot: a última partida, pelo systemd: o tempo e a cadeia que a segurou. O "blame" conta também o
// que rodou depois, à parte (a atualização da madrugada), e não serve.
func linuxBoot(ctx context.Context, c *Collector) (func(*protocol.Diagnosis), error) {
	bin := first("/usr/bin/systemd-analyze", "/bin/systemd-analyze")
	if bin == "" || first("/run/systemd/system") == "" {
		return nil, errNotHere
	}
	out, err := c.Run.Run(ctx, bin, "time")
	if err != nil {
		return nil, errNotHere // a partida ainda não acabou, ou é um contêiner
	}
	chain, _ := c.Run.Run(ctx, bin, "critical-chain", "--no-pager")
	b := parseSystemdBoot(string(out), string(chain))
	if b == nil {
		return nil, errNotHere
	}
	if up, err := uptime(); err == nil {
		b.Last = c.Now().Add(-up).UTC().Truncate(time.Second)
	}
	return func(d *protocol.Diagnosis) { d.Boot = b }, nil
}

func linuxDisks(ctx context.Context, c *Collector) (func(*protocol.Diagnosis), error) {
	smart := first("/usr/sbin/smartctl", "/sbin/smartctl", "/usr/bin/smartctl")
	if smart == "" {
		return nil, errNotHere
	}
	entries, err := os.ReadDir("/sys/block")
	if err != nil {
		return nil, err
	}
	list := []protocol.DiagDisk{}
	for _, e := range entries {
		n := e.Name()
		if !strings.HasPrefix(n, "sd") && !strings.HasPrefix(n, "nvme") || len(list) == protocol.MaxDiagDisks {
			continue
		}
		out, _ := c.Run.Run(ctx, smart, "-i", "-H", "-A", "-j", "/dev/"+n) // código de saída: avisos, não falha
		if d, ok := parseSmart(out); ok {
			list = append(list, d)
		}
	}
	return func(d *protocol.Diagnosis) { d.DiskHealth = list }, nil
}

// linuxHealth: o gerenciador de pacotes, o /boot e as partições que não aceitam mais nada. O /proc/1/mountinfo, e não o próprio: nas
// proteções do serviço, o agente vê o /usr e o /home só para leitura (docs/linux.md).
func linuxHealth(ctx context.Context, c *Collector) (func(*protocol.Diagnosis), error) {
	l := protocol.DiagLinux{}
	mounts := parseMounts(readText("/proc/1/mountinfo"))
	l.ReadOnly = readOnlyMounts(mounts, readText("/etc/fstab"))
	for _, m := range mounts {
		var s syscall.Statfs_t
		if syscall.Statfs(m.point, &s) == nil && s.Files > 0 && s.Ffree*100 < s.Files*2 {
			l.NoInodes = append(l.NoInodes, m.point)
		}
	}
	if manager, _, err := inventory.DetectPackageManager(os.ReadFile); err == nil && manager != "" {
		s := pkgstate.New(c.Run, manager).Read(ctx)
		l.Packages = map[string]string{pkgstate.Dpkg: "apt", pkgstate.RPM: "dnf"}[manager]
		l.Broken, l.Missing, l.Problem, l.OldKernels = s.Broken, s.Missing, s.Problem, len(s.OldKernels)
		if s.Busy != nil {
			l.Busy, l.BusyMinutes = s.Busy.String(), int(s.Busy.For.Minutes())
		}
		if s.Boot != nil {
			l.BootFreeMB, l.BootTotalMB, l.BootTight = int(s.Boot.Free>>20), int(s.Boot.Total>>20), s.Boot.Tight() // #nosec G115 -- megabytes de uma partição
		}
	}
	return func(d *protocol.Diagnosis) { d.Linux = &l }, nil
}

func linuxBattery(_ context.Context, _ *Collector) (func(*protocol.Diagnosis), error) {
	return batteryFrom("/sys/class/power_supply")
}

// batteryFrom lê a bateria do /sys: energy_* (Wh) ou charge_* (Ah), conforme o driver.
func batteryFrom(dir string) (func(*protocol.Diagnosis), error) {
	bats, _ := filepath.Glob(filepath.Join(dir, "BAT*"))
	if len(bats) == 0 {
		return nil, errNotHere
	}
	num := func(name string) int {
		n, _ := strconv.Atoi(strings.TrimSpace(readText(filepath.Join(bats[0], name))))
		return n
	}
	b := protocol.DiagBattery{Charge: num("capacity"), Cycles: max(num("cycle_count"), 0), Health: batteryHealth(num("energy_full"), num("energy_full_design"))}
	if b.Health == 0 {
		b.Health = batteryHealth(num("charge_full"), num("charge_full_design"))
	}
	return func(d *protocol.Diagnosis) { d.Battery = &b }, nil
}

// readProcesses: o /proc/<pid>/stat (utime + stime, em centésimos de segundo) e a memória
// residente (em páginas).
func readProcesses(context.Context) ([]proc, error) {
	entries, err := os.ReadDir("/proc")
	if err != nil {
		return nil, err
	}
	page, me := uint64(os.Getpagesize()), os.Getuid() // #nosec G115 -- o tamanho da página é positivo
	var out []proc
	for _, e := range entries {
		pid, err := strconv.ParseInt(e.Name(), 10, 64)
		if err != nil {
			continue
		}
		if p, ok := parseStat(readText("/proc/"+e.Name()+"/stat"), page); ok {
			p.pid, p.own = pid, parseStatm(readText("/proc/"+e.Name()+"/statm"), page)
			if fi, err := e.Info(); err == nil {
				if st, ok := fi.Sys().(*syscall.Stat_t); ok {
					p.mine = int(st.Uid) == me
				}
			}
			if exe, err := os.Readlink("/proc/" + e.Name() + "/exe"); err == nil { // o comm corta em 15
				p.name = filepath.Base(strings.TrimSuffix(exe, " (deleted)"))
			}
			out = append(out, p)
		}
	}
	return out, nil
}
