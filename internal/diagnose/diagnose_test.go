package diagnose

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/protocol"
)

var agora = time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC)

func p[T any](v T) *T { return &v }

func retrato(f func(*protocol.Diagnosis)) protocol.Diagnosis {
	d := protocol.Diagnosis{CollectedAt: agora, BootAt: p(agora.Add(-5 * time.Hour)), Done: map[string]bool{}}
	if f != nil {
		f(&d)
	}
	return d
}

// O que trava um Linux e a pessoa não vê.
func TestCasosDoLinux(t *testing.T) {
	lin := Context{Now: agora, OS: "linux"}
	for nome, c := range map[string]struct {
		l                  protocol.DiagLinux
		titulo, nivel, fix string
	}{
		"em ordem":             {protocol.DiagLinux{Packages: "apt"}, "Gerenciador de pacotes em ordem", LevelOK, ""},
		"pela metade":          {protocol.DiagLinux{Packages: "apt", Broken: []string{"cups", "cups-daemon"}}, "2 pacotes ficaram pela metade", LevelError, FixPackages},
		"dependência":          {protocol.DiagLinux{Packages: "dnf", Missing: []string{"exemplo: falta libfoo"}}, "Falta uma dependência", LevelError, FixPackages},
		"banco estragado":      {protocol.DiagLinux{Packages: "apt", Problem: "parsing file"}, "O gerenciador de pacotes não funciona", LevelError, FixPackages},
		"instalando":           {protocol.DiagLinux{Packages: "apt", Busy: "apt-get (processo 9)", BusyMinutes: 3}, "Uma instalação está em andamento", LevelInfo, ""},
		"preso":                {protocol.DiagLinux{Packages: "apt", Busy: "apt-get (processo 9)", BusyMinutes: 300}, "O gerenciador de pacotes está preso há 5 h", LevelWarn, FixPackages},
		"boot cheio":           {protocol.DiagLinux{Packages: "apt", BootTight: true, BootFreeMB: 40, BootTotalMB: 512, OldKernels: 2}, "O /boot está quase cheio", LevelWarn, FixPackages},
		"boot sem o que tirar": {protocol.DiagLinux{Packages: "apt", BootTight: true, BootFreeMB: 40, BootTotalMB: 512}, "O /boot está quase cheio", LevelWarn, ""},
		"só leitura":           {protocol.DiagLinux{ReadOnly: []string{"/"}}, "O disco passou para só leitura em /", LevelError, ""},
		"sem inodes":           {protocol.DiagLinux{Packages: "apt", NoInodes: []string{"/var"}}, "Não cabe mais nenhum arquivo em /var", LevelError, ""},
	} {
		list := Judge(retrato(func(d *protocol.Diagnosis) { d.Linux = &c.l }), lin)
		i := slices.IndexFunc(list, func(f Finding) bool { return strings.HasPrefix(f.Title, c.titulo) })
		if i < 0 || list[i].Level != c.nivel || list[i].Fix != c.fix || c.nivel != LevelOK && c.nivel != LevelInfo && list[i].Do == "" {
			t.Errorf("%s: %+v", nome, list)
		}
	}
	// O login do domínio parado, e a conta local travada: cada um com a correção dele.
	list := Judge(retrato(func(d *protocol.Diagnosis) {
		d.Services = []protocol.DiagService{{Name: "sssd.service", Label: "System Security Services Daemon", State: "failed"}}
		d.Accounts = []protocol.DiagAccount{{Account: "ana", Local: true, Locked: true}, {Account: `EXEMPLO\rui.lima`, Locked: true}}
	}), lin)
	fix := map[string]string{}
	for _, f := range list {
		fix[f.Title] = f.Fix
	}
	if fix["O login do domínio está parado"] != FixDomain || fix["A conta ana está bloqueada"] != FixUnlock || fix[`A conta EXEMPLO\rui.lima está bloqueada`] != "" || len(fix) < 3 {
		t.Errorf("domínio e conta: %+v", list)
	}
	// openSUSE, Arch: sem apt nem dnf, nada se diz do gerenciador.
	if list := Judge(retrato(func(d *protocol.Diagnosis) { d.Linux = &protocol.DiagLinux{} }), lin); slices.ContainsFunc(list, func(f Finding) bool { return f.Area == "Programas" }) {
		t.Errorf("sem gerenciador conhecido: %+v", list)
	}
}

