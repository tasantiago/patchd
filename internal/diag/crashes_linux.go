package diag

import (
	"bufio"
	"compress/gzip"
	"context"
	"encoding/json"
	"io"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/tasantiago/patchd/internal/platform"
	"github.com/tasantiago/patchd/internal/protocol"
)

// As quedas no Linux. Quem recebe o programa que caiu muda com a distribuição: no Ubuntu, o apport (um registro que só o root lê, e um arquivo
// por programa em /var/crash); no Fedora, no RHEL e no openSUSE, o systemd-coredump (o journal, e um arquivo por queda); no Debian, ninguém, e
// sobra a linha do núcleo. A Central lê o mesmo com a conta da pessoa: só o que é dela.

const (
	idCoredump = "fc2e22bc6ee647b6b90729ab34a250b1"
	idOOM      = "fe6faa94e7774663a0da52717891d8ef" // o núcleo fechou um programa da unidade
	idOOMD     = "d989611b15e44c9dbf31e3c81256e4ed" // o systemd-oomd fechou a unidade inteira

	maxCrashFile = 4 << 20 // de cada registro, e do começo de cada arquivo de queda
	maxCrashList = 500
	maxBoots     = 20
)

type crashReader struct {
	run  platform.Runner
	jctl string
	root string // vazio: o sistema; nos testes, uma pasta
	uid  int    // 0: o agente, que vê as de todos
	now  time.Time
}

func linuxCrashes(ctx context.Context, c *Collector) (func(*protocol.Diagnosis), error) {
	r := crashReader{run: c.Run, jctl: first("/usr/bin/journalctl", "/bin/journalctl"), uid: os.Getuid(), now: c.Now()}
	list, err := r.read(ctx)
	if err != nil {
		return nil, err
	}
	return func(d *protocol.Diagnosis) { d.Crashes = list }, nil
}

// read junta tudo. errNotHere: ninguém anota as quedas de um jeito que esta conta possa ler; dizer que não houve nenhuma seria inventar.
func (r crashReader) read(ctx context.Context) ([]protocol.DiagCrash, error) {
	var set crashSet
	seen, journal := r.journal(ctx, &set)
	known := false
	switch handler := readText(r.root + "/proc/sys/kernel/core_pattern"); {
	case strings.Contains(handler, "systemd-coredump"):
		known = r.dumps(&set, seen) || journal
	case strings.Contains(handler, "apport"):
		known = r.apport(&set)
	default:
		known = r.uid == 0 && r.faults(ctx, &set)
	}
	if r.uid == 0 {
		r.machine(ctx, &set)
	}
	if !known && len(set.items) == 0 {
		return nil, errNotHere
	}
	return set.list(), nil
}

// recent: dentro dos dias que contam.
func (r crashReader) recent(at time.Time) bool {
	return at.After(r.now.Add(-crashWindow)) && at.Before(r.now.Add(time.Hour))
}

type crashLine struct {
	At      string `json:"__REALTIME_TIMESTAMP"`
	ID      string `json:"MESSAGE_ID"`
	Exe     string `json:"COREDUMP_EXE"`
	Comm    string `json:"COREDUMP_COMM"`
	PID     string `json:"COREDUMP_PID"`
	UID     string `json:"COREDUMP_UID"`
	Version string `json:"COREDUMP_PACKAGE_VERSION"`
	Unit    string `json:"UNIT"`
	Mine    string `json:"USER_UNIT"`
}

