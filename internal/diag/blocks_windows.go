package diag

import (
	"context"
	"errors"
	"fmt"
	"net/netip"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"

	"github.com/tasantiago/patchd/internal/certs"
	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/wevt"
	"github.com/tasantiago/patchd/internal/wincom"
)

var systemBlocks = []block{
	{protocol.DiagBlockNetwork, winNetwork}, {protocol.DiagBlockDomain, winDomain}, {protocol.DiagBlockAccounts, winAccounts}, {protocol.DiagBlockCerts, winCerts}, {protocol.DiagBlockServices, winServices},
	{protocol.DiagBlockPrinting, winPrinting}, {protocol.DiagBlockEvents, winEvents}, {protocol.DiagBlockCrashes, winCrashBlock}, {protocol.DiagBlockBoot, winBootBlock}, {protocol.DiagBlockShares, sharesBlock},
	{protocol.DiagBlockDisks, winDisks}, {protocol.DiagBlockBattery, winBattery},
}

var (
	kernel32           = windows.NewLazySystemDLL("kernel32.dll")
	procGetTickCount64 = kernel32.NewProc("GetTickCount64")
)

// winCerts: os certificados digitais (internal/certs).
func winCerts(ctx context.Context, c *Collector) (func(*protocol.Diagnosis), error) {
	list, err := certs.Read(ctx, c.Now())
	return func(d *protocol.Diagnosis) { d.Certs = list }, err
}

func cpuCount() int { return runtime.NumCPU() }

func uptime() (time.Duration, error) {
	r, _, _ := procGetTickCount64.Call()
	if r == 0 {
		return 0, errors.New("GetTickCount64 devolveu zero")
	}
	return time.Duration(r) * time.Millisecond, nil // #nosec G115 -- milissegundos desde o boot
}

func system32(name string) string {
	root := os.Getenv("SystemRoot")
	if root == "" {
		root = `C:\Windows`
	}
	return filepath.Join(root, "System32", name)
}

// query faz uma consulta WMI, com as propriedades dadas.
func query(namespace, class, where string, props ...string) ([]wincom.Row, error) {
	wql := "SELECT " + strings.Join(props, ", ") + " FROM " + class
	if where != "" {
		wql += " WHERE " + where
	}
	return wincom.Query(namespace, wql, props)
}

func text(v any) string {
	if s, ok := v.(string); ok {
		return strings.TrimSpace(s)
	}
	return ""
}

func number(v any) int64 {
	switch n := v.(type) {
	case int32:
		return int64(n)
	case int64:
		return n
	case uint32:
		return int64(n)
	case uint8:
		return int64(n)
	case int16:
		return int64(n)
	case uint16:
		return int64(n)
	case string: // os inteiros de 64 bits do WMI vêm em texto
		var x int64
		_, _ = fmt.Sscan(n, &x)
		return x
	}
	return 0
}

func boolean(v any) bool { b, _ := v.(bool); return b }

// --- rede -----------------------------------------------------------------------------