// Cada caso clássico do atendimento: o achado esperado, o nível e a correção rápida.
func TestCasosDoAtendimento(t *testing.T) {
	win := Context{Now: agora, OS: "windows"}
	for nome, c := range map[string]struct {
		d                  protocol.Diagnosis
		ctx                Context
		titulo, nivel, fix string
	}{
		"relógio atrasado além do Kerberos": {retrato(func(d *protocol.Diagnosis) { d.Server = &protocol.DiagServer{OK: true, SkewSeconds: p(int64(-900))} }), win, "Relógio atrasado 15 min", LevelError, FixClock},
		"relógio um pouco fora":             {retrato(func(d *protocol.Diagnosis) { d.Server = &protocol.DiagServer{OK: true, SkewSeconds: p(int64(90))} }), win, "Relógio adiantado 1 min", LevelWarn, FixClock},
		"nenhum DNS": {retrato(func(d *protocol.Diagnosis) {
			d.Network = &protocol.DiagNetwork{Gateway: "192.0.2.1", DNS: []protocol.DiagDNS{{Addr: "192.0.2.53", Error: "não respondeu"}}}
		}), win, "Nenhum DNS da máquina responde", LevelError, FixDNS},
		"DNS de fora na lista": {retrato(func(d *protocol.Diagnosis) {
			d.Network = &protocol.DiagNetwork{Gateway: "192.0.2.1", DNS: []protocol.DiagDNS{{Addr: "192.0.2.53", OK: true}, {Addr: "203.0.113.8", Error: "não conhece x"}}}
		}), win, "Um dos DNS não conhece os nomes internos", LevelWarn, ""},
		"confiança perdida": {retrato(func(d *protocol.Diagnosis) {
			d.Domain = &protocol.DiagDomain{Joined: true, Name: "exemplo.local", SecureChannel: p(false), Detail: "erro 1787"}
		}), win, "perdeu a relação de confiança", LevelError, ""},
		"disco cheio": {retrato(nil), Context{Now: agora, OS: "windows", Disks: []protocol.Disk{{Mount: "C:", TotalBytes: 256 << 30, FreeBytes: 2 << 30}}}, "Disco cheio em C:", LevelError, ""},
		"disco com defeito": {retrato(func(d *protocol.Diagnosis) {
			d.DiskHealth = []protocol.DiagDisk{{Model: "X", Kind: "HDD", Failing: p(true)}}
		}), win, "Disco com defeito", LevelError, ""},
		"tela azul": {retrato(func(d *protocol.Diagnosis) {
			d.Crashes = []protocol.DiagCrash{{Kind: protocol.DiagCrashSystem, Name: "0x0000001A", Count: 2, Last: agora.Add(-time.Hour)}}
		}), win, "Tela azul 0x0000001A (memória)", LevelError, ""},
		"programa que cai sempre": {retrato(func(d *protocol.Diagnosis) {
			d.Crashes = []protocol.DiagCrash{{Kind: protocol.DiagCrashApp, Name: "winword.exe", Count: 4, Last: agora}}
		}), win, "winword.exe fechou sozinho", LevelWarn, ""},
		"impressão parada": {retrato(func(d *protocol.Diagnosis) {
			d.Printing = &protocol.DiagPrinting{Running: p(false)}
			d.Done[protocol.DiagBlockPrinting] = true
		}), win, "O serviço de impressão está parado", LevelError, FixPrint},
		"fila presa": {retrato(func(d *protocol.Diagnosis) {
			d.Printing = &protocol.DiagPrinting{Running: p(true), Jobs: 3, OldestMinutes: 95}
		}), win, "Fila presa: 3 trabalhos", LevelError, FixPrint},
		"serviço importante parado": {retrato(func(d *protocol.Diagnosis) {
			d.Services = []protocol.DiagService{{Name: "Dnscache", Label: "Cliente DNS", State: "parado", ExitCode: 0}}
		}), win, "Parado: Cliente DNS", LevelError, FixService},
		"serviço qualquer em falha": {retrato(func(d *protocol.Diagnosis) {
			d.Services = []protocol.DiagService{{Name: "Xpto", State: "parado", ExitCode: 1067}}
		}), win, "1 serviço automático falhou", LevelWarn, ""},
		"faltou memória no Linux": {retrato(func(d *protocol.Diagnosis) {
			d.Crashes = []protocol.DiagCrash{{Kind: protocol.DiagCrashOOM, Name: "firefox", Count: 1, Last: agora}}
		}), Context{Now: agora, OS: "linux"}, "o sistema fechou o firefox", LevelError, ""},
		"muito tempo ligada": {retrato(func(d *protocol.Diagnosis) { d.BootAt = p(agora.Add(-30 * 24 * time.Hour)) }), win, "Ligada há 30 dias sem reiniciar", LevelWarn, ""},
		"reinício pendente":  {retrato(nil), Context{Now: agora, RebootPending: true}, "Reinício pendente", LevelWarn, ""},
		"bateria gasta":      {retrato(func(d *protocol.Diagnosis) { d.Battery = &protocol.DiagBattery{Health: 30, Cycles: 900} }), win, "Bateria gasta", LevelWarn, ""},
		"Wi-Fi fraco": {retrato(func(d *protocol.Diagnosis) {
			d.Network = &protocol.DiagNetwork{Gateway: "192.0.2.1", WiFi: &protocol.DiagWiFi{SSID: "Rede", Signal: 20}}
		}), win, "Wi-Fi fraco: 20%", LevelWarn, ""},
		"a rede cai": {retrato(func(d *protocol.Diagnosis) {
			d.Network = &protocol.DiagNetwork{Gateway: "192.0.2.1", LinkMbps: 1000, Drops: &protocol.DiagDrops{Count: 4, List: []protocol.DiagDrop{{At: agora, Seconds: 40, Name: "Rede"}, {At: agora.Add(-time.Hour), Seconds: 300}}}}
		}), win, "A rede caiu e voltou 4 vezes em 7 dias", LevelWarn, ""},
		"cabo a 10 Mbps": {retrato(func(d *protocol.Diagnosis) {
			d.Network = &protocol.DiagNetwork{Gateway: "192.0.2.1", LinkMbps: 10}
		}), win, "Cabo a 10 Mbps", LevelWarn, ""},
	} {
		t.Run(nome, func(t *testing.T) {
			list := Judge(c.d, c.ctx)
			if len(list) == 0 || !strings.Contains(list[0].Title, c.titulo) || list[0].Level != c.nivel || list[0].Fix != c.fix {
				t.Errorf("%+v", list)
			}
			if c.nivel != LevelOK && list[0].Do == "" {
				t.Error("sem dizer o que fazer")
			}
		})
	}
}

