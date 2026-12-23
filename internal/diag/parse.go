package diag

import (
	"bufio"
	"encoding/json"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/tasantiago/patchd/internal/protocol"
)

// As saídas dos comandos, em texto. Tudo aqui é testável em qualquer sistema.

var pingMillis = regexp.MustCompile(`(?i)(?:time|tempo|zeit|temps)\s*[=<]\s*(\d+(?:[.,]\d+)?)\s*ms`)

// parsePing: houve resposta quando a saída traz o TTL dela (o "host inacessível" do Windows
// sai com código 0, mas sem TTL). O tempo, pelo primeiro "time=" (ou "tempo=").
func parsePing(out string) *protocol.DiagPing {
	p := &protocol.DiagPing{OK: strings.Contains(strings.ToLower(out), "ttl=")}
	if m := pingMillis.FindStringSubmatch(out); p.OK && m != nil {
		p.Millis, _ = strconv.ParseFloat(strings.Replace(m[1], ",", ".", 1), 64)
	}
	return p
}

// parseResolvConf: os nameserver do resolv.conf.
func parseResolvConf(text string) []string {
	var out []string
	for _, l := range strings.Split(text, "\n") {
		if f := strings.Fields(l); len(f) >= 2 && f[0] == "nameserver" {
			out = append(out, strings.SplitN(f[1], "%", 2)[0])
		}
	}
	return uniq(out)
}

var scutilServer = regexp.MustCompile(`(?m)^\s*nameserver\[\d+\]\s*:\s*([^\s%]+)`)

// parseScutilDNS: os servidores do "scutil --dns" do macOS, de todas as redes do Mac (a da VPN, inclusive).
func parseScutilDNS(text string) (dns []string) {
	for _, m := range scutilServer.FindAllStringSubmatch(text, -1) {
		dns = append(dns, m[1])
	}
	return uniq(dns)
}

// parseConnectivity: o que o NetworkManager acha da saída para a internet. Sem a conferência ligada, ele diz "unknown".
func parseConnectivity(out string) string {
	switch strings.TrimSpace(out) {
	case "full":
		return protocol.DiagInternetOK
	case "portal":
		return protocol.DiagInternetPortal
	case "limited", "none":
		return protocol.DiagInternetNone
	}
	return ""
}

// parseProcRoute: o roteador padrão do /proc/net/route (o endereço em hexadecimal, na ordem da
// memória), o de menor métrica.
func parseProcRoute(text string) (best, dev string) {
	bestMetric := int64(-1)
	for i, l := range strings.Split(text, "\n") {
		f := strings.Fields(l)
		if i == 0 || len(f) < 8 || f[1] != "00000000" || f[7] != "00000000" {
			continue
		}
		v, err := strconv.ParseUint(f[2], 16, 32)
		if err != nil || v == 0 {
			continue
		}
		metric, _ := strconv.ParseInt(f[6], 10, 64)
		if bestMetric < 0 || metric < bestMetric {
			best = strings.Join([]string{strconv.FormatUint(v&0xff, 10), strconv.FormatUint(v>>8&0xff, 10),
				strconv.FormatUint(v>>16&0xff, 10), strconv.FormatUint(v>>24&0xff, 10)}, ".")
			bestMetric, dev = metric, f[0]
		}
	}
	return best, dev
}

// parseWireless: o /proc/net/wireless; a qualidade do link é de 0 a 70 nos drivers de hoje.
func parseWireless(text string) *protocol.DiagWiFi {
	for _, l := range strings.Split(text, "\n") {
		f := strings.Fields(l)
		if len(f) < 4 || !strings.HasSuffix(f[0], ":") {
			continue
		}
		q, err := strconv.ParseFloat(strings.TrimSuffix(f[2], "."), 64)
		if err != nil || q <= 0 {
			continue
		}
		return &protocol.DiagWiFi{Signal: int(min(q*100/70, 100))}
	}
	return nil
}

var (
	netshSSID   = regexp.MustCompile(`(?m)^\s*SSID\s*:\s*(.+?)\s*$`)
	netshSignal = regexp.MustCompile(`(?m):\s*(\d{1,3})%\s*$`)
	netshProxy  = regexp.MustCompile(`(?m):\s*((?:https?=)?[A-Za-z0-9._-]+:\d{2,5}(?:;\S+)?)\s*$`)
)

