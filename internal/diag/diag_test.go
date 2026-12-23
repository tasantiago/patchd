package diag

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"runtime"
	"strings"
	"testing"
	"time"
	"unicode/utf16"

	"golang.org/x/net/dns/dnsmessage"

	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/wevt"
)

// A coleta de verdade no sistema em que o teste roda (no CI: Linux, Windows e macOS). Não exige
// nada da máquina além do mínimo; o retrato vai para o log do teste, para conferência.
func TestColetaDeVerdade(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) }))
	defer srv.Close()
	d := New(srv.URL, srv.Client(), nil).Collect(t.Context())
	raw, _ := json.MarshalIndent(d, "", " ")
	t.Logf("%s", raw)
	if d.Check() != nil || d.BootAt == nil || d.BootAt.After(d.CollectedAt) {
		t.Errorf("coleta sem data ou boot: %+v", d)
	}
	if d.Server == nil || !d.Server.OK || d.Server.SkewSeconds == nil || *d.Server.SkewSeconds > 5 || *d.Server.SkewSeconds < -5 {
		t.Errorf("servidor: %+v", d.Server)
	}
	if len(d.Processes) == 0 || d.Load == nil {
		t.Errorf("processos: %+v, carga %+v", d.Processes, d.Load)
	}
	if runtime.GOOS == "windows" {
		for _, b := range []string{protocol.DiagBlockNetwork, protocol.DiagBlockDomain, protocol.DiagBlockServices, protocol.DiagBlockEvents, protocol.DiagBlockCrashes} {
			if !d.Done[b] {
				t.Errorf("bloco %s não coletado: %v", b, d.Errors)
			}
		}
	}
}

// Um bloco preso ou com pânico não segura nem derruba os outros.
func TestBlocoPresoEBlocoComPanico(t *testing.T) {
	soltar := make(chan struct{})
	defer close(soltar)
	c := &Collector{Now: time.Now, timeout: 150 * time.Millisecond, list: []block{
		{"preso", func(context.Context, *Collector) (func(*protocol.Diagnosis), error) { <-soltar; return nil, nil }},
		{"panico", func(context.Context, *Collector) (func(*protocol.Diagnosis), error) { panic("x") }},
		{"sem", func(context.Context, *Collector) (func(*protocol.Diagnosis), error) { return nil, errNotHere }},
		{"bom", func(context.Context, *Collector) (func(*protocol.Diagnosis), error) {
			return func(d *protocol.Diagnosis) { d.Domain = &protocol.DiagDomain{Joined: true} }, nil
		}},
		{"meio", func(context.Context, *Collector) (func(*protocol.Diagnosis), error) {
			return func(d *protocol.Diagnosis) { d.Battery = &protocol.DiagBattery{Charge: 5} }, errors.New("parte falhou")
		}},
	}}
	d := c.Collect(t.Context())
	if d.Domain == nil || d.Battery == nil || !d.Done["bom"] || d.Done["preso"] || d.Done["sem"] || d.Done["meio"] {
		t.Errorf("blocos: %+v", d)
	}
	got := strings.Join(d.Errors, "|")
	if len(d.Errors) != 3 || !strings.Contains(got, "preso: prazo esgotado") || !strings.Contains(got, "panico: falha interna") || !strings.Contains(got, "meio: parte falhou") {
		t.Errorf("erros: %q", d.Errors)
	}
}

func TestServidorForaDoAr(t *testing.T) {
	srv := httptest.NewServer(http.NotFoundHandler())
	srv.Close()
	c := New(srv.URL, http.DefaultClient, func() bool { return true })
	set, err := serverBlock(t.Context(), c)
	if err != nil {
		t.Fatal(err)
	}
	var d protocol.Diagnosis
	set(&d)
	if d.Server.OK || d.Server.Error == "" || !d.Server.Relay {
		t.Errorf("%+v", d.Server)
	}
}