// O que é normal não vira problema: serviços por gatilho, inicialização por demanda, o DNS que
// não deu para testar, a impressora virtual e a máquina de servidor ligada há meses no Linux.
func TestOQueENormalNaoAlarma(t *testing.T) {
	d := retrato(func(d *protocol.Diagnosis) {
		d.BootAt = p(agora.Add(-200 * 24 * time.Hour))
		d.Services = []protocol.DiagService{{Name: "edgeupdate", State: "parado"}, {Name: "sppsvc", State: "parado", ExitCode: 1077}, {Name: "W32Time", State: "parado", ExitCode: 1077}}
		d.Network = &protocol.DiagNetwork{Gateway: "192.0.2.1", Ping: &protocol.DiagPing{}, DNS: []protocol.DiagDNS{{Addr: "192.0.2.53", OK: true, Error: "não testado"}}}
		d.Printing = &protocol.DiagPrinting{Running: p(true)}
		d.Server = &protocol.DiagServer{OK: true, Millis: 20, SkewSeconds: p(int64(1))}
		d.Load = &protocol.DiagLoad{CPU: 10, Memory: 40}
		d.Done[protocol.DiagBlockServices] = true
	})
	for _, so := range []string{"windows", "linux"} {
		if so == "windows" {
			d.BootAt = p(agora.Add(-time.Hour))
		}
		dd := d
		if so == "linux" {
			dd.BootAt, dd.Services = p(agora.Add(-200*24*time.Hour)), nil
		}
		for _, f := range Judge(dd, Context{Now: agora, OS: so}) {
			if f.Level == LevelError || f.Level == LevelWarn {
				t.Errorf("%s: %+v", so, f)
			}
		}
	}
	if s, l := Summary(Judge(d, Context{Now: agora, OS: "windows"})); l != LevelOK || !strings.Contains(s, "nada de errado") {
		t.Errorf("resumo: %q %s", s, l)
	}
}