// parseNetshWlan: "netsh wlan show interfaces" em qualquer idioma: a linha SSID não é
// traduzida, e o sinal é a única com %.
func parseNetshWlan(text string) *protocol.DiagWiFi {
	m := netshSignal.FindStringSubmatch(text)
	if m == nil {
		return nil
	}
	n, _ := strconv.Atoi(m[1])
	w := &protocol.DiagWiFi{Signal: min(n, 100)}
	if s := netshSSID.FindStringSubmatch(text); s != nil {
		w.SSID = s[1]
	}
	return w
}

// parseNetshProxy: "netsh winhttp show proxy": o host:porta, se houver.
func parseNetshProxy(text string) string {
	if m := netshProxy.FindStringSubmatch(text); m != nil {
		return m[1]
	}
	return ""
}

var nltestStatus = regexp.MustCompile(`=\s*(\d+)\s+0x[0-9a-fA-F]+`)

// parseSecureChannel: "nltest /sc_query:DOMINIO": o canal seguro da máquina com o controlador.
// nil: a saída não diz.
func parseSecureChannel(text string) (*bool, string) {
	ok := false
	if m := nltestStatus.FindStringSubmatch(text); m != nil {
		ok = m[1] == "0"
		if ok {
			return &ok, ""
		}
		return &ok, "erro " + m[1]
	}
	if strings.Contains(text, "NERR_Success") {
		ok = true
		return &ok, ""
	}
	return nil, ""
}

// parseFailedUnits: "systemctl list-units --state=failed --plain --no-legend".
func parseFailedUnits(text string) []protocol.DiagService {
	out := []protocol.DiagService{}
	for _, l := range strings.Split(text, "\n") {
		f := strings.Fields(strings.TrimLeft(l, "●* "))
		if len(f) < 4 || f[2] != "failed" {
			continue
		}
		out = append(out, protocol.DiagService{Name: f[0], Label: strings.Join(f[4:], " "), State: "falhou"})
	}
	return out
}

// --- impressão ------------------------------------------------------------------------

var (
	lpPrinter = regexp.MustCompile(`^printer (\S+) (.*)$`)
	lpDefault = regexp.MustCompile(`^system default destination: (\S+)`)
	lpJob     = regexp.MustCompile(`^(\S+)-(\d+)\s+\S+\s+\d+\s+(.+)$`)
)

// parseLpstat: "lpstat -r -d -p -o" com LC_ALL=C.
func parseLpstat(text string, now time.Time) *protocol.DiagPrinting {
	p := &protocol.DiagPrinting{}
	if strings.Contains(text, "scheduler is running") {
		p.Running = ptr(true)
	} else if strings.Contains(text, "scheduler is not running") {
		p.Running = ptr(false)
	}
	def := ""
	jobs := map[string]int{}
	var oldest time.Time
	lines := strings.Split(text, "\n")
	for i, l := range lines {
		l = strings.TrimRight(l, "\r ")
		if m := lpDefault.FindStringSubmatch(l); m != nil {
			def = m[1]
			continue
		}
		if m := lpPrinter.FindStringSubmatch(l); m != nil {
			pr := protocol.DiagPrinter{Name: m[1]}
			if strings.HasPrefix(m[2], "disabled") {
				pr.Problem = "parada (desativada na fila)"
				if i+1 < len(lines) && strings.HasPrefix(lines[i+1], "\t") {
					if why := strings.TrimSpace(lines[i+1]); why != "" && why != "reason unknown" {
						pr.Problem += ": " + why
					}
				}
			}
			p.Printers = append(p.Printers, pr)
			continue
		}
		if m := lpJob.FindStringSubmatch(l); m != nil {
			jobs[m[1]]++
			p.Jobs++
			for _, layout := range []string{"Mon Jan _2 15:04:05 2006", "Mon _2 Jan 2006 15:04:05", "Mon 02 Jan 2006 03:04:05 PM MST", "Mon 02 Jan 2006 15:04:05"} {
				if at, err := time.ParseInLocation(layout, strings.Join(strings.Fields(m[3]), " "), now.Location()); err == nil {
					if oldest.IsZero() || at.Before(oldest) {
						oldest = at
					}
					break
				}
			}
		}
	}
	for i := range p.Printers {
		p.Printers[i].Default, p.Printers[i].Jobs = p.Printers[i].Name == def, jobs[p.Printers[i].Name]
	}
	if !oldest.IsZero() && now.After(oldest) {
		p.OldestMinutes = int(now.Sub(oldest).Minutes())
	}
	return p
}

