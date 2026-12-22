package diag

import (
	"context"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/wevt"
)

func partida(quando, total, mesa, perfil, atualizou string) string {
	return evento("Microsoft-Windows-Diagnostics-Performance", 100, 2, quando, "", "<Data Name='BootStartTime'>"+quando+"</Data><Data Name='BootTime'>"+total+"</Data><Data Name='MainPathBootTime'>"+mesa+
		"</Data><Data Name='BootUserProfileProcessingTime'>"+perfil+"</Data><Data Name='BootIsRebootAfterInstall'>"+atualizou+"</Data>")
}

func atraso(id int, partida, nome, amigavel, total string) string {
	return evento("Microsoft-Windows-Diagnostics-Performance", id, 3, partida, "", "<Data Name='StartTime'>"+partida+"</Data><Data Name='Name'>"+nome+"</Data><Data Name='FriendlyName'>"+amigavel+"</Data><Data Name='TotalTime'>"+total+"</Data>")
}

func TestPartidaDoWindows(t *testing.T) {
	const d1, d2, d3 = "2026-12-20T10:00:00Z", "2026-12-21T10:00:00Z", "2026-12-22T10:00:00Z"
	boots := wevt.Parse(partida(d1, "100000", "40000", "1000", "false") + partida(d3, "300000", "60000", "12000", "false") + partida(d2, "200400", "50000", "0", "false") +
		partida("2026-12-19T10:00:00Z", "900000", "900000", "0", "true")) // logo depois de atualizar: não conta
	slow := wevt.Parse(atraso(101, d3, "nuvem.exe", "Nuvem", "40000") + atraso(101, d2, "nuvem.exe", "Nuvem", "20000") + atraso(103, d3, "Spooler", "", "31000") + atraso(107, d3, "x", "", "5000") +
		atraso(101, d3, "rapido.exe", "", "900") + atraso(101, "2026-12-01T10:00:00Z", "antigo.exe", "", "90000") + atraso(110, d1, "smss.exe", "", "4000"))
	b := winBoot(boots, slow)
	if b == nil || b.Seconds != 300 || b.Typical != 200 || b.Desktop != 50 || b.Samples != 3 || b.Last.Day() != 22 {
		t.Fatalf("%+v", b)
	}
	quer := []protocol.DiagBootSlow{{Kind: "programa", Name: "Nuvem", Seconds: 30, Count: 2}, {Kind: "servico", Name: "Spooler", Seconds: 31, Count: 1}, {Kind: "perfil", Seconds: 12, Count: 1},
		{Kind: "politica", Name: "do computador", Seconds: 5, Count: 1}, {Kind: "sistema", Name: "smss.exe", Seconds: 4, Count: 1}}
	if len(b.Slow) != len(quer) {
		t.Fatalf("%+v", b.Slow)
	}
	for i := range quer {
		if b.Slow[i] != quer[i] {
			t.Errorf("%d: %+v", i, b.Slow[i])
		}
	}
	if b := winBoot(wevt.Parse(partida(d1, "900000", "1", "0", "true")), nil); b == nil || b.Typical != 900 {
		t.Errorf("só há a de depois da atualização: %+v", b)
	}
	if winBoot(wevt.Parse(partida(d1, "", "", "", "")+partida(d2, "-5", "", "", "")), nil) != nil || winBoot(nil, slow) != nil {
		t.Error("sem medida, não há partida")
	}
}

func TestPartidaDoLinux(t *testing.T) {
	const total = "Startup finished in 5.1s (firmware) + 2.9s (loader) + 3.2s (kernel) + 1min 12.300s (userspace) = 1min 23.500s \ngraphical.target reached after 1min 12.1s in userspace.\n"
	const cadeia = "The time when unit became active or started is printed after the \"@\" character.\n\ngraphical.target @1min 12.1s\n`-multi-user.target @1min 12.1s\n  `-docker.service @40.2s +31.9s\n" +
		"    └─NetworkManager-wait-online.service @8.2s +30.1s\n      └─basic.target @8.1s\n        └─boot.mount @6s +50ms\n"
	b := parseSystemdBoot(total, cadeia)
	if b == nil || b.Typical != 84 || b.Samples != 1 || len(b.Slow) != 2 || b.Slow[0].Name != "docker" || b.Slow[0].Seconds != 32 || b.Slow[1].Name != "NetworkManager-wait-online" {
		t.Fatalf("%+v", b)
	}
	for _, s := range []string{"", "Bootup is not yet finished", "Startup finished in 1s = "} {
		if b := parseSystemdBoot(s, ""); b != nil {
			t.Errorf("%q: %+v", s, b)
		}
	}
}

func FuzzPartida(f *testing.F) {
	f.Add("Startup finished in 1s = 1min 2s", "a.service @1s +2s", partida("2026-12-20T10:00:00Z", "100000", "1", "9000", "x"))
	f.Fuzz(func(t *testing.T, a, b, c string) {
		parseSystemdBoot(a, b)
		l := wevt.Parse(c)
		if x := winBoot(l, l); x != nil && (x.Typical < 0 || x.Samples < 1) {
			t.Error(x)
		}
	})
}

// A versão separa as quedas; o componente em que caiu vai junto.
func TestQuedaComVersao(t *testing.T) {
	cai := func(hora, versao, modulo string) string {
		return evento("Application Error", 1000, 2, hora, "", "<Data>winword.exe</Data><Data>"+versao+"</Data><Data>0</Data><Data>"+modulo+"</Data>")
	}
	l := winCrashes(nil, wevt.Parse(cai("2026-12-22T08:00:00Z", "16.1", "suplemento.dll")+cai("2026-12-22T09:00:00Z", "16.1", "WINWORD.EXE")+cai("2026-12-20T09:00:00Z", "16.0", "")))
	if len(l) != 2 || l[0].Version != "16.1" || l[0].Count != 2 || l[0].Detail != "caiu no componente suplemento.dll" || l[1].Version != "16.0" || l[1].Detail != "" {
		t.Errorf("%+v", l)
	}
}

// A leitura não segura o check-in, não roda com o computador recém-ligado e vale por 6 horas.
func TestExperiencia(t *testing.T) {
	agora, ligado, vezes := time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC), time.Minute, 0
	solta := make(chan bool)
	e := &Experience{now: func() time.Time { return agora }, uptime: func() (time.Duration, error) { return ligado, nil },
		Collect: func(context.Context) protocol.Diagnosis {
			<-solta
			vezes++
			return protocol.Diagnosis{CollectedAt: agora, Boot: &protocol.DiagBoot{Seconds: vezes, Typical: vezes, Samples: 1}}
		}}
	espera := func(n int) {
		t.Helper()
		for range 200 {
			if x := e.Report(); x != nil && x.Boot.Typical == n {
				return
			}
			time.Sleep(5 * time.Millisecond)
		}
		t.Fatalf("a leitura %d não chegou", n)
	}
	if e.Report() != nil || e.busy {
		t.Fatal("recém-ligado: espera")
	}
	ligado = time.Hour
	for range 2 { // a segunda chamada não começa outra leitura
		if e.Report() != nil {
			t.Fatal("a primeira ainda não acabou")
		}
	}
	solta <- true
	espera(1)
	agora = agora.Add(5 * time.Hour)
	espera(1)
	agora = agora.Add(2 * time.Hour)
	if x := e.Report(); x == nil || x.Boot.Typical != 1 {
		t.Error("enquanto lê a nova, vale a anterior")
	}
	solta <- true
	espera(2)
}