// journal lê o systemd-coredump, a falta de memória e os erros do núcleo. Só os campos pedidos: o journal guarda também os argumentos e o
// ambiente do programa que caiu, que podem ter senha. seen: as quedas já contadas.
func (r crashReader) journal(ctx context.Context, set *crashSet) (seen map[string]bool, ok bool) {
	seen = map[string]bool{}
	if r.jctl == "" {
		return seen, false
	}
	kernel, err := r.run.Run(ctx, r.jctl, "--since", "-7d", "-o", "json", "--output-fields=MESSAGE,PRIORITY", "-n", "3000", "--no-pager", "-q",
		"_TRANSPORT=kernel", "PRIORITY=0", "PRIORITY=1", "PRIORITY=2", "PRIORITY=3")
	if err == nil {
		set.items = parseKernel(string(kernel))
	}
	byKernel := slices.ContainsFunc(set.items, func(c protocol.DiagCrash) bool { return c.Kind == protocol.DiagCrashOOM })
	out, err := r.run.Run(ctx, r.jctl, "--since", "-7d", "-o", "json", "--output-fields=MESSAGE_ID,COREDUMP_EXE,COREDUMP_COMM,COREDUMP_PID,COREDUMP_UID,COREDUMP_PACKAGE_VERSION,UNIT,USER_UNIT",
		"-n", "2000", "--no-pager", "-q", "MESSAGE_ID="+idCoredump, "+", "MESSAGE_ID="+idOOMD, "+", "MESSAGE_ID="+idOOM)
	if err != nil {
		return seen, false
	}
	for l := range strings.Lines(string(out)) {
		var x crashLine
		if json.Unmarshal([]byte(l), &x) != nil {
			continue
		}
		us, err := strconv.ParseInt(x.At, 10, 64)
		if err != nil {
			continue
		}
		at := time.UnixMicro(us).UTC()
		switch {
		case x.ID == idCoredump && r.sees(x.UID):
			name := x.Comm
			if x.Exe != "" {
				name = path.Base(x.Exe)
			}
			set.addVersion(protocol.DiagCrashApp, name, x.Version, at, "")
			seen[x.PID+" "+x.Comm] = true
		case x.ID == idOOMD, x.ID == idOOM && !byKernel: // o núcleo já contou, com o nome do programa
			unit := x.Mine
			if unit == "" {
				unit = x.Unit
			}
			if !strings.HasSuffix(unit, ".slice") { // o systemd conta outra vez no grupo que contém a unidade
				set.add(protocol.DiagCrashOOM, unitApp(unit), at, "")
			}
		}
	}
	return seen, true
}

func (r crashReader) sees(uid string) bool { return r.uid == 0 || uid == strconv.Itoa(r.uid) }

var (
	oomKilled = regexp.MustCompile(`(?:Out of memory|Memory cgroup out of memory): Killed process \d+ \(([^)]+)\)`)
	diskError = regexp.MustCompile(`(?:I/O error, dev (\w+)|critical (?:medium|target) error, dev (\w+))`)
	removable = regexp.MustCompile(`^(?:fd|sr|loop)\d`) // o disquete vazio de uma máquina virtual, o CD riscado: não é o disco do computador
	fsError   = regexp.MustCompile(`(EXT4-fs|XFS|BTRFS)[^:]*error|(?i:Remounting filesystem read-only)`)
	thermal   = regexp.MustCompile(`critical temperature reached`)
	gpuFault  = regexp.MustCompile(`ring \S+ timeout, signaled|NVRM: Xid`) // a da AMD e a da NVIDIA
)

// parseKernel: os erros do núcleo, um por linha.
func parseKernel(text string) []protocol.DiagCrash {
	var set crashSet
	for l := range strings.Lines(text) {
		var x journalLine
		var msg string
		if json.Unmarshal([]byte(l), &x) != nil || json.Unmarshal(x.Message, &msg) != nil {
			continue
		}
		us, err := strconv.ParseInt(x.At, 10, 64)
		if err != nil {
			continue
		}
		at := time.UnixMicro(us).UTC()
		msg, _, _ = strings.Cut(msg, "\n")
		if m := oomKilled.FindStringSubmatch(msg); m != nil {
			set.add(protocol.DiagCrashOOM, m[1], at, "")
		} else if m := diskError.FindStringSubmatch(msg); m != nil && !removable.MatchString(m[1]+m[2]) {
			set.add(protocol.DiagCrashDisk, m[1]+m[2], at, "")
		} else if fsError.MatchString(msg) {
			set.add(protocol.DiagCrashFiles, "", at, msg)
		} else if thermal.MatchString(msg) {
			set.add(protocol.DiagCrashHeat, "", at, "")
		} else if gpuFault.MatchString(msg) {
			set.add(protocol.DiagCrashDriver, "", at, msg)
		}
	}
	return set.items
}

var dumpName = regexp.MustCompile(`^core\.(.+)\.(\d+)\.[0-9a-f]{32}\.(\d+)\.(\d{16,17})(?:\.(?:zst|lz4|xz))?$`)