// O servidor que aceita a conexão e não responde não gasta o prazo da coleta: o achado chega, e a rede com ele.
func TestServidorMudo(t *testing.T) {
	solta := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { <-solta }))
	defer srv.Close()
	defer close(solta)
	c := New(srv.URL, srv.Client(), nil).Only(protocol.DiagBlockServer)
	c.serverWait = 50 * time.Millisecond
	t0 := time.Now()
	d := c.Collect(t.Context())
	if d.Server == nil || d.Server.OK || !strings.Contains(d.Server.Error, "não respondeu em") || time.Since(t0) > 5*time.Second {
		t.Errorf("%+v %v em %v", d.Server, d.Errors, time.Since(t0))
	}
}

func TestRelogioAdiantado(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {}))
	defer srv.Close()
	c := New(srv.URL, srv.Client(), nil)
	c.Now = func() time.Time { return time.Now().Add(10 * time.Minute) }
	set, err := serverBlock(t.Context(), c)
	if err != nil {
		t.Fatal(err)
	}
	var d protocol.Diagnosis
	set(&d)
	if s := d.Server.SkewSeconds; s == nil || *s < 595 || *s > 605 {
		t.Errorf("desvio: %+v", d.Server)
	}
}

// dnsFalso responde um A para qualquer nome, ou NXDOMAIN.
func dnsFalso(t *testing.T, existe bool) string {
	t.Helper()
	pc, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = pc.Close() })
	go func() {
		buf := make([]byte, 1500)
		for {
			n, from, err := pc.ReadFrom(buf)
			if err != nil {
				return
			}
			var m dnsmessage.Message
			if m.Unpack(buf[:n]) != nil || len(m.Questions) == 0 {
				continue
			}
			m.Response, m.Additionals = true, nil
			if !existe {
				m.RCode = dnsmessage.RCodeNameError
			} else if m.Questions[0].Type == dnsmessage.TypeA {
				m.Answers = []dnsmessage.Resource{{Header: dnsmessage.ResourceHeader{Name: m.Questions[0].Name, Class: dnsmessage.ClassINET, TTL: 1},
					Body: &dnsmessage.AResource{A: [4]byte{192, 0, 2, 10}}}}
			}
			if b, err := m.Pack(); err == nil {
				_, _ = pc.WriteTo(b, from)
			}
		}
	}()
	return pc.LocalAddr().String()
}

func TestSondaDoDNS(t *testing.T) {
	bom, semNome := dnsFalso(t, true), dnsFalso(t, false)
	mudo, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer mudo.Close()
	got := probeDNS(t.Context(), []string{bom, semNome, mudo.LocalAddr().String(), bom}, "patchd.exemplo.local")
	if len(got) != 3 {
		t.Fatalf("repetido deveria sair: %+v", got)
	}
	if !got[0].OK || got[0].Error != "" {
		t.Errorf("bom: %+v", got[0])
	}
	if got[1].OK || got[1].Error != "não conhece patchd.exemplo.local" {
		t.Errorf("sem o nome: %+v", got[1])
	}
	if got[2].OK || got[2].Error != "não respondeu" {
		t.Errorf("mudo: %+v", got[2])
	}
}

func TestNomeParaODNS(t *testing.T) {
	for _, c := range []struct{ url, dominio, quer string }{
		{"https://patchd.exemplo.local:8443", "", "patchd.exemplo.local"},
		{"https://192.0.2.5", "exemplo.local", "exemplo.local"},
		{"https://192.0.2.5", "", ""},
		{"https://patchd", "exemplo.local", "exemplo.local"},
	} {
		if got := lookupName(c.url, c.dominio); got != c.quer {
			t.Errorf("%s %s: %q", c.url, c.dominio, got)
		}
	}
}

func TestPing(t *testing.T) {
	for nome, c := range map[string]struct {
		texto string
		ok    bool
		ms    float64
	}{
		"Windows em português": {"Resposta de 192.0.2.1: bytes=32 tempo=3ms TTL=64", true, 3},
		"Windows abaixo de 1":  {"Reply from 192.0.2.1: bytes=32 time<1ms TTL=64", true, 1},
		"Windows inacessível":  {"Resposta de 192.0.2.9: Host de destino inacessível.", false, 0},
		"Linux":                {"64 bytes from 192.0.2.1: icmp_seq=1 ttl=64 time=0.412 ms", true, 0.412},
		"sem resposta":         {"Esgotado o tempo limite do pedido.", false, 0},
	} {
		if p := parsePing(c.texto); p.OK != c.ok || p.Millis != c.ms {
			t.Errorf("%s: %+v", nome, p)
		}
	}
}