// adapters lê o roteador (IPv4) e os DNS das placas ligadas; a de menor métrica dá o roteador.
func adapters() (gateway string, dns []string, suffix string, mbps int, err error) {
	size := uint32(15000)
	var buf []byte
	for range 4 {
		buf = make([]byte, size)
		err = windows.GetAdaptersAddresses(windows.AF_UNSPEC, windows.GAA_FLAG_INCLUDE_GATEWAYS|windows.GAA_FLAG_SKIP_ANYCAST|windows.GAA_FLAG_SKIP_MULTICAST, 0,
			(*windows.IpAdapterAddresses)(unsafe.Pointer(&buf[0])), &size)
		if !errors.Is(err, windows.ERROR_BUFFER_OVERFLOW) {
			break
		}
	}
	if err != nil {
		return "", nil, "", 0, fmt.Errorf("GetAdaptersAddresses: %w", err)
	}
	best := ^uint32(0)
	for a := (*windows.IpAdapterAddresses)(unsafe.Pointer(&buf[0])); a != nil; a = a.Next {
		if a.OperStatus != windows.IfOperStatusUp || a.IfType == windows.IF_TYPE_SOFTWARE_LOOPBACK {
			continue
		}
		hasGateway := false
		for g := a.FirstGatewayAddress; g != nil; g = g.Next {
			ip, ok := netip.AddrFromSlice(g.Address.IP())
			if ip = ip.Unmap(); !ok || !ip.Is4() || ip.IsUnspecified() {
				continue
			}
			hasGateway = true
			if a.Ipv4Metric < best {
				best, gateway = a.Ipv4Metric, ip.String()
				suffix, mbps = windows.UTF16PtrToString(a.DnsSuffix), 0
				if a.IfType == windows.IF_TYPE_ETHERNET_CSMACD && a.ReceiveLinkSpeed < 1<<40 { // sem saber, vem tudo em um
					mbps = int(a.ReceiveLinkSpeed / 1e6) // #nosec G115 -- conferido acima
				}
			}
		}
		for s := a.FirstDnsServerAddress; s != nil; s = s.Next {
			ip, ok := netip.AddrFromSlice(s.Address.IP())
			// Os fec0:0:0:ffff::1 a 3 são os padrão do IPv6 sem DNS configurado: não existem.
			if ip = ip.Unmap(); !ok || strings.HasPrefix(ip.String(), "fec0:") {
				continue
			}
			if hasGateway {
				dns = append(dns, ip.String())
			}
		}
	}
	return gateway, dns, suffix, mbps, nil
}

// DNSServers: os servidores de DNS que esta máquina usa.
func DNSServers() []string {
	_, dns, _, _, _ := adapters()
	return dns
}

func winNetwork(ctx context.Context, c *Collector) (func(*protocol.Diagnosis), error) {
	gw, dns, suffix, mbps, err := adapters()
	if err != nil {
		return nil, err
	}
	internet := make(chan string, 1)
	go func() { internet <- winInternet(ctx) }()
	n := c.network(ctx, gw, dns, suffix, system32("ping.exe"), "-n", "2", "-w", "2000")
	n.LinkMbps, n.Drops, n.Internet = mbps, readWinDrops(ctx, c), <-internet
	if out, err := c.Run.Run(ctx, system32("netsh.exe"), "wlan", "show", "interfaces"); err == nil { // sem Wi-Fi, o serviço nem roda
		n.WiFi = parseNetshWlan(wevt.Decode(out))
	}
	if out, err := c.Run.Run(ctx, system32("netsh.exe"), "winhttp", "show", "proxy"); err == nil {
		n.Proxy = parseNetshProxy(wevt.Decode(out))
	}
	return func(d *protocol.Diagnosis) { d.Network = &n }, nil
}

// Os eventos do Windows. A rede conectou (10000) e desconectou (10001), no log do NetworkProfile, que vale para
// qualquer placa; e os de energia, no do sistema.
const (
	winLinkLog    = "Microsoft-Windows-NetworkProfile/Operational"
	winLinkQuery  = "(EventID=10000 or EventID=10001)"
	winPowerQuery = "Provider[@Name='Microsoft-Windows-Kernel-Power' or @Name='Microsoft-Windows-Kernel-General' or @Name='Microsoft-Windows-Power-Troubleshooter' or @Name='EventLog'] and " +
		"(EventID=1 or EventID=12 or EventID=13 or EventID=42 or EventID=107 or EventID=109 or EventID=506 or EventID=507 or EventID=6005 or EventID=6006)"
)

// readWinDrops: as quedas da rede. Sem os eventos de energia, não se sabe o que foi suspender: nada é dito.
func readWinDrops(ctx context.Context, c *Collector) *protocol.DiagDrops {
	ctx, cancel := context.WithTimeout(ctx, dropLimit)
	defer cancel()
	links, err := events(ctx, c, winLinkLog, winLinkQuery, dropWindow, 1000)
	if err != nil {
		return nil
	}
	power, err := events(ctx, c, "System", winPowerQuery, dropWindow, 1000)
	if err != nil {
		return nil
	}
	return winDrops(links, power)
}