// O que o próprio sistema acha da internet é uma pista, e não um defeito: o firewall costuma barrar só o teste dele.
func TestOQueOSistemaAchaDaInternet(t *testing.T) {
	for internet, quer := range map[string]string{protocol.DiagInternetPortal: "A rede pede uma confirmação", protocol.DiagInternetNone: "O próprio sistema não acha a saída", protocol.DiagInternetOK: "O sistema acha a saída", "": ""} {
		var got []Finding
		for _, f := range Judge(retrato(func(d *protocol.Diagnosis) {
			d.Network = &protocol.DiagNetwork{Gateway: "192.0.2.1", Internet: internet}
		}), Context{Now: agora, OS: "windows"}) {
			if strings.Contains(f.Title, "internet") {
				got = append(got, f)
			}
		}
		if len(got) != min(len(quer), 1) || quer != "" && (!strings.HasPrefix(got[0].Title, quer) || got[0].Level == LevelWarn || got[0].Level == LevelError || (got[0].Do == "") != (internet == protocol.DiagInternetOK)) {
			t.Errorf("%q: %+v", internet, got)
		}
	}
}

func TestCaboEQuedas(t *testing.T) {
	ver := func(mbps int, d *protocol.DiagDrops) string {
		var out []string
		for _, f := range Judge(retrato(func(x *protocol.Diagnosis) {
			x.Network = &protocol.DiagNetwork{Gateway: "192.0.2.1", LinkMbps: mbps, Drops: d}
		}), Context{Now: agora, OS: "windows"}) {
			if strings.HasPrefix(f.Title, "Cabo") || strings.HasPrefix(f.Title, "A rede") {
				out = append(out, f.Level+": "+f.Title+" ["+f.Detail+"]")
			}
		}
		return strings.Join(out, "\n")
	}
	muitas := &protocol.DiagDrops{Count: 9}
	for i := range 9 {
		muitas.List = append(muitas.List, protocol.DiagDrop{At: agora.Add(-time.Duration(i) * time.Hour), Seconds: 119 + i})
	}
	for _, c := range []struct {
		mbps int
		d    *protocol.DiagDrops
		quer string
	}{
		{0, nil, ""},
		{1000, &protocol.DiagDrops{}, "ok: Cabo a 1 Gbps []\nok: A rede não caiu em 7 dias []"},
		{2500, nil, "ok: Cabo a 2,5 Gbps []"},
		{100, &protocol.DiagDrops{Count: 1, List: []protocol.DiagDrop{{At: agora, Seconds: 5, Name: "Wi-Fi"}}}, "info: Cabo a 100 Mbps [o normal de hoje é 1.000 Mbps]\ninfo: A rede caiu e voltou 1 vez em 7 dias [" + agora.Format("02/01 15:04") + " (5 s, Wi-Fi)]"},
	} {
		if g := ver(c.mbps, c.d); g != c.quer {
			t.Errorf("tem %q\nquero %q", g, c.quer)
		}
	}
	if g := ver(0, muitas); !strings.Contains(g, "9 vezes") || !strings.Contains(g, "(119 s); ") || !strings.Contains(g, "(2 min); ") || !strings.HasSuffix(g, "; e mais 3]") {
		t.Error(g)
	}
}