func TestRotaEResolv(t *testing.T) {
	rota := "Iface\tDestination\tGateway \tFlags\tRefCnt\tUse\tMetric\tMask\n" +
		"wlan0\t00000000\t0102000A\t0003\t0\t0\t600\t00000000\n" +
		"eth0\t00000000\t010200C0\t0003\t0\t0\t100\t00000000\n" +
		"eth0\t000200C0\t00000000\t0001\t0\t0\t100\t00FFFFFF\n"
	if got, dev := parseProcRoute(rota); got != "192.0.2.1" || dev != "eth0" {
		t.Errorf("rota: %q", got)
	}
	if got, dev := parseProcRoute(""); got != "" || dev != "" {
		t.Errorf("sem rota: %q", got)
	}
	scutil := "DNS configuration\n\nresolver #1\n  search domain[0] : exemplo.local\n  nameserver[0] : 192.0.2.53\n  nameserver[1] : fe80::1%en0\n  if_index : 11 (en0)\n  flags    : Request A records\n  reach    : 0x00020002 (Reachable,Directly Reachable Address)\n\nresolver #2\n  domain   : local\n  options  : mdns\n  timeout  : 5\n\nDNS configuration (for scoped queries)\n\nresolver #1\n  nameserver[0] : 192.0.2.53\n  if_index : 11 (en0)\n\nresolver #2\n  nameserver[0] : 198.51.100.7\n  if_index : 19 (utun4)\n"
	if got := parseScutilDNS(scutil); strings.Join(got, " ") != "192.0.2.53 fe80::1 198.51.100.7" {
		t.Errorf("scutil --dns: %q", got)
	}
	if got := parseResolvConf("# x\nnameserver 192.0.2.53\nnameserver fe80::1%eth0\nsearch exemplo.local\nnameserver 192.0.2.53\n"); strings.Join(got, " ") != "192.0.2.53 fe80::1" {
		t.Errorf("resolv.conf: %q", got)
	}
}

func TestWiFi(t *testing.T) {
	pt := "\r\nHá 1 interface no sistema:\r\n\r\n    Nome                   : Wi-Fi\r\n    SSID                   : Rede Exemplo\r\n    BSSID                  : 02:00:00:00:00:01\r\n    Sinal                  : 42%\r\n"
	if w := parseNetshWlan(pt); w == nil || w.Signal != 42 || w.SSID != "Rede Exemplo" {
		t.Errorf("netsh: %+v", w)
	}
	if w := parseNetshWlan("O Serviço de Configuração Automática sem Fio (wlansvc) não está em execução."); w != nil {
		t.Errorf("sem Wi-Fi: %+v", w)
	}
	lin := "Inter-| sta-|   Quality        |\n face | tus | link level noise |\n wlan0: 0000   35.  -75.  -256        0\n"
	if w := parseWireless(lin); w == nil || w.Signal != 50 {
		t.Errorf("wireless: %+v", w)
	}
}

func TestProxyECanalSeguro(t *testing.T) {
	if p := parseNetshProxy("Configurações atuais de proxy WinHTTP:\r\n\r\n    Servidor(es) Proxy :  proxy.exemplo.local:3128\r\n    Lista de Bypass    :  <local>\r\n"); p != "proxy.exemplo.local:3128" {
		t.Errorf("proxy: %q", p)
	}
	if p := parseNetshProxy("Configurações atuais de proxy WinHTTP:\r\n\r\n    Acesso direto (sem servidor proxy).\r\n"); p != "" {
		t.Errorf("direto: %q", p)
	}
	if ok, _ := parseSecureChannel("Flags: 30 HAS_IP  HAS_TIMESERV \nTrusted DC Name \\\\dc1.exemplo.local\nTrusted DC Connection Status Status = 0 0x0 NERR_Success\n"); ok == nil || !*ok {
		t.Error("canal bom")
	}
	if ok, why := parseSecureChannel("Trusted DC Connection Status Status = 1311 0x51f ERROR_NO_LOGON_SERVERS"); ok == nil || *ok || why != "erro 1311" {
		t.Errorf("canal quebrado: %v %q", ok, why)
	}
	if ok, _ := parseSecureChannel(""); ok != nil {
		t.Error("sem saída: não se sabe")
	}
	if validDomain("a b") || validDomain("/x") || !validDomain("exemplo.local") {
		t.Error("nome de domínio")
	}
}

