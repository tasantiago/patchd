package diag

import (
	"compress/gzip"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/protocol"
)

var agoraQueda = time.Date(2026, 12, 24, 12, 0, 0, 0, time.UTC)

// journalFalso responde a cada consulta pelo que ela procura.
type journalFalso struct {
	nucleo, quedas, avisos, partidas string
	fins                             map[string]string
	pediu                            []string
}

func (j *journalFalso) Run(_ context.Context, _ string, args ...string) ([]byte, error) {
	l := strings.Join(args, " ")
	j.pediu = append(j.pediu, l)
	switch {
	case strings.Contains(l, "--list-boots"):
		return []byte(j.partidas), nil
	case args[0] == "-b":
		return []byte(j.fins[args[1]]), nil
	case strings.Contains(l, idCoredump):
		return []byte(j.quedas), nil
	case strings.Contains(l, "PRIORITY=6"):
		return []byte(j.avisos), nil
	case strings.Contains(l, "_TRANSPORT=kernel"):
		return []byte(j.nucleo), nil
	}
	return nil, errors.New("consulta desconhecida: " + l)
}

func us(t time.Time) string { return fmt.Sprint(t.UnixMicro()) }

// sistema monta a raiz de um computador: quem recebe as quedas, e os arquivos.
func sistema(t *testing.T, recebe string, arquivos map[string]string) string {
	raiz := t.TempDir()
	arquivos["/proc/sys/kernel/core_pattern"] = recebe
	for nome, texto := range arquivos {
		p := filepath.Join(raiz, nome)
		if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(texto), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(p, agoraQueda.Add(-time.Hour), agoraQueda.Add(-time.Hour)); err != nil {
			t.Fatal(err)
		}
	}
	return raiz
}

func resumo(l []protocol.DiagCrash) (out []string) {
	for _, c := range l {
		out = append(out, strings.TrimSpace(fmt.Sprintf("%s %s %s %d", c.Kind, c.Name, c.Version, c.Count)))
	}
	slices.Sort(out)
	return out
}

const recebeSystemd, recebeApport = "|/usr/lib/systemd/systemd-coredump %P %u %g %s %t %c %h\n", "|/usr/share/apport/apport -p%p -s%s -c%c -d%d -P%P -u%u -g%g -F%F -- %E\n"