func ptr[T any](v T) *T { return &v }

// printerProblem: o Win32_Printer.DetectedErrorState e o estado, em palavras.
func printerProblem(detected, status int64, offline bool) string {
	switch detected {
	case 3:
		return "pouco papel"
	case 4:
		return "sem papel"
	case 5:
		return "pouco toner"
	case 6:
		return "sem toner"
	case 7:
		return "tampa aberta"
	case 8:
		return "papel atolado"
	case 9:
		return "fora do ar"
	case 10:
		return "pede manutenção"
	case 11:
		return "bandeja de saída cheia"
	}
	switch {
	case offline || status == 7:
		return "fora do ar (offline)"
	case status == 6:
		return "impressão parada"
	}
	return ""
}

// VirtualPrinter: as impressoras que não são de papel (não entram no diagnóstico).
func VirtualPrinter(name string) bool {
	n := strings.ToLower(name)
	for _, v := range []string{"print to pdf", "xps document", "onenote", "fax", "pdfcreator", "pdf24", "cutepdf"} {
		if strings.Contains(n, v) {
			return true
		}
	}
	return false
}

// wmiTime: a data do WMI (20261222T... é "20261222101530.000000-180"; o fim é o fuso em minutos).
func wmiTime(s string) (time.Time, bool) {
	if len(s) < 25 {
		return time.Time{}, false
	}
	zone, err := strconv.Atoi(s[22:25])
	if err != nil {
		return time.Time{}, false
	}
	if s[21] == '-' {
		zone = -zone
	}
	t, err := time.ParseInLocation("20060102150405", s[:14], time.FixedZone("", zone*60))
	return t, err == nil
}

// --- eventos do Linux -----------------------------------------------------------------

type journalLine struct {
	At       string          `json:"__REALTIME_TIMESTAMP"`
	Priority string          `json:"PRIORITY"`
	ID       string          `json:"SYSLOG_IDENTIFIER"`
	Comm     string          `json:"_COMM"`
	Message  json.RawMessage `json:"MESSAGE"`
}

var (
	digits     = regexp.MustCompile(`0x[0-9a-fA-F]+|\d+`)
	oomKilled  = regexp.MustCompile(`(?:Out of memory|Memory cgroup out of memory): Killed process \d+ \(([^)]+)\)`)
	coreDumped = regexp.MustCompile(`^Process \d+ \(([^)]+)\) of user \d+ dumped core`)
	diskError  = regexp.MustCompile(`(?:I/O error, dev (\w+)|critical (?:medium|target) error, dev (\w+))`)
	fsError    = regexp.MustCompile(`(EXT4-fs|XFS|BTRFS)[^:]*error|(?i:Remounting filesystem read-only)`)
)