func TestLpstat(t *testing.T) {
	agora := time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC)
	txt := "scheduler is running\nsystem default destination: HP_Sala\nprinter HP_Sala disabled since Tue Dec 22 11:00:00 2026 -\n\tPaused\n" +
		"printer Epson is idle.  enabled since Tue Dec 22 09:00:00 2026\nHP_Sala-12            ana              1024   Tue Dec 22 11:15:00 2026\nHP_Sala-13            ana              1024   Tue Dec 22 11:30:00 2026\n"
	p := parseLpstat(txt, agora)
	if p.Running == nil || !*p.Running || p.Jobs != 2 || p.OldestMinutes != 45 || len(p.Printers) != 2 {
		t.Fatalf("%+v", p)
	}
	if a := p.Printers[0]; !a.Default || a.Jobs != 2 || a.Problem != "parada (desativada na fila): Paused" {
		t.Errorf("%+v", a)
	}
	if p.Printers[1].Problem != "" || p.Printers[1].Default {
		t.Errorf("%+v", p.Printers[1])
	}
	if p := parseLpstat("scheduler is not running\n", agora); p.Running == nil || *p.Running {
		t.Errorf("parado: %+v", p)
	}
}

func TestEstadoDoServico(t *testing.T) {
	if serviceState("Stopped") != "parado" || serviceState("Start Pending") != "iniciando" || serviceState("Unknown") != "Unknown" {
		t.Error("estado do serviço")
	}
}

func TestDataDoWMI(t *testing.T) {
	at, ok := wmiTime("20261222101530.000000-180")
	if !ok || !at.Equal(time.Date(2026, 12, 22, 13, 15, 30, 0, time.UTC)) {
		t.Errorf("%v %v", at, ok)
	}
	if _, ok := wmiTime("lixo"); ok {
		t.Error("lixo")
	}
}

func TestJournal(t *testing.T) {
	linhas := `{"__REALTIME_TIMESTAMP":"1798000000000000","PRIORITY":"3","SYSLOG_IDENTIFIER":"kernel","MESSAGE":"Out of memory: Killed process 4321 (firefox) total-vm:1kB"}
{"__REALTIME_TIMESTAMP":"1798000100000000","PRIORITY":"3","SYSLOG_IDENTIFIER":"sshd","MESSAGE":"error: kex 12"}
{"__REALTIME_TIMESTAMP":"1798000200000000","PRIORITY":"3","SYSLOG_IDENTIFIER":"sshd","MESSAGE":"error: kex 99"}
{"__REALTIME_TIMESTAMP":"1798000300000000","PRIORITY":"2","SYSLOG_IDENTIFIER":"systemd-coredump","MESSAGE":"Process 77 (gnome-shell) of user 1000 dumped core.\nStack trace"}
{"__REALTIME_TIMESTAMP":"1798000400000000","PRIORITY":"3","SYSLOG_IDENTIFIER":"kernel","MESSAGE":"blk_update_request: I/O error, dev sda, sector 5"}
{"__REALTIME_TIMESTAMP":"1798000500000000","PRIORITY":"3","SYSLOG_IDENTIFIER":"kernel","MESSAGE":[1,2,3]}
lixo`
	ev, cr := parseJournal(linhas)
	if len(ev) != 4 || ev[0].Level != protocol.DiagCritical || ev[1].Source != "sshd" || ev[1].Count != 2 || ev[1].Message != "error: kex 12" {
		t.Errorf("eventos: %+v", ev)
	}
	tipos := map[string]string{}
	for _, c := range cr {
		tipos[c.Kind] = c.Name
	}
	if tipos[protocol.DiagCrashOOM] != "firefox" || tipos[protocol.DiagCrashApp] != "gnome-shell" || tipos[protocol.DiagCrashDisk] != "sda" || len(cr) != 3 {
		t.Errorf("quedas: %+v", cr)
	}
}