// dumps lê os nomes do que o systemd-coredump guardou: no RHEL, o journal some a cada partida, e os arquivos ficam.
func (r crashReader) dumps(set *crashSet, seen map[string]bool) bool {
	list, err := os.ReadDir(r.root + "/var/lib/systemd/coredump")
	if err != nil {
		return false
	}
	for _, e := range list[:min(len(list), maxCrashList)] {
		m := dumpName.FindStringSubmatch(e.Name())
		if m == nil || !r.sees(m[2]) || seen[m[3]+" "+unescapeUnit(m[1])] {
			continue
		}
		us, _ := strconv.ParseInt(m[4], 10, 64)
		if at := time.UnixMicro(us).UTC(); r.recent(at) {
			set.add(protocol.DiagCrashApp, unescapeUnit(m[1]), at, "")
		}
	}
	return true
}

// apport: o root lê o registro, com cada queda; a pessoa, os arquivos dela, com a última de cada programa. A versão vem deles.
func (r crashReader) apport(set *crashSet) bool {
	reports, dir := r.reports()
	if r.uid != 0 {
		for _, x := range reports {
			set.addVersion(protocol.DiagCrashApp, path.Base(x.exe), x.version, x.at, "")
		}
		return dir
	}
	version := map[string]string{}
	for _, x := range reports {
		version[x.exe] = x.version
	}
	logged := false
	for _, name := range []string{"apport.log", "apport.log.1", "apport.log.2.gz", "apport.log.3.gz", "apport.log.4.gz", "apport.log.5.gz", "apport.log.6.gz", "apport.log.7.gz"} {
		text, ok := readLog(filepath.Join(r.root, "/var/log", name))
		logged = logged || ok
		for l := range strings.Lines(text) {
			if exe, at, ok := parseApport(l, time.Local); ok && r.recent(at) {
				set.addVersion(protocol.DiagCrashApp, path.Base(exe), version[exe], at, "")
			}
		}
	}
	return logged || dir
}

var apportLine = regexp.MustCompile(`^\w+: apport \(pid \d+\) (\w{3} \w{3} [ \d]\d \d\d:\d\d:\d\d \d{4}|\d{4}-\d\d-\d\d \d\d:\d\d:\d\d)(?:,\d+)?: (?:executable: (.+?) \(command line |script: (.+?), interpreted by )`)

// parseApport: a linha com o programa que caiu; os argumentos dele ficam de fora. A hora muda de jeito entre o Ubuntu 22.04 e o 24.04.
func parseApport(line string, loc *time.Location) (exe string, at time.Time, ok bool) {
	m := apportLine.FindStringSubmatch(line)
	if m == nil {
		return "", at, false
	}
	at, err := time.ParseInLocation(time.ANSIC, m[1], loc)
	if err != nil {
		at, err = time.ParseInLocation(time.DateTime, m[1], loc)
	}
	return m[2] + m[3], at.UTC(), err == nil
}

type crashReport struct {
	exe, version string
	at           time.Time
}

// reports lê os cabeçalhos de /var/crash. A pasta aceita arquivo de qualquer conta: nada de atalho, e só o começo de cada um.
func (r crashReader) reports() (out []crashReport, ok bool) {
	dir := r.root + "/var/crash"
	list, err := os.ReadDir(dir)
	if err != nil {
		return nil, false
	}
	for _, e := range list[:min(len(list), maxCrashList)] {
		if !strings.HasSuffix(e.Name(), ".crash") || !e.Type().IsRegular() {
			continue
		}
		fi, err := e.Info()
		if err != nil || !r.recent(fi.ModTime()) {
			continue
		}
		if st, is := fi.Sys().(*syscall.Stat_t); is && r.uid != 0 && int(st.Uid) != r.uid {
			continue
		}
		x := crashReport{at: fi.ModTime().UTC()}
		if x.exe, x.version = reportHead(filepath.Join(dir, e.Name())); x.exe != "" {
			out = append(out, x)
		}
	}
	return out, true
}

// reportHead lê o caminho do programa e a versão do pacote dele: "Package: firefox 146.0-1ubuntu1 [modified: ...]".
func reportHead(file string) (exe, version string) {
	f, err := os.OpenFile(file, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0) // #nosec G304 -- da pasta de quedas do sistema, sem seguir atalho
	if err != nil {
		return "", ""
	}
	defer func() { _ = f.Close() }()
	sc := bufio.NewScanner(io.LimitReader(f, maxCrashFile))
	sc.Buffer(nil, 1<<20)
	for sc.Scan() && (exe == "" || version == "") {
		if v, ok := strings.CutPrefix(sc.Text(), "ExecutablePath: "); ok {
			exe = v
		} else if v, ok := strings.CutPrefix(sc.Text(), "Package: "); ok {
			if p := strings.Fields(v); len(p) > 1 && !strings.HasPrefix(p[1], "(") { // "(not installed)"
				version = p[1]
			}
		}
	}
	return exe, version
}