func winDomain(ctx context.Context, c *Collector) (func(*protocol.Diagnosis), error) {
	var m protocol.DiagDomain
	err := wincom.Do(ctx, func() error {
		rows, err := query(`root\cimv2`, "Win32_ComputerSystem", "", "PartOfDomain", "Domain")
		if err == nil && len(rows) > 0 {
			m.Joined = boolean(rows[0]["PartOfDomain"])
			if m.Joined {
				m.Name = text(rows[0]["Domain"])
			}
		}
		return err
	})
	if err != nil {
		return nil, err
	}
	if m.Joined && validDomain(m.Name) {
		// O nltest sai com código de erro quando o canal está quebrado: vale o texto.
		out, _ := c.Run.Run(ctx, system32("nltest.exe"), "/sc_query:"+m.Name)
		m.SecureChannel, m.Detail = parseSecureChannel(wevt.Decode(out))
	}
	return func(d *protocol.Diagnosis) { d.Domain = &m }, nil
}

func winServices(ctx context.Context, _ *Collector) (func(*protocol.Diagnosis), error) {
	list := []protocol.DiagService{}
	err := wincom.Do(ctx, func() error {
		rows, err := query(`root\cimv2`, "Win32_Service", "StartMode='Auto' AND State<>'Running'", "Name", "DisplayName", "State", "ExitCode")
		for _, r := range rows {
			s := protocol.DiagService{Name: text(r["Name"]), Label: text(r["DisplayName"]), State: serviceState(text(r["State"])), ExitCode: number(r["ExitCode"])}
			if s.Name != "" {
				list = append(list, s)
			}
		}
		return err
	})
	return func(d *protocol.Diagnosis) { d.Services = list }, err
}

// --- impressão ------------------------------------------------------------------------

func winPrinting(ctx context.Context, c *Collector) (func(*protocol.Diagnosis), error) {
	p := &protocol.DiagPrinting{}
	err := wincom.Do(ctx, func() error {
		rows, err := query(`root\cimv2`, "Win32_Service", "Name='Spooler'", "State")
		if err != nil {
			return err
		}
		running := len(rows) > 0 && strings.EqualFold(text(rows[0]["State"]), "Running")
		p.Running = &running
		if !running {
			return nil // as consultas de impressora falham sem o serviço
		}
		jobs := map[string]int{}
		rows, err = query(`root\cimv2`, "Win32_PrintJob", "", "Name", "TimeSubmitted")
		if err != nil {
			return err
		}
		for _, r := range rows {
			p.Jobs++
			name := text(r["Name"]) // "Impressora, 12"
			if i := strings.LastIndex(name, ","); i > 0 {
				jobs[name[:i]]++
			}
			at, ok := r["TimeSubmitted"].(time.Time)
			if !ok {
				at, ok = wmiTime(text(r["TimeSubmitted"]))
			}
			if age := int(c.Now().Sub(at).Minutes()); ok && age > p.OldestMinutes {
				p.OldestMinutes = age
			}
		}
		rows, err = query(`root\cimv2`, "Win32_Printer", "", "Name", "Default", "WorkOffline", "DetectedErrorState", "PrinterStatus")
		for _, r := range rows {
			name := text(r["Name"])
			if name == "" || VirtualPrinter(name) {
				continue
			}
			p.Printers = append(p.Printers, protocol.DiagPrinter{Name: name, Default: boolean(r["Default"]), Jobs: jobs[name],
				Problem: printerProblem(number(r["DetectedErrorState"]), number(r["PrinterStatus"]), boolean(r["WorkOffline"]))})
		}
		return err
	})
	return func(d *protocol.Diagnosis) { d.Printing = p }, err
}

// --- eventos --------------------------------------------------------------------------