func evento(prov string, id, nivel int, quando, msg, dados string) string {
	return `<Event xmlns='http://schemas.microsoft.com/win/2004/08/events/event'><System><Provider Name='` + prov + `'/><EventID Qualifiers='0'>` +
		itoa(id) + `</EventID><Level>` + itoa(nivel) + `</Level><TimeCreated SystemTime='` + quando + `'/></System><EventData>` + dados +
		`</EventData><RenderingInfo Culture='pt-BR'><Message>` + msg + `</Message></RenderingInfo></Event>`
}

func itoa(n int) string { b, _ := json.Marshal(n); return string(b) }

func utf16le(s string, bom bool) []byte {
	var out []byte
	if bom {
		out = []byte{0xff, 0xfe}
	}
	for _, u := range utf16.Encode([]rune(s)) {
		out = binary.LittleEndian.AppendUint16(out, u)
	}
	return out
}

func TestEventosDoWindows(t *testing.T) {
	txt := evento("Service Control Manager", 7031, 2, "2026-12-22T10:00:00.1234567Z", "O serviço Spooler terminou.", "") + "\r\n" +
		evento("Service Control Manager", 7031, 2, "2026-12-22T11:00:00.0000000Z", "O serviço Ação terminou de novo.", "") +
		evento("Microsoft-Windows-Kernel-Power", 41, 1, "2026-12-22T09:00:00.0000000Z", "", "<Data Name='BugcheckCode'>0</Data>") + "<Event><quebrado"
	for _, b := range [][]byte{[]byte(txt), utf16le(txt, true), utf16le(txt, false)} {
		list := wevt.Parse(wevt.Decode(b))
		if len(list) != 3 {
			t.Fatalf("%d eventos", len(list))
		}
		g := sortEvents(groupWin("System", list))
		if len(g) != 2 || g[0].ID != 41 || g[0].Level != protocol.DiagCritical || g[0].Message != "0" || g[1].Count != 2 || g[1].Message != "O serviço Ação terminou de novo." {
			t.Errorf("%+v", g)
		}
	}
}

func TestQuedasDoWindows(t *testing.T) {
	sis := wevt.Parse(
		evento("Microsoft-Windows-Kernel-Power", 41, 1, "2026-12-22T09:00:00Z", "", "<Data Name='BugcheckCode'>0</Data>") +
			evento("EventLog", 6008, 2, "2026-12-22T09:01:00Z", "", "<Data>08:59</Data>") + // o mesmo desligamento
			evento("EventLog", 6008, 2, "2026-12-20T09:01:00Z", "", "<Data>08:59</Data>") + // outro, sem 41
			evento("Microsoft-Windows-Kernel-Power", 41, 1, "2026-12-21T09:00:00Z", "", "<Data Name='BugcheckCode'>239</Data>") + // conta pela tela azul
			evento("Microsoft-Windows-WER-SystemErrorReporting", 1001, 2, "2026-12-21T09:02:00Z", "", "<Data Name='param1'>0x000000ef (0xffff, 0x0)</Data>") +
			evento("disk", 7, 2, "2026-12-21T10:00:00Z", "bloco defeituoso", "") +
			evento("Outro", 7, 2, "2026-12-21T10:00:00Z", "", "") +
			evento("Microsoft-Windows-Ntfs", 98, 4, "2026-12-21T10:00:00Z", "volume íntegro", "") +
			evento("Display", 4101, 3, "2026-12-21T11:00:00Z", "", ""))
	apps := wevt.Parse(evento("Application Error", 1000, 2, "2026-12-22T08:00:00Z", "", "<Data Name='AppName'>winword.exe</Data><Data>16</Data>") +
		evento("Application Error", 1000, 2, "2026-12-22T08:30:00Z", "", "<Data>winword.exe</Data><Data>16</Data>") +
		evento("Application Hang", 1002, 2, "2026-12-22T08:40:00Z", "", "<Data>excel.exe</Data>") +
		evento("Outra Origem", 1000, 2, "2026-12-22T08:40:00Z", "", "<Data>x</Data>"))
	got := map[string]int{}
	for _, c := range winCrashes(sis, apps) {
		got[c.Kind+":"+c.Name] = c.Count
	}
	quer := map[string]int{"energia:": 2, "sistema:0x000000EF": 1, "disco:": 1, "video:": 1, "programa:winword.exe": 2, "travou:excel.exe": 1}
	if len(got) != len(quer) {
		t.Errorf("quedas: %v", got)
	}
	for k, n := range quer {
		if got[k] != n {
			t.Errorf("%s: %d, esperado %d (%v)", k, got[k], n, got)
		}
	}
}

