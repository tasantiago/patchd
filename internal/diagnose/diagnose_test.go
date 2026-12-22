package diagnose

import (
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