func readLog(file string) (string, bool) {
	f, err := os.Open(file) // #nosec G304 -- um dos nomes acima
	if err != nil {
		return "", false
	}
	defer func() { _ = f.Close() }()
	var in io.Reader = f
	if strings.HasSuffix(file, ".gz") {
		if in, err = gzip.NewReader(f); err != nil {
			return "", false
		}
	}
	b, _ := io.ReadAll(io.LimitReader(in, maxCrashFile)) // o que deu para ler vale
	return string(b), true
}

var faultLine = regexp.MustCompile(`^(\d+)\.\d+ \S+ kernel: (?:traps: )?(.{1,15})\[\d+\](?:: segfault at | (?:trap |general protection))`)

// faults: sem ninguém para receber o programa que caiu, o núcleo ainda conta quem errou a memória.
func (r crashReader) faults(ctx context.Context, set *crashSet) bool {
	if r.jctl == "" {
		return false
	}
	out, err := r.run.Run(ctx, r.jctl, "--since", "-7d", "-o", "short-unix", "-n", "20000", "--no-pager", "-q", "_TRANSPORT=kernel", "PRIORITY=6")
	if err != nil {
		return false
	}
	for l := range strings.Lines(string(out)) {
		if m := faultLine.FindStringSubmatch(l); m != nil {
			s, _ := strconv.ParseInt(m[1], 10, 64)
			set.add(protocol.DiagCrashApp, m[2], time.Unix(s, 0).UTC(), "")
		}
	}
	return true
}

var (
	bootLine = regexp.MustCompile(`^\s*(-?\d+)\s+([0-9a-f]{32})\s`)
	// cleanEnd e cleanInit: o que o journal guarda por último quando o sistema encerra. As do segundo valem só do processo 1: o systemd de cada
	// pessoa diz o mesmo quando ela sai da sessão.
	cleanEnd  = regexp.MustCompile(`^(?:Journal stopped$|System is (?:powering|rebooting|halting))`)
	cleanInit = regexp.MustCompile(`^(?:Reached target .*(?:Shutdown|Power.?Off|Reboot|Halt|Unmount All)|Stopped target .*(?:Basic System|Multi-User System|Graphical Interface)|Stopp(?:ing|ed) .*Flush Journal)`)
	dozing    = regexp.MustCompile(`^(?:PM: suspend entry|Entering sleep state|Performing sleep operation|Suspending system)`)
	kdumpDir  = regexp.MustCompile(`^(?:\d{12}|\S+-\d{4}-\d\d-\d\d-\d\d:\d\d:\d\d)$`)
)

// machine: o computador inteiro. A partida anterior que não terminou de encerrar foi falta de energia, travamento ou queda do núcleo; a do
// núcleo deixa uma pasta (pstore, kdump).
func (r crashReader) machine(ctx context.Context, set *crashSet) {
	type end struct {
		at     time.Time
		detail string
	}
	var ends []end
	for _, id := range r.boots(ctx) {
		tail, err := r.run.Run(ctx, r.jctl, "-b", id, "-n", "80", "-o", "json", "--output-fields=MESSAGE,_PID", "--no-pager", "-q")
		if err != nil {
			break
		}
		at, clean, slept := bootEnd(string(tail))
		if !r.recent(at) {
			break
		}
		if e := (end{at: at}); !clean {
			if slept {
				e.detail = "estava suspenso: a bateria pode ter acabado"
			}
			ends = append(ends, e)
		}
	}
	for _, at := range r.panics() {
		set.add(protocol.DiagCrashSystem, "", at, "")
		if i := slices.IndexFunc(ends, func(e end) bool { return e.at.Before(at) }); i >= 0 { // a mesma queda, vista dos dois lados
			ends = slices.Delete(ends, i, i+1)
		}
	}
	for _, e := range ends {
		set.add(protocol.DiagCrashPower, "", e.at, e.detail)
	}
}