// winCrashSystem e winCrashApps: os eventos que contam uma queda, em cada log.
const (
	winCrashSystem = `(EventID=41 or EventID=6008 or EventID=1001 or EventID=7 or EventID=51 or EventID=153 or EventID=129 or EventID=55 or EventID=98 or EventID=4101 or EventID=86)`
	winCrashApps   = `(EventID=1000 or EventID=1002)`
)

// events lê os eventos do log, do mais novo para o mais antigo.
func events(ctx context.Context, c *Collector, log, filter string, window time.Duration, limit int) ([]winEvent, error) {
	q := fmt.Sprintf("*[System[%s and TimeCreated[timediff(@SystemTime) <= %d]]]", filter, window.Milliseconds())
	out, err := c.Run.Run(ctx, system32("wevtutil.exe"), "qe", log, "/q:"+q, "/f:RenderedXml", "/rd:true", fmt.Sprintf("/c:%d", limit), "/uni:true")
	return wevt.Parse(wevt.Decode(out)), err
}

func winEvents(ctx context.Context, c *Collector) (func(*protocol.Diagnosis), error) {
	var all []protocol.DiagEvent
	var errs []error
	for _, log := range []string{"System", "Application"} {
		list, err := events(ctx, c, log, "(Level=1 or Level=2)", eventWindow, 300)
		if err != nil {
			errs = append(errs, err)
		}
		all = append(all, groupWin(log, list)...)
	}
	all = sortEvents(all)
	return func(d *protocol.Diagnosis) { d.Events = all }, errors.Join(errs...)
}

func winCrashBlock(ctx context.Context, c *Collector) (func(*protocol.Diagnosis), error) {
	system, err1 := events(ctx, c, "System", winCrashSystem, crashWindow, 200)
	apps, err2 := events(ctx, c, "Application", winCrashApps, crashWindow, 200)
	list := winCrashes(system, apps)
	return func(d *protocol.Diagnosis) { d.Crashes = list }, errors.Join(err1, err2)
}

// --- partida --------------------------------------------------------------------------

// bootLog: onde o Windows anota quanto cada partida demorou e o que a atrasou.
const (
	bootLog       = "Microsoft-Windows-Diagnostics-Performance/Operational"
	bootQuery     = "(EventID=100)"
	bootSlowQuery = "(EventID>=101 and EventID<=110)"
)

func winBootBlock(ctx context.Context, c *Collector) (func(*protocol.Diagnosis), error) {
	boots, err := events(ctx, c, bootLog, bootQuery, bootWindow, 2*protocol.MaxDiagBoots)
	if err != nil && len(boots) == 0 {
		return nil, errNotHere // o Windows Server não tem este registro, e uma instituição pode desligá-lo
	}
	slow, err := events(ctx, c, bootLog, bootSlowQuery, bootWindow, 200)
	b := winBoot(boots, slow)
	if b == nil {
		return nil, errNotHere
	}
	return func(d *protocol.Diagnosis) { d.Boot = b }, err
}

// --- discos e bateria -----------------------------------------------------------------

func winDisks(ctx context.Context, _ *Collector) (func(*protocol.Diagnosis), error) {
	list := []protocol.DiagDisk{}
	err := wincom.Do(ctx, func() error {
		rows, err := query(`root\Microsoft\Windows\Storage`, "MSFT_PhysicalDisk", "", "FriendlyName", "HealthStatus", "MediaType", "BusType")
		if err != nil {
			return err
		}
		for _, r := range rows {
			d := protocol.DiagDisk{Model: text(r["FriendlyName"]), Kind: map[int64]string{3: "HDD", 4: "SSD"}[number(r["MediaType"])]}
			if number(r["BusType"]) == 17 {
				d.Kind = "NVMe"
			}
			switch number(r["HealthStatus"]) {
			case 0:
				d.Failing = ptr(false)
			case 1:
				d.Status = "o Windows avisa que o disco pode falhar"
			case 2:
				d.Failing, d.Status = ptr(true), "o Windows marca o disco como com defeito"
			}
			if d.Model != "" {
				list = append(list, d)
			}
		}
		// A previsão de falha do SMART (o disco avisa que vai parar). Sem suporte: a classe falha.
		rows, err = query(`root\wmi`, "MSStorageDriver_FailurePredictStatus", "PredictFailure=TRUE", "InstanceName")
		if err == nil && len(rows) > 0 && !slices.ContainsFunc(list, func(d protocol.DiagDisk) bool { return d.Failing != nil && *d.Failing }) {
			d := protocol.DiagDisk{Model: text(rows[0]["InstanceName"])}
			if len(list) == 1 {
				d = list[0]
				list = nil
			}
			d.Failing, d.Status = ptr(true), "o SMART do disco prevê falha"
			list = append(list, d)
		}
		return nil
	})
	return func(d *protocol.Diagnosis) { d.DiskHealth = list }, err
}