func TestQuedasDoMac(t *testing.T) {
	for arq, quer := range map[string]string{
		"Safari-2026-12-20-101010.ips":                     "programa:Safari",
		"Google Chrome Helper_2026-12-20-101010_Mac.crash": "programa:Google Chrome Helper",
		"Kernel_2026-12-20-101010.panic":                   "sistema:",
		"panic-full-2026-12-20-101010.0002.ips":            "sistema:",
		"JetsamEvent-2026-12-20-101010.ips":                "memoria:",
		"Finder_2026-12-20-101010_Mac.hang":                "travou:Finder",
		"analytics.log":                                    "",
	} {
		kind, name, _, ok := macCrash(arq, time.UTC)
		got := kind + ":" + name
		if !ok {
			got = ""
		}
		if got != quer {
			t.Errorf("%s: %q, esperado %q", arq, got, quer)
		}
	}
}

func TestDiscosEBateria(t *testing.T) {
	d, ok := parseSmart([]byte(`{"model_name":"Disco Exemplo","device":{"protocol":"NVMe"},"smart_status":{"passed":false},"temperature":{"current":44},"nvme_smart_health_information_log":{"percentage_used":93}}`))
	if !ok || d.Kind != "NVMe" || d.Failing == nil || !*d.Failing || *d.TempC != 44 || *d.Wear != 93 {
		t.Errorf("smart: %+v", d)
	}
	if _, ok := parseSmart([]byte(`{"smartctl":{"exit_status":2}}`)); ok {
		t.Error("sem modelo não é disco")
	}
	m, ok := parseDiskutil("<dict><key>MediaName</key>\n<string>APPLE SSD</string><key>SMARTStatus</key><string>Verified</string><key>SolidState</key>\n<true/></dict>")
	if !ok || m.Kind != "SSD" || m.Failing == nil || *m.Failing {
		t.Errorf("diskutil: %+v", m)
	}
	b := parseIoregBattery("+-o AppleSmartBattery\n  {\n    \"CycleCount\" = 812\n    \"DesignCapacity\" = 5000\n    \"AppleRawMaxCapacity\" = 3500\n    \"MaxCapacity\" = 100\n    \"CurrentCapacity\" = 80\n  }")
	if b == nil || b.Health != 70 || b.Cycles != 812 || b.Charge != 80 {
		t.Errorf("ioreg: %+v", b)
	}
	if parseIoregBattery("") != nil {
		t.Error("Mac sem bateria")
	}
}