// boots: as partidas anteriores, da mais nova para a mais velha, qualquer que seja a ordem em que esta versão do systemd as mostra.
func (r crashReader) boots(ctx context.Context) (ids []string) {
	if r.jctl == "" {
		return nil
	}
	out, _ := r.run.Run(ctx, r.jctl, "--list-boots", "--no-pager", "-q")
	type boot struct {
		n  int
		id string
	}
	var list []boot
	for l := range strings.Lines(string(out)) {
		if m := bootLine.FindStringSubmatch(l); m != nil {
			n, _ := strconv.Atoi(m[1])
			list = append(list, boot{n, m[2]})
		}
	}
	slices.SortFunc(list, func(a, b boot) int { return b.n - a.n })
	for _, b := range list[:min(len(list), maxBoots)] {
		if b.n < 0 { // zero é a de agora
			ids = append(ids, b.id)
		}
	}
	return ids
}

// bootEnd lê o fim de uma partida: a hora, se o sistema encerrou, e se a última coisa que fez foi suspender.
func bootEnd(tail string) (at time.Time, clean, slept bool) {
	for l := range strings.Lines(tail) {
		var x journalLine
		var msg string
		if json.Unmarshal([]byte(l), &x) != nil {
			continue
		}
		if us, err := strconv.ParseInt(x.At, 10, 64); err == nil {
			at = time.UnixMicro(us).UTC()
		}
		if json.Unmarshal(x.Message, &msg) != nil {
			continue
		}
		clean = clean || cleanEnd.MatchString(msg) || x.PID == "1" && cleanInit.MatchString(msg)
		slept = dozing.MatchString(msg) || slept && strings.HasPrefix(msg, "Filesystems sync")
	}
	return at, clean, slept
}

// panics: as quedas do núcleo, pelas pastas que o systemd-pstore e o kdump deixam.
func (r crashReader) panics() (out []time.Time) {
	for _, p := range []struct {
		dir string
		is  func(string) bool
	}{{"/var/lib/systemd/pstore", func(string) bool { return true }}, {"/var/crash", kdumpDir.MatchString}} {
		list, _ := os.ReadDir(r.root + p.dir)
		for _, e := range list[:min(len(list), maxCrashList)] {
			if fi, err := e.Info(); err == nil && e.IsDir() && p.is(e.Name()) && r.recent(fi.ModTime()) {
				out = append(out, fi.ModTime().UTC())
			}
		}
	}
	return out
}

var (
	unitEscape = regexp.MustCompile(`\\x[0-9a-f]{2}`)
	launchers  = []string{"gnome", "cinnamon", "flatpak", "dbus", "KDE", "glib", "xfce4", "mate", "ptyxis"}
	wholeUnit  = regexp.MustCompile(`^(?:user|session)(?:-\w+|@\d+)?$|^init$|^-$`) // a sessão inteira: não é um programa
	uuidTail   = regexp.MustCompile(`[-.][0-9a-f]{8}-(?:[0-9a-f]{4}-){3}[0-9a-f]{12}$`)
)

// unescapeUnit desfaz a escrita do systemd: "google\x2dchrome" é "google-chrome".
func unescapeUnit(s string) string {
	return unitEscape.ReplaceAllStringFunc(s, func(x string) string {
		n, _ := strconv.ParseUint(x[2:], 16, 8)
		return string(rune(n))
	})
}

// unitApp: o programa de uma unidade: "app-gnome-google\x2dchrome-4321.scope", "snap.firefox.firefox-<uuid>.scope".
func unitApp(unit string) string {
	name := path.Base(unit)
	for _, suffix := range []string{".scope", ".service", ".slice"} {
		name = strings.TrimSuffix(name, suffix)
	}
	name = uuidTail.ReplaceAllString(name, "")
	switch {
	case unit == "", wholeUnit.MatchString(name):
		return ""
	case strings.HasPrefix(name, "org.gnome.Shell"):
		return "gnome-shell"
	case strings.HasPrefix(name, "vte-spawn"), strings.HasPrefix(name, "tmux-spawn"):
		return "Terminal"
	case strings.HasPrefix(name, "snap."):
		return strings.Split(name, ".")[1]
	case strings.HasPrefix(name, "app-"):
		name, _, _ = strings.Cut(strings.TrimPrefix(name, "app-"), "@")
		p := strings.Split(name, "-")
		if _, err := strconv.Atoi(p[len(p)-1]); err == nil && len(p) > 1 {
			p = p[:len(p)-1]
		}
		if len(p) > 1 && slices.Contains(launchers, p[0]) {
			p = p[1:]
		}
		name = unescapeUnit(strings.Join(p, "-"))
	default:
		name, _, _ = strings.Cut(unescapeUnit(name), "@")
	}
	if p := strings.Split(name, "."); len(p) > 2 { // "org.gnome.Nautilus"
		name = p[len(p)-1]
	}
	return name
}