func winBattery(ctx context.Context, _ *Collector) (func(*protocol.Diagnosis), error) {
	var b *protocol.DiagBattery
	err := wincom.Do(ctx, func() error {
		rows, err := query(`root\cimv2`, "Win32_Battery", "", "EstimatedChargeRemaining")
		if err != nil || len(rows) == 0 {
			return err
		}
		b = &protocol.DiagBattery{Charge: int(number(rows[0]["EstimatedChargeRemaining"]))}
		design, err1 := query(`root\wmi`, "BatteryStaticData", "", "DesignedCapacity")
		full, err2 := query(`root\wmi`, "BatteryFullChargedCapacity", "", "FullChargedCapacity")
		if err1 == nil && err2 == nil && len(design) > 0 && len(full) > 0 {
			b.Health = batteryHealth(int(number(full[0]["FullChargedCapacity"])), int(number(design[0]["DesignedCapacity"])))
		}
		return nil
	})
	if err == nil && b == nil {
		return nil, errNotHere
	}
	return func(d *protocol.Diagnosis) { d.Battery = b }, err
}

// --- processos ------------------------------------------------------------------------

// readProcesses: a lista do núcleo (NtQuerySystemInformation) já traz os tempos e a memória de
// todos, sem abrir processo por processo (os protegidos recusariam).
func readProcesses(context.Context) ([]proc, error) {
	size := uint32(1 << 20)
	var buf []byte
	for {
		buf = make([]byte, size)
		var need uint32
		err := windows.NtQuerySystemInformation(windows.SystemProcessInformation, unsafe.Pointer(&buf[0]), size, &need)
		if err == nil {
			break
		}
		if !errors.Is(err, windows.STATUS_INFO_LENGTH_MISMATCH) || size >= 64<<20 {
			return nil, fmt.Errorf("NtQuerySystemInformation: %w", err)
		}
		size = max(need+64<<10, size*2)
	}
	var session uint32
	_ = windows.ProcessIdToSessionId(windows.GetCurrentProcessId(), &session) // a 0 é a dos serviços
	var out []proc
	for off := uint32(0); ; {
		p := (*windows.SYSTEM_PROCESS_INFORMATION)(unsafe.Pointer(&buf[off]))
		if p.UniqueProcessID != 0 { // o 0 é o tempo ocioso
			name := p.ImageName.String()
			if name == "" {
				name = "System"
			}
			out = append(out, proc{name: name, pid: int64(p.UniqueProcessID), // #nosec G115 -- o PID cabe
				cpu: time.Duration(p.UserTime+p.KernelTime) * 100, mem: uint64(p.WorkingSetSize), own: uint64(max(p.WorkingSetPrivateSize, 0)), // #nosec G115 -- sem negativos
				born: uint64(max(p.CreateTime, 0)), mine: p.SessionID == session && session != 0}) // #nosec G115 -- idem
		}
		if p.NextEntryOffset == 0 || off+p.NextEntryOffset >= size {
			break
		}
		off += p.NextEntryOffset
	}
	runtime.KeepAlive(buf)
	return out, nil
}