func TestMaioresProcessos(t *testing.T) {
	antes := []proc{{name: "a", pid: 1, cpu: time.Second, mem: 10}, {name: "b", pid: 2, cpu: 5 * time.Second, mem: 900}}
	depois := []proc{{name: "a", pid: 1, cpu: 2 * time.Second, mem: 10}, {name: "b", pid: 2, cpu: 5 * time.Second, mem: 900}, {name: "novo", pid: 3, cpu: 500 * time.Millisecond, mem: 5}}
	got := top(antes, depois, time.Second, 2)
	if len(got) != 3 || got[0].Name != "a" || got[0].CPU != 50 || got[1].Name != "novo" || got[1].CPU != 25 || got[2].Name != "b" || got[2].CPU != 0 {
		t.Errorf("%+v", got)
	}
	// O PID reaproveitado por outro programa não herda a conta do anterior.
	got = top([]proc{{name: "velho", pid: 9, cpu: time.Hour}}, []proc{{name: "novo", pid: 9, cpu: 100 * time.Millisecond, mem: 1}}, time.Second, 1)
	if len(got) != 1 || got[0].CPU != 10 {
		t.Errorf("PID reaproveitado: %+v", got)
	}
	// O trabalhador do núcleo que mudou de nome no meio é o mesmo: não ganha de uma vez o que gastou desde o início.
	got = top([]proc{{name: "kworker/u16:2-events", pid: 9, cpu: time.Hour, born: 7}}, []proc{{name: "kworker/u16:2-writeback", pid: 9, cpu: time.Hour + 100*time.Millisecond, born: 7, mem: 1}}, time.Second, 1)
	if len(got) != 1 || got[0].CPU != 10 {
		t.Errorf("mudou de nome: %+v", got)
	}
	got = top([]proc{{name: "a", pid: 9, cpu: time.Hour, born: 7}}, []proc{{name: "a", pid: 9, cpu: 200 * time.Millisecond, born: 8, mem: 1}}, time.Second, 1)
	if len(got) != 1 || got[0].CPU != 20 {
		t.Errorf("outro com o mesmo nome e o mesmo PID: %+v", got)
	}
}

// O navegador inteiro conta como um programa só.
func TestProgramasInteiros(t *testing.T) {
	antes := []proc{{name: "chrome.exe", pid: 1, cpu: time.Second}, {name: "Chrome.exe", pid: 2, cpu: time.Second}}
	depois := []proc{{name: "chrome.exe", pid: 1, cpu: 2 * time.Second, mem: 900 << 20, own: 400 << 20}, {name: "Chrome.exe", pid: 2, cpu: 1500 * time.Millisecond, mem: 800 << 20, own: 100 << 20},
		{name: "excel.exe", pid: 3, mem: 300 << 20, mine: true}, {name: "Google Chrome Helper (Renderer)", pid: 4, mem: 2 << 20, pct: 10}, {name: "Google Chrome", pid: 5, mem: 3 << 20, pct: 5}, {name: "nada", pid: 6, mem: 1000}}
	l := byProgram(antes, depois, time.Second, 2)
	if len(l) != 3 || l[0] != (Program{"chrome.exe", 75, 500 << 20, 2, false}) || l[1] != (Program{"excel.exe", 0, 300 << 20, 1, true}) || l[2].Count != 2 || l[2].CPU != 15 || l[2].Memory != 5<<20 {
		t.Errorf("%+v", l)
	}
	if v := parseStatm("1000 250 50 1 0 20 0", 4096); v != 200*4096 {
		t.Errorf("statm: %d", v)
	}
	for _, ruim := range []string{"", "1 2", "1 x 2", "1 2 3"} {
		if v := parseStatm(ruim, 4096); v != 0 {
			t.Errorf("%q: %d", ruim, v)
		}
	}
}

// Neste computador, seja ele qual for: a leitura vem, e nenhum programa passa da máquina inteira.
func TestProgramasDeVerdade(t *testing.T) {
	l, err := Programs(t.Context())
	if err != nil || len(l) == 0 {
		t.Fatal(err, l)
	}
	for _, p := range l[:min(len(l), 5)] {
		t.Logf("%s: %d processo(s), %.1f%%, %d MB", p.Name, p.Count, p.CPU, p.Memory>>20)
	}
	mine := 0
	for _, p := range l {
		if p.Name == "" || p.Count < 1 || p.CPU < 0 || p.CPU > 100 {
			t.Errorf("%+v", p)
		}
		if p.Mine {
			mine++
		}
	}
	t.Logf("%d programas, %d da pessoa", len(l), mine)
}