func TestOrdemEResumo(t *testing.T) {
	l := Judge(retrato(func(d *protocol.Diagnosis) {
		d.Battery = &protocol.DiagBattery{Health: 30}
		d.DiskHealth = []protocol.DiagDisk{{Model: "X", Failing: p(true)}}
	}), Context{Now: agora, OS: "windows", RebootPending: true})
	if l[0].Level != LevelError || l[1].Level != LevelWarn || l[len(l)-1].Level == LevelError {
		t.Errorf("ordem: %+v", l)
	}
	if s, lv := Summary(l); s != "1 problema e 2 pontos de atenção" || lv != LevelError {
		t.Errorf("%q %s", s, lv)
	}
	// Retrato vazio: não quebra.
	Judge(protocol.Diagnosis{}, Context{})
}

// Num volume pequeno, "0 GB livres" não diz nada.
func TestEspacoLivreEmVolumePequeno(t *testing.T) {
	c := Context{Now: agora, OS: "linux", Disks: []protocol.Disk{{Mount: "/boot", TotalBytes: 1 << 30, FreeBytes: 60 << 20}}}
	for _, f := range Judge(retrato(nil), c) {
		if strings.HasSuffix(f.Title, "/boot") {
			if f.Detail != "6% livre (60 MB)" {
				t.Errorf("%q", f.Detail)
			}
			return
		}
	}
	t.Error("faltou o achado")
}

// achados junta "nível título · detalhe" dos achados de uma área.
func achados(d protocol.Diagnosis, area string) []string {
	var out []string
	for _, f := range Judge(d, Context{Now: agora, OS: "windows"}) {
		if f.Area == area {
			s := f.Level + " " + f.Title
			if f.Detail != "" {
				s += " · " + f.Detail
			}
			out = append(out, s)
		}
	}
	return out
}

func TestImpressao(t *testing.T) {
	com := func(x protocol.DiagPrinting) protocol.Diagnosis {
		return retrato(func(d *protocol.Diagnosis) { d.Printing = &x })
	}
	for nome, c := range map[string]struct {
		p    protocol.DiagPrinting
		quer []string
	}{
		"em ordem": {protocol.DiagPrinting{Running: p(true), Printers: []protocol.DiagPrinter{{Name: "A"}, {Name: "B", Default: true}}},
			[]string{LevelOK + " Impressão em ordem · 2 impressoras, fila vazia"}},
		"a padrão com problema, a outra só informa": {protocol.DiagPrinting{Running: p(true), Printers: []protocol.DiagPrinter{{Name: "A", Problem: "sem papel", Default: true}, {Name: "B", Problem: "desligada"}}},
			[]string{LevelWarn + " A: sem papel (é a padrão)", LevelInfo + " B: desligada"}},
		"a que tem trabalho esperando": {protocol.DiagPrinting{Running: p(true), Jobs: 1, OldestMinutes: 2, Printers: []protocol.DiagPrinter{{Name: "B", Problem: "desligada", Jobs: 1}}},
			[]string{LevelWarn + " B: desligada"}},
		"imprimindo agora: nem problema, nem fila vazia": {protocol.DiagPrinting{Running: p(true), Jobs: 1, OldestMinutes: 1, Printers: []protocol.DiagPrinter{{Name: "A", Jobs: 1}}}, nil},
		"serviço parado sem impressora nem certeza":      {protocol.DiagPrinting{Running: p(false)}, nil},
		"serviço parado com impressora":                  {protocol.DiagPrinting{Running: p(false), Printers: []protocol.DiagPrinter{{Name: "A"}}}, []string{LevelError + " O serviço de impressão está parado"}},
	} {
		if got := achados(com(c.p), "Impressão"); strings.Join(got, "|") != strings.Join(c.quer, "|") {
			t.Errorf("%s: %q, quero %q", nome, got, c.quer)
		}
	}
}