func TestQuedasPeloSystemd(t *testing.T) {
	ontem := agoraQueda.Add(-20 * time.Hour)
	j := &journalFalso{
		nucleo: `{"__REALTIME_TIMESTAMP":"` + us(ontem) + `","MESSAGE":"Out of memory: Killed process 4321 (firefox) total-vm:1kB"}
{"__REALTIME_TIMESTAMP":"` + us(ontem) + `","MESSAGE":"blk_update_request: I/O error, dev sda, sector 5"}
{"__REALTIME_TIMESTAMP":"` + us(ontem) + `","MESSAGE":"EXT4-fs error (device sda2): ext4_find_entry:1455: inode #2: comm ls: reading directory lblock 0"}
{"__REALTIME_TIMESTAMP":"` + us(ontem) + `","MESSAGE":"EXT4-fs (sda2): error count since last fsck: 3"}
{"__REALTIME_TIMESTAMP":"` + us(ontem) + `","MESSAGE":"thermal thermal_zone0: acpitz: critical temperature reached, shutting down"}
{"__REALTIME_TIMESTAMP":"` + us(ontem) + `","MESSAGE":"amdgpu 0000:03:00.0: [drm:amdgpu_job_timedout [amdgpu]] *ERROR* ring gfx timeout, signaled seq=1, emitted seq=2"}
{"__REALTIME_TIMESTAMP":"` + us(ontem) + `","MESSAGE":"I/O error, dev fd0, sector 0 op 0x0:(READ) flags 0x0 phys_seg 1 prio class 2"}
{"__REALTIME_TIMESTAMP":"x","MESSAGE":"Out of memory: Killed process 1 (y)"}
{"__REALTIME_TIMESTAMP":"1","MESSAGE":[1,2]}
lixo`,
		// O campo MESSAGE nem é pedido: com a pilha do programa, ele passa de 4 KB e o journalctl o entrega vazio.
		quedas: `{"__REALTIME_TIMESTAMP":"` + us(ontem) + `","MESSAGE_ID":"` + idCoredump + `","COREDUMP_EXE":"/usr/lib64/firefox/firefox","COREDUMP_COMM":"Web Content","COREDUMP_PID":"900","COREDUMP_UID":"1000","COREDUMP_PACKAGE_VERSION":"146.0-1.fc43"}
{"__REALTIME_TIMESTAMP":"` + us(ontem.Add(time.Hour)) + `","MESSAGE_ID":"` + idCoredump + `","COREDUMP_EXE":"/usr/lib64/firefox/firefox","COREDUMP_COMM":"firefox","COREDUMP_PID":"901","COREDUMP_UID":"1000","COREDUMP_PACKAGE_VERSION":"146.0-1.fc43"}
{"__REALTIME_TIMESTAMP":"` + us(ontem) + `","MESSAGE_ID":"` + idCoredump + `","COREDUMP_COMM":"outra-pessoa","COREDUMP_PID":"77","COREDUMP_UID":"1002"}
{"__REALTIME_TIMESTAMP":"` + us(ontem) + `","MESSAGE_ID":"` + idOOM + `","USER_UNIT":"app-gnome-firefox-4321.scope"}
{"__REALTIME_TIMESTAMP":"` + us(ontem) + `","MESSAGE_ID":"` + idOOM + `","USER_UNIT":"app.slice"}
{"__REALTIME_TIMESTAMP":"` + us(ontem) + `","MESSAGE_ID":"` + idOOMD + `","USER_UNIT":"app-gnome-google\\x2dchrome-5000.scope"}
lixo`,
	}
	boot := strings.Repeat("a", 32)
	raiz := sistema(t, recebeSystemd, map[string]string{
		"/var/lib/systemd/coredump/core.firefox.1000." + boot + ".901." + us(ontem.Add(time.Hour)) + ".zst":   "",
		`/var/lib/systemd/coredump/core.gnome\x2dshell.1000.` + boot + ".950." + us(ontem) + ".lz4":           "",
		"/var/lib/systemd/coredump/core.antigo.1000." + boot + ".951." + us(agoraQueda.Add(-10*24*time.Hour)): "",
		"/var/lib/systemd/coredump/core.da-outra.1002." + boot + ".952." + us(ontem) + ".zst":                 "",
		"/var/lib/systemd/coredump/outro-arquivo":                                                             "",
	})
	r := crashReader{run: j, jctl: "/usr/bin/journalctl", root: raiz, now: agoraQueda}
	l, err := r.read(t.Context())
	quer := []string{"arquivos   1", "disco sda  1", "memoria firefox  1", "memoria google-chrome  1", "programa da-outra  1", "programa firefox 146.0-1.fc43 2", "programa gnome-shell  1", "programa outra-pessoa  1", "temperatura   1", "video   1"}
	if g := resumo(l); err != nil || !slices.Equal(g, quer) {
		t.Errorf("o agente: %v\n%q", err, g)
	}
	for _, p := range j.pediu {
		if strings.Contains(p, "COREDUMP") && (strings.Contains(p, "CMDLINE") || strings.Contains(p, "ENVIRON")) {
			t.Errorf("os argumentos e o ambiente do programa podem ter senha: %s", p)
		}
	}
	// A pessoa: só o que é dela. O journal que ela não vê vem vazio, e os arquivos ainda contam.
	j.nucleo, r.uid = "", 1000
	l, err = r.read(t.Context())
	if g := resumo(l); err != nil || !slices.Equal(g, []string{"memoria firefox  1", "memoria google-chrome  1", "programa firefox 146.0-1.fc43 2", "programa gnome-shell  1"}) {
		t.Errorf("a pessoa: %v\n%q", err, g)
	}
}