func TestProcStatEPS(t *testing.T) {
	linha := "42 (nome (com) espaço) S 1 42 42 0 -1 0 0 0 0 0 150 50 0 0 20 0 1 0 100 1000 25 0 0"
	p, ok := parseStat(linha, 4096)
	if !ok || p.name != "nome (com) espaço" || p.cpu != 2*time.Second || p.mem != 25*4096 || p.born != 100 {
		t.Errorf("%+v %v", p, ok)
	}
	if _, ok := parseStat("lixo", 1); ok {
		t.Error("lixo")
	}
	l := parsePS("  1     0   0.0  1024 launchd\n 200   501 160.0 2048 Google Chrome Helper\nlixo\n1 2 3 4\n", 8, 501)
	if len(l) != 2 || l[0].mine || !l[1].mine || l[1].name != "Google Chrome Helper" || l[1].pct != 20 || l[1].mem != 2048*1024 {
		t.Errorf("%+v", l)
	}
}

func TestUnidadesEmFalha(t *testing.T) {
	l := parseFailedUnits("cups.service loaded failed failed CUPS Scheduler\n● smb.service loaded failed failed Samba\n")
	if len(l) != 2 || l[0].Name != "cups.service" || l[0].Label != "CUPS Scheduler" || l[1].Name != "smb.service" {
		t.Errorf("%+v", l)
	}
}

func TestImpressoraVirtualEProblema(t *testing.T) {
	if !VirtualPrinter("Microsoft Print to PDF") || VirtualPrinter("HP Sala 3") {
		t.Error("virtual")
	}
	if printerProblem(8, 3, false) != "papel atolado" || printerProblem(0, 7, false) == "" || printerProblem(2, 3, true) == "" || printerProblem(2, 3, false) != "" {
		t.Error("problema")
	}
}

func TestCorteDoDiagnostico(t *testing.T) {
	d := protocol.Diagnosis{CollectedAt: time.Now(), Load: &protocol.DiagLoad{CPU: 900, Memory: -3}}
	for range 100 {
		d.Events = append(d.Events, protocol.DiagEvent{Source: strings.Repeat("ç", 400), Message: "a\x00\nb", Level: "x"})
		d.Services = append(d.Services, protocol.DiagService{Name: "s"})
		d.Errors = append(d.Errors, "e")
	}
	c := d.Clip()
	if len(c.Events) != protocol.MaxDiagEvents || len(c.Services) != protocol.MaxDiagServices || len(c.Errors) != protocol.MaxDiagErrors {
		t.Errorf("listas: %d %d %d", len(c.Events), len(c.Services), len(c.Errors))
	}
	if e := c.Events[0]; len(e.Source) > 160 || e.Message != "a b" || e.Level != protocol.DiagError || e.Count != 1 {
		t.Errorf("%+v", e)
	}
	if c.Load.CPU != 100 || c.Load.Memory != 0 {
		t.Errorf("%+v", c.Load)
	}
	if len(d.Events) != 100 || d.Events[0].Level != "x" {
		t.Error("o Clip não pode mexer no original")
	}
}

func FuzzParsers(f *testing.F) {
	f.Add("scheduler is running\nprinter a disabled since x -\n")
	f.Add("<Event><System/></Event>")
	f.Add(`{"MESSAGE":"x","__REALTIME_TIMESTAMP":"1"}`)
	f.Fuzz(func(_ *testing.T, s string) {
		parsePing(s)
		parseResolvConf(s)
		_, _ = parseProcRoute(s)
		linuxDrops(s)
		macLink(s)
		parseWireless(s)
		parseNetshWlan(s)
		parseNetshProxy(s)
		parseSecureChannel(s)
		parseLpstat(s, time.Unix(0, 0))
		parseJournal(s)
		winCrashes(wevt.Parse(wevt.Decode([]byte(s))), wevt.Parse(s))
		parseSmart([]byte(s))
		parseIoregBattery(s)
		parseStat(s, 4096)
		macCrash(s, time.UTC)
		wmiTime(s)
	})
}