func TestDesempenho(t *testing.T) {
	procs := []protocol.DiagProcess{{Name: "navegador", CPU: 12, Memory: 6 << 30}, {Name: "conversor", CPU: 55, Memory: 1 << 30}}
	for nome, c := range map[string]struct {
		l    protocol.DiagLoad
		p    []protocol.DiagProcess
		quer []string
	}{
		"tudo cheio":        {protocol.DiagLoad{CPU: 97, Memory: 95}, procs, []string{LevelWarn + " Processador em 97% · quem mais usa: conversor", LevelWarn + " Memória em 95% · quem mais usa: navegador"}},
		"cheio sem saber":   {protocol.DiagLoad{CPU: 97, Memory: 40}, nil, []string{LevelWarn + " Processador em 97%"}},
		"um programa preso": {protocol.DiagLoad{CPU: 60, Memory: 40}, procs, []string{LevelWarn + " conversor usa 55% do processador"}}, // e não "folgados" ao lado
		"folgado":           {protocol.DiagLoad{CPU: 5, Memory: 40}, procs[:1], []string{LevelOK + " Processador e memória folgados · CPU em 5%, memória em 40%"}},
	} {
		got := achados(retrato(func(d *protocol.Diagnosis) { d.Load, d.Processes = &c.l, c.p }), "Desempenho")
		if strings.Join(got, "|") != strings.Join(c.quer, "|") {
			t.Errorf("%s: %q, quero %q", nome, got, c.quer)
		}
	}
}

func TestQuedas(t *testing.T) {
	for nome, c := range map[string]struct {
		x          protocol.DiagCrash
		area, quer string
	}{
		"disco":         {protocol.DiagCrash{Kind: protocol.DiagCrashDisk, Name: "sda", Count: 2, Last: agora}, "Disco", LevelError + " Erros de leitura ou escrita no disco sda"},
		"arquivos":      {protocol.DiagCrash{Kind: protocol.DiagCrashFiles, Count: 1, Last: agora}, "Disco", LevelError + " Erro no sistema de arquivos"},
		"vídeo":         {protocol.DiagCrash{Kind: protocol.DiagCrashDriver, Count: 1, Last: agora}, "Vídeo", LevelWarn + " O driver de vídeo parou e voltou"},
		"sem nome":      {protocol.DiagCrash{Kind: protocol.DiagCrashOOM, Count: 1, Last: agora}, "Memória", LevelError + " Faltou memória e o sistema fechou programas"},
		"travou um dia": {protocol.DiagCrash{Kind: protocol.DiagCrashHang, Name: "excel.exe", Count: 1, Last: agora}, "Programas", LevelInfo + " excel.exe parou de responder"},
	} {
		got := achados(retrato(func(d *protocol.Diagnosis) { d.Crashes = []protocol.DiagCrash{c.x} }), c.area)
		if len(got) == 0 || !strings.HasPrefix(got[0], c.quer) {
			t.Errorf("%s: %q, quero %q", nome, got, c.quer)
		}
	}
}

func TestConta(t *testing.T) {
	const conta = `EXEMPLO\ana.souza`
	vence := func(d time.Duration) *time.Time { return p(agora.Add(d)) }
	for nome, c := range map[string]struct {
		x    protocol.DiagAccount
		quer string
	}{
		"em ordem":                  {protocol.DiagAccount{PasswordExpiresAt: vence(40 * 24 * time.Hour)}, LevelOK + " Conta " + conta + " em ordem"},
		"não vence":                 {protocol.DiagAccount{}, LevelOK + " Conta " + conta + " em ordem"},
		"bloqueada":                 {protocol.DiagAccount{Locked: true}, LevelError + " A conta " + conta + " está bloqueada"},
		"desativada ganha do resto": {protocol.DiagAccount{Disabled: true, Locked: true, PasswordExpired: true}, LevelError + " A conta " + conta + " está desativada"},
		"validade":                  {protocol.DiagAccount{Expired: true}, LevelError + " A validade da conta " + conta + " acabou"},
		"vencida":                   {protocol.DiagAccount{PasswordExpired: true}, LevelError + " A senha de " + conta + " venceu"},
		"venceu depois da leitura":  {protocol.DiagAccount{PasswordExpiresAt: vence(-time.Hour)}, LevelError + " A senha de " + conta + " venceu"},
		"vence hoje":                {protocol.DiagAccount{PasswordExpiresAt: vence(5 * time.Hour)}, LevelWarn + " A senha de " + conta + " vence em menos de um dia"},
		"vence em dois dias":        {protocol.DiagAccount{PasswordExpiresAt: vence(50 * time.Hour)}, LevelWarn + " A senha de " + conta + " vence em 2 dias"},
	} {
		c.x.Account = conta
		got := achados(retrato(func(d *protocol.Diagnosis) { d.Accounts = []protocol.DiagAccount{c.x} }), "Conta")
		if len(got) != 1 || !strings.HasPrefix(got[0], c.quer) {
			t.Errorf("%s: %q, quero %q", nome, got, c.quer)
		}
	}
	// Como trocar depende do sistema, e a VPN só interessa à conta do domínio.
	d := retrato(func(d *protocol.Diagnosis) {
		d.Accounts = []protocol.DiagAccount{{Account: "ana", Local: true, PasswordExpired: true}}
	})
	for so, quer := range map[string]string{"windows": "Ctrl+Alt+Del", "linux": "passwd"} {
		n := 0
		for _, f := range Judge(d, Context{OS: so, Now: agora}) {
			if f.Area != "Conta" {
				continue
			}
			if n++; !strings.Contains(f.Do, quer) || strings.Contains(f.Do, "VPN") || so == "linux" && strings.Contains(f.Do, "Ctrl") {
				t.Errorf("%s: %s", so, f.Do)
			}
		}
		if n != 1 {
			t.Errorf("%s: %d achados", so, n)
		}
	}
}