func TestQuedasPeloApport(t *testing.T) {
	antes := time.Local
	time.Local = time.FixedZone("-03", -3*3600)
	t.Cleanup(func() { time.Local = antes })
	raiz := sistema(t, recebeApport, map[string]string{
		"/var/log/apport.log": "ERROR: apport (pid 3205) Wed Dec 23 10:11:49 2026: called for pid 3203, signal 11, core limit 0, dump mode 1\n" +
			"ERROR: apport (pid 3205) Wed Dec 23 10:11:49 2026: executable: /usr/lib/firefox/firefox (command line \"/usr/lib/firefox/firefox --senha=segredo\")\n" +
			"ERROR: apport (pid 3205) Wed Dec 23 10:11:49 2026: apport: report /var/crash/_usr_lib_firefox_firefox.1000.crash already exists and unseen, skipping to avoid disk usage DoS\n" +
			"INFO: apport (pid 2049) 2026-12-24 06:41:57,431: executable: /usr/lib/firefox/firefox (command line \"firefox\")\n" +
			"INFO: apport (pid 2050) 2026-12-24 06:42:57,431: script: /usr/bin/gnome-tweaks, interpreted by /usr/bin/python3.12 (command line \"python3 /usr/bin/gnome-tweaks\")\n" +
			"INFO: apport (pid 2051) 2026-12-01 06:42:57,431: executable: /usr/bin/antigo (command line \"antigo\")\n",
		"/var/crash/_usr_lib_firefox_firefox.1000.crash": "ProblemType: Crash\nArchitecture: amd64\nExecutablePath: /usr/lib/firefox/firefox\nPackage: firefox 146.0-1ubuntu1\nProcCmdline: firefox --senha=segredo\nCoreDump: base64\n H4sI",
		"/var/crash/_usr_bin_quebrado.1000.crash":        "ProblemType: Crash\n",
		"/var/crash/leia-me":                             "x",
	})
	velho, err := os.Create(filepath.Join(raiz, "/var/log/apport.log.2.gz")) // #nosec G304 -- pasta do teste
	if err != nil {
		t.Fatal(err)
	}
	z := gzip.NewWriter(velho)
	_, _ = z.Write([]byte("INFO: apport (pid 9) 2026-12-22 06:42:57,431: executable: /usr/lib/libreoffice/program/soffice.bin (command line \"x\")\n"))
	if err := errors.Join(z.Close(), velho.Close()); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("/etc/passwd", filepath.Join(raiz, "/var/crash/_atalho.1000.crash")); err != nil {
		t.Fatal(err)
	}
	r := crashReader{run: &journalFalso{}, jctl: "/usr/bin/journalctl", root: raiz, now: agoraQueda}
	l, err := r.read(t.Context())
	if g := resumo(l); err != nil || !slices.Equal(g, []string{"programa firefox 146.0-1ubuntu1 2", "programa gnome-tweaks  1", "programa soffice.bin  1"}) {
		t.Errorf("o agente: %v\n%q", err, g)
	}
	if i := slices.IndexFunc(l, func(c protocol.DiagCrash) bool { return c.Name == "firefox" }); i < 0 || !l[i].Last.Equal(time.Date(2026, 12, 24, 9, 41, 57, 0, time.UTC)) {
		t.Errorf("a hora é a daqui: %+v", l)
	}
	// A pessoa não lê o registro: ficam os arquivos dela.
	r.uid = os.Getuid()
	if r.uid == 0 {
		r.uid = 1000
		if err := os.Chown(filepath.Join(raiz, "/var/crash/_usr_lib_firefox_firefox.1000.crash"), 1000, -1); err != nil {
			t.Skip("sem como trocar o dono:", err)
		}
	}
	if l, err = r.read(t.Context()); err != nil || !slices.Equal(resumo(l), []string{"programa firefox 146.0-1ubuntu1 1"}) {
		t.Errorf("a pessoa: %v %+v", err, l)
	}
	r.uid = 1002
	if l, err = r.read(t.Context()); err != nil || len(l) != 0 {
		t.Errorf("outra pessoa não teve nenhuma: %v %+v", err, l)
	}
}