// parseJournal: "journalctl -p 3 -o json". Agrupa pela origem e pela mensagem sem os números.
func parseJournal(data string) ([]protocol.DiagEvent, []protocol.DiagCrash) {
	type key struct{ src, msg string }
	groups := map[key]*protocol.DiagEvent{}
	var order []key
	var crashes crashSet
	sc := bufio.NewScanner(strings.NewReader(data))
	sc.Buffer(nil, 1<<20)
	for sc.Scan() {
		var l journalLine
		if json.Unmarshal(sc.Bytes(), &l) != nil {
			continue
		}
		var msg string
		if json.Unmarshal(l.Message, &msg) != nil || msg == "" {
			continue // mensagem binária (lista de bytes)
		}
		us, err := strconv.ParseInt(l.At, 10, 64)
		if err != nil {
			continue
		}
		at := time.UnixMicro(us).UTC()
		msg, _, _ = strings.Cut(msg, "\n")
		switch {
		case oomKilled.MatchString(msg):
			crashes.add(protocol.DiagCrashOOM, oomKilled.FindStringSubmatch(msg)[1], at, "")
		case coreDumped.MatchString(msg):
			crashes.add(protocol.DiagCrashApp, coreDumped.FindStringSubmatch(msg)[1], at, "")
		case diskError.MatchString(msg):
			m := diskError.FindStringSubmatch(msg)
			crashes.add(protocol.DiagCrashDisk, m[1]+m[2], at, "")
		case fsError.MatchString(msg):
			crashes.add(protocol.DiagCrashFiles, "", at, msg)
		}
		src := l.ID
		if src == "" {
			src = l.Comm
		}
		k := key{src, digits.ReplaceAllString(msg, "#")}
		e := groups[k]
		if e == nil {
			e = &protocol.DiagEvent{Log: "journal", Source: src, Level: protocol.DiagError, Message: msg}
			groups[k] = e
			order = append(order, k)
		}
		e.Count++
		if at.After(e.Last) {
			e.Last = at
		}
		if l.Priority == "0" || l.Priority == "1" || l.Priority == "2" {
			e.Level = protocol.DiagCritical
		}
	}
	out := make([]protocol.DiagEvent, 0, len(order))
	for _, k := range order {
		out = append(out, *groups[k])
	}
	return sortEvents(out), crashes.list()
}

// sortEvents: os críticos primeiro; depois, os que mais se repetem.
func sortEvents(l []protocol.DiagEvent) []protocol.DiagEvent {
	slices.SortStableFunc(l, func(a, b protocol.DiagEvent) int {
		if a.Level != b.Level {
			if a.Level == protocol.DiagCritical {
				return -1
			}
			return 1
		}
		if a.Count != b.Count {
			return b.Count - a.Count
		}
		return b.Last.Compare(a.Last)
	})
	return l
}

// crashSet junta as quedas do mesmo tipo e nome.
type crashSet struct{ items []protocol.DiagCrash }

func (s *crashSet) add(kind, name string, at time.Time, detail string) {
	s.addVersion(kind, name, "", at, detail)
}

// addVersion: cada versão do programa é uma linha, para o parque dizer em qual o problema começou.
func (s *crashSet) addVersion(kind, name, version string, at time.Time, detail string) {
	for i := range s.items {
		c := &s.items[i]
		if c.Kind == kind && strings.EqualFold(c.Name, name) && c.Version == version {
			c.Count++
			if at.After(c.Last) {
				c.Last = at
				if detail != "" {
					c.Detail = detail
				}
			}
			return
		}
	}
	s.items = append(s.items, protocol.DiagCrash{Kind: kind, Name: name, Version: version, Count: 1, Last: at, Detail: detail})
}

func (s *crashSet) list() []protocol.DiagCrash {
	out := append([]protocol.DiagCrash{}, s.items...)
	slices.SortStableFunc(out, func(a, b protocol.DiagCrash) int { return b.Last.Compare(a.Last) })
	return out
}

// --- quedas do macOS ------------------------------------------------------------------

var macReport = regexp.MustCompile(`^(.+?)[-_](\d{4}-\d{2}-\d{2}-\d{6})(?:[._].*)?\.(ips|crash|panic|hang)$`)

// macCrash: um arquivo de /Library/Logs/DiagnosticReports pelo nome.
func macCrash(file string, loc *time.Location) (kind, name string, at time.Time, ok bool) {
	m := macReport.FindStringSubmatch(file)
	if m == nil {
		return "", "", time.Time{}, false
	}
	at, err := time.ParseInLocation("2006-01-02-150405", m[2], loc)
	if err != nil {
		return "", "", time.Time{}, false
	}
	low := strings.ToLower(m[1])
	switch {
	case m[3] == "panic" || low == "kernel" || strings.HasPrefix(low, "panic"):
		return protocol.DiagCrashSystem, "", at, true
	case strings.HasPrefix(m[1], "JetsamEvent"):
		return protocol.DiagCrashOOM, "", at, true
	case m[3] == "hang":
		return protocol.DiagCrashHang, m[1], at, true
	}
	return protocol.DiagCrashApp, m[1], at, true
}