// O certificado vencido só é citado quando não há um mais novo com o mesmo nome; o do computador
// aponta a política; o que o próprio Windows renova não aparece.
func TestCertificados(t *testing.T) {
	const pessoa = `EXEMPLO\ana.souza`
	cert := func(quem, nome, ac string, icp bool, vence time.Duration) protocol.DiagCert {
		return protocol.DiagCert{Person: quem, Name: nome, Issuer: ac, ICP: icp, From: agora.AddDate(-1, 0, 0), Until: agora.Add(vence)}
	}
	dia := 24 * time.Hour
	for nome, c := range map[string]struct {
		l    []protocol.DiagCert
		quer []string // vazio: nada a dizer
	}{
		"vencido":            {[]protocol.DiagCert{cert(pessoa, "ANA DE SOUZA", "AC Exemplo", true, -12*dia)}, []string{LevelWarn + " O certificado digital de ANA DE SOUZA venceu em 10/12/2026"}},
		"renovado":           {[]protocol.DiagCert{cert(pessoa, "ANA DE SOUZA", "AC Nova", true, 300*dia), cert(pessoa, "Ana de Souza", "AC Velha", true, -12*dia)}, []string{LevelOK + " Certificado digital de ANA DE SOUZA válido até"}},
		"vencendo":           {[]protocol.DiagCert{cert(pessoa, "ANA DE SOUZA", "", true, 9*dia+time.Hour)}, []string{LevelWarn + " O certificado digital de ANA DE SOUZA vence em 9 dias"}},
		"vence hoje":         {[]protocol.DiagCert{cert(pessoa, "ANA DE SOUZA", "", true, 3*time.Hour)}, []string{LevelWarn + " O certificado digital de ANA DE SOUZA vence hoje"}},
		"do computador":      {[]protocol.DiagCert{cert("", "pc-900001.exemplo.local", "AC Interna", false, -2*dia)}, []string{LevelWarn + " O certificado do computador venceu em 20/12/2026"}},
		"computador ok":      {[]protocol.DiagCert{cert("", "pc-900001.exemplo.local", "AC Interna", false, 200*dia)}, nil},
		"de um sistema":      {[]protocol.DiagCert{cert(pessoa, "ana.souza", "AC Interna", false, -2*dia)}, []string{LevelInfo + " Um certificado de " + pessoa + " venceu"}},
		"do próprio Windows": {[]protocol.DiagCert{cert("", "id", "MS-Organization-Access", false, -2*dia), cert(pessoa, "ana", "Communications Server", false, -dia)}, nil},
	} {
		d := retrato(func(d *protocol.Diagnosis) { d.Certs = c.l })
		got := achados(d, "Certificado")
		if len(got) != len(c.quer) {
			t.Errorf("%s: %q, quero %q", nome, got, c.quer)
			continue
		}
		for i, q := range c.quer {
			if !strings.HasPrefix(got[i], q) {
				t.Errorf("%s: %q, quero %q", nome, got[i], q)
			}
		}
	}
}