func TestQuedasSemNinguemQueAsReceba(t *testing.T) {
	s := agoraQueda.Add(-time.Hour).Unix()
	j := &journalFalso{avisos: fmt.Sprintf(`%[1]d.123456 pc kernel: usb 1-1: new high-speed USB device
%[1]d.123456 pc kernel: Isolated Web Co[4321]: segfault at 0 ip 000055 sp 00007f error 4 in libxul.so[7f+1000] likely on CPU 0
%[1]d.123456 pc kernel: traps: evince[99] general protection fault ip:55 sp:7f error:0 in libc.so.6[7f+1000]
%[1]d.123456 pc kernel: traps: chrome[98] trap int3 ip:55 sp:7f error:0 in chrome[55+1000]
%[1]d.123456 pc kernel: traps: evince[100] trap divide error ip:55 sp:7f error:0
%[1]d.123456 pc evince[7]: evince[100]: segfault at 0
`, s)}
	r := crashReader{run: j, jctl: "/usr/bin/journalctl", root: sistema(t, "core\n", map[string]string{}), now: agoraQueda}
	l, err := r.read(t.Context())
	if g := resumo(l); err != nil || !slices.Equal(g, []string{"programa Isolated Web Co  1", "programa chrome  1", "programa evince  2"}) {
		t.Errorf("%v %q", err, g)
	}
	// A pessoa não lê as linhas do núcleo: não se sabe, em vez de "nenhum programa fechou".
	r.uid = 1000
	if l, err := r.read(t.Context()); !errors.Is(err, errNotHere) {
		t.Errorf("%v %+v", err, l)
	}
	// A falta de memória ela vê, pelo gerenciador da própria sessão.
	j.quedas = `{"__REALTIME_TIMESTAMP":"` + us(agoraQueda.Add(-time.Hour)) + `","MESSAGE_ID":"` + idOOM + `","USER_UNIT":"snap.firefox.firefox-0b0ff2a5-9d6b-4d0f-8a5e-3c1d6a7e5b10.scope"}`
	if l, err := r.read(t.Context()); err != nil || !slices.Equal(resumo(l), []string{"memoria firefox  1"}) {
		t.Errorf("%v %+v", err, l)
	}
	if _, err := (crashReader{run: j, root: r.root, now: agoraQueda}).read(t.Context()); !errors.Is(err, errNotHere) {
		t.Errorf("sem journalctl: %v", err)
	}
}

func fim(quando time.Time, mensagens ...string) string {
	var b strings.Builder
	for i, m := range mensagens {
		pid := "1"
		if p, resto, ok := strings.Cut(m, "|"); ok {
			pid, m = p, resto
		}
		fmt.Fprintf(&b, "{\"__REALTIME_TIMESTAMP\":\"%s\",\"_PID\":%q,\"MESSAGE\":%q}\n", us(quando.Add(time.Duration(i-len(mensagens)+1)*time.Second)), pid, m)
	}
	return b.String()
}