// --- discos e bateria -----------------------------------------------------------------

// parseSmart: "smartctl -a -j /dev/X". O smartctl sai com código diferente de zero mesmo com a
// leitura boa (cada bit é um aviso): vale o JSON.
func parseSmart(data []byte) (protocol.DiagDisk, bool) {
	var v struct {
		Model    string `json:"model_name"`
		Rotation *int   `json:"rotation_rate"`
		Device   struct {
			Protocol string `json:"protocol"`
		} `json:"device"`
		Status *struct {
			Passed *bool `json:"passed"`
		} `json:"smart_status"`
		Temp *struct {
			Current int `json:"current"`
		} `json:"temperature"`
		NVMe *struct {
			Used int `json:"percentage_used"`
		} `json:"nvme_smart_health_information_log"`
	}
	if json.Unmarshal(data, &v) != nil || v.Model == "" {
		return protocol.DiagDisk{}, false
	}
	d := protocol.DiagDisk{Model: v.Model}
	switch {
	case v.Device.Protocol == "NVMe":
		d.Kind = "NVMe"
	case v.Rotation != nil && *v.Rotation == 0:
		d.Kind = "SSD"
	case v.Rotation != nil && *v.Rotation > 0:
		d.Kind = "HDD"
	}
	if v.Status != nil && v.Status.Passed != nil {
		d.Failing = ptr(!*v.Status.Passed)
	}
	if v.Temp != nil && v.Temp.Current > 0 && v.Temp.Current < 150 {
		d.TempC = &v.Temp.Current
	}
	if v.NVMe != nil {
		d.Wear = &v.NVMe.Used
	}
	return d, true
}

func plistString(text, key string) string {
	m := regexp.MustCompile(`<key>` + regexp.QuoteMeta(key) + `</key>\s*<string>([^<]*)</string>`).FindStringSubmatch(text)
	if m == nil {
		return ""
	}
	return m[1]
}

// parseDiskutil: "diskutil info -plist disk0".
func parseDiskutil(text string) (protocol.DiagDisk, bool) {
	d := protocol.DiagDisk{Model: plistString(text, "MediaName"), Status: plistString(text, "SMARTStatus")}
	if d.Model == "" {
		return d, false
	}
	switch d.Status {
	case "Verified":
		d.Failing = ptr(false)
	case "Failing":
		d.Failing = ptr(true)
	}
	if regexp.MustCompile(`<key>SolidState</key>\s*<true/>`).MatchString(text) {
		d.Kind = "SSD"
	}
	return d, true
}

// parseIoregBattery: "ioreg -rn AppleSmartBattery".
func parseIoregBattery(text string) *protocol.DiagBattery {
	get := func(key string) int {
		m := regexp.MustCompile(`(?m)^[\s|]*"` + key + `" = (\d+)\s*$`).FindStringSubmatch(text)
		if m == nil {
			return 0
		}
		n, _ := strconv.Atoi(m[1])
		return n
	}
	design, full := get("DesignCapacity"), get("AppleRawMaxCapacity")
	if full == 0 { // Macs com Intel: o MaxCapacity vem em mAh
		if m := get("MaxCapacity"); m > 100 {
			full = m
		}
	}
	if design == 0 {
		return nil
	}
	b := &protocol.DiagBattery{Cycles: get("CycleCount"), Health: batteryHealth(full, design)}
	if cur, mx := get("CurrentCapacity"), get("MaxCapacity"); mx > 0 {
		b.Charge = min(cur*100/mx, 100)
	}
	return b
}

func batteryHealth(full, design int) int {
	if full <= 0 || design <= 0 {
		return 0
	}
	return min(full*100/design, 100)
}

// serviceState: o Win32_Service.State em português.
func serviceState(s string) string {
	switch s {
	case "Stopped":
		return "parado"
	case "Paused":
		return "pausado"
	case "Start Pending":
		return "iniciando"
	case "Stop Pending":
		return "parando"
	}
	return s
}

var domainName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9.-]{0,254}$`)

// validDomain: o nome do domínio vai na linha de comando do nltest.
func validDomain(s string) bool { return domainName.MatchString(s) }