func TestComputadorQueDesligouSemEncerrar(t *testing.T) {
	id := func(c string) string { return strings.Repeat(c, 32) }
	hora := func(h int) time.Time { return agoraQueda.Add(-time.Duration(h) * time.Hour) }
	j := &journalFalso{fins: map[string]string{
		id("1"): fim(hora(5), "1893|Stopped target basic.target - Basic System.", "1893|Reached target shutdown.target - Shutdown.", "Stopped user@1000.service - User Manager for UID 1000."), // a pessoa saiu, e depois faltou luz
		id("2"): fim(hora(10), "Stopped target multi-user.target - Multi-User System.", "Reached target shutdown.target - System Shutdown.", "Journal stopped"),
		id("3"): fim(hora(20), "Entering sleep state 'suspend'...", "PM: suspend entry (deep)"),
		id("4"): fim(hora(30), "gnome-shell travou"),
		id("5"): fim(hora(40), "System is rebooting.", "Stopping systemd-journal-flush.service - Flush Journal to Persistent Storage..."), // a /var separada: o fim não fica gravado
		id("6"): fim(hora(24*9), "muito antiga"),
		id("7"): fim(hora(1), "não devia ser lida"),
	}}
	raiz := sistema(t, recebeSystemd, map[string]string{"/var/crash/leia-me": ""})
	pstore := filepath.Join(raiz, "/var/lib/systemd/pstore/7302000000")
	if err := os.MkdirAll(pstore, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(pstore, hora(29), hora(29)); err != nil { // guardada na partida seguinte
		t.Fatal(err)
	}
	linha := func(n int, c string) string { return fmt.Sprintf("%3d %s Wed 2026-12-23 08:00:00 UTC", n, id(c)) }
	antiga := strings.Join([]string{linha(-6, "6"), linha(-5, "5"), linha(-4, "4"), linha(-3, "3"), linha(-2, "2"), linha(-1, "1"), linha(0, "0")}, "\n")
	nova := strings.Join([]string{"IDX BOOT ID FIRST ENTRY LAST ENTRY", linha(0, "0"), linha(-1, "1"), linha(-2, "2"), linha(-3, "3"), linha(-4, "4"), linha(-5, "5"), linha(-6, "6"), linha(-7, "7")}, "\n")
	for nome, partidas := range map[string]string{"da mais velha para a mais nova": antiga, "da mais nova para a mais velha": nova} {
		j.partidas, j.pediu = partidas, nil
		r := crashReader{run: j, jctl: "/usr/bin/journalctl", root: raiz, now: agoraQueda}
		l, err := r.read(t.Context())
		if g := resumo(l); err != nil || !slices.Equal(g, []string{"energia   2", "sistema   1"}) {
			t.Errorf("%s: %v %q", nome, err, g)
		}
		i := slices.IndexFunc(l, func(c protocol.DiagCrash) bool { return c.Kind == protocol.DiagCrashPower })
		if i < 0 || !l[i].Last.Equal(hora(5)) {
			t.Errorf("%s: a última: %+v", nome, l)
		}
		if slices.ContainsFunc(j.pediu, func(p string) bool { return strings.Contains(p, id("0")) || strings.Contains(p, id("7")) }) {
			t.Errorf("%s: leu a partida de agora, ou passou da semana: %q", nome, j.pediu)
		}
		r.uid = 1000 // a pessoa não vê o fim das partidas
		if l, _ := r.read(t.Context()); len(l) != 0 {
			t.Errorf("%s: a pessoa: %+v", nome, l)
		}
	}
	// Só a que dormiu e não acordou: diz isso.
	j.partidas = linha(-1, "3")
	l, _ := crashReader{run: j, jctl: "/usr/bin/journalctl", root: sistema(t, recebeSystemd, map[string]string{}), now: agoraQueda}.read(t.Context())
	if len(l) != 1 || !strings.Contains(l[0].Detail, "suspenso") {
		t.Errorf("%+v", l)
	}
}

func TestProgramaDaUnidade(t *testing.T) {
	for unidade, quer := range map[string]string{
		"app-gnome-firefox-4321.scope":                                    "firefox",
		`app-gnome-google\x2dchrome-4242.scope`:                           "google-chrome",
		"app-gnome-org.gnome.Nautilus-99.scope":                           "Nautilus",
		"app-flatpak-org.mozilla.firefox-1234.scope":                      "firefox",
		"app-org.kde.kate@6f2b.service":                                   "kate",
		`app-code-7.scope`:                                                "code",
		"snap.firefox.firefox-0b0ff2a5-9d6b-4d0f-8a5e-3c1d6a7e5b10.scope": "firefox",
		"snap.code.code.0b0ff2a5-9d6b-4d0f-8a5e-3c1d6a7e5b10.scope":       "code",
		"vte-spawn-0b0ff2a5-9d6b-4d0f-8a5e-3c1d6a7e5b10.scope":            "Terminal",
		"org.gnome.Shell@wayland.service":                                 "gnome-shell",
		"cups.service":                                                    "cups",
		"user@1000.service":                                               "",
		"session-2.scope":                                                 "",
		"/user.slice/user-1000.slice/user@1000.service/app.slice/x.scope": "x",
		"":           "",
		"app-.scope": "",
		"snap.":      "",
	} {
		if g := unitApp(unidade); g != quer {
			t.Errorf("%q: %q, e era para ser %q", unidade, g, quer)
		}
	}
}

// Este computador, seja qual for: não trava, não inventa.
func TestQuedasDeVerdade(t *testing.T) {
	r := crashReader{run: New("", nil, nil).Run, jctl: first("/usr/bin/journalctl", "/bin/journalctl"), uid: os.Getuid(), now: time.Now()}
	l, err := r.read(t.Context())
	t.Logf("%v %q", err, resumo(l))
	if err != nil && !errors.Is(err, errNotHere) {
		t.Error(err)
	}
}

func FuzzQuedasDoLinux(f *testing.F) {
	f.Add(`ERROR: apport (pid 1) Wed Dec 23 10:11:49 2026: executable: /a (command line "x")`)
	f.Add(`{"__REALTIME_TIMESTAMP":"1","MESSAGE":"PM: suspend entry"}`)
	f.Add(`app-gnome-x\x2d-1.scope`)
	f.Fuzz(func(_ *testing.T, s string) {
		parseApport(s, time.UTC)
		parseKernel(s)
		bootEnd(s)
		unitApp(s)
	})
}
