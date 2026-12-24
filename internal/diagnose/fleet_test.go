package diagnose

import (
	"strings"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/protocol"
)

func TestDemoraParaLigar(t *testing.T) {
	acha := func(b *protocol.DiagBoot, discos ...protocol.DiagDisk) Finding {
		t.Helper()
		for _, f := range Judge(protocol.Diagnosis{CollectedAt: time.Now(), Boot: b, DiskHealth: discos}, Context{Now: time.Now(), OS: "windows"}) {
			if f.Area == "Partida" {
				return f
			}
		}
		return Finding{}
	}
	if f := acha(nil); f.Title != "" {
		t.Errorf("sem medida: %+v", f)
	}
	if f := acha(&protocol.DiagBoot{Seconds: 50, Typical: 45, Desktop: 20, Samples: 4}); f.Level != LevelOK || f.Title != "Liga em 45 s" || !strings.Contains(f.Detail, "4 partidas") {
		t.Errorf("rápido: %+v", f)
	}
	lento := &protocol.DiagBoot{Seconds: 200, Typical: 130, Samples: 3, Slow: []protocol.DiagBootSlow{{Kind: protocol.BootSlowPolicy, Name: "do computador", Seconds: 70, Count: 3}, {Kind: protocol.BootSlowApp, Name: "Nuvem", Seconds: 20, Count: 1}}}
	if f := acha(lento, protocol.DiagDisk{Kind: "HDD"}); f.Level != LevelWarn || f.Title != "Demora para ligar: 2 min 10 s" || !strings.Contains(f.Detail, "políticas de grupo do computador (1 min 10 s), Nuvem (20 s)") ||
		!strings.Contains(f.Do, "políticas de grupo") || !strings.Contains(f.Do, "SSD") {
		t.Errorf("lento: %+v", f)
	}
	if f := acha(&protocol.DiagBoot{Seconds: 700, Typical: 700, Samples: 1}); f.Level != LevelError || !strings.Contains(f.Title, "11 min") || strings.Contains(f.Detail, "partidas") {
		t.Errorf("muito lento: %+v", f)
	}
}

func TestProgramasQueCaem(t *testing.T) {
	agora := time.Now()
	queda := func(tipo, nome, versao string, n int, modulo string) protocol.DiagCrash {
		return protocol.DiagCrash{Kind: tipo, Name: nome, Version: versao, Count: n, Last: agora, Detail: modulo}
	}
	pc := func(id string, l ...protocol.DiagCrash) Reading {
		return Reading{ID: id, Experience: protocol.Experience{Crashes: l}}
	}
	const caiu, travou = protocol.DiagCrashApp, protocol.DiagCrashHang
	l := Programs([]Reading{pc("a", queda(caiu, "Editor.exe", "2.0", 3, "caiu no componente x.dll"), queda(caiu, "calc.exe", "1", 9, "")), pc("b", queda(caiu, "editor.exe", "2.0", 1, "")),
		pc("c", queda(travou, "editor.exe", "2.0", 2, ""), queda(protocol.DiagCrashPower, "", "", 4, "")), pc("d", queda(caiu, "nota.exe", "1", 1, ""), queda(caiu, "nota.exe", "2", 1, ""))})
	if len(l) != 3 || l[0].Name != "Editor.exe" || len(l[0].Computers) != 3 || l[0].Crashes != 4 || l[0].Hangs != 2 || l[0].OnlyVersion() != "2.0" || l[0].Detail == "" {
		t.Fatalf("%+v", l)
	}
	if l[1].Name != "calc.exe" || l[1].OnlyVersion() != "" || len(l[2].Versions) != 2 || l[2].OnlyVersion() != "" {
		t.Errorf("um computador só não culpa a versão: %+v", l[1:])
	}
	// No diagnóstico de um computador, as versões do mesmo programa são uma linha.
	n := 0
	for _, f := range Judge(protocol.Diagnosis{CollectedAt: agora, Crashes: []protocol.DiagCrash{queda(caiu, "nota.exe", "1", 2, ""), queda(caiu, "Nota.exe", "2", 1, "")}}, Context{Now: agora}) {
		if f.Area == "Programas" {
			if n++; f.Level != LevelWarn || !strings.Contains(f.Detail, "3 vezes") {
				t.Errorf("%+v", f)
			}
		}
	}
	if n != 1 {
		t.Errorf("%d linhas", n)
	}
	textos, peso := Falls(protocol.Experience{Crashes: []protocol.DiagCrash{queda(protocol.DiagCrashSystem, "0x00000124", "", 1, ""), queda(protocol.DiagCrashPower, "", "", 2, ""), queda(caiu, "x", "", 9, "")}})
	if len(textos) != 1 || textos[0] != "tela azul 0x00000124 (hardware), 1 vez" || peso != 100 {
		t.Errorf("%q %d", textos, peso)
	}
	if textos, _ := Falls(protocol.Experience{Crashes: []protocol.DiagCrash{queda(protocol.DiagCrashSystem, "", "", 2, "")}}); len(textos) != 1 || textos[0] != "o sistema caiu, 2 vezes" {
		t.Errorf("no Linux e no Mac: %q", textos)
	}
}

func TestCausasDaDemora(t *testing.T) {
	pc := func(l ...protocol.DiagBootSlow) Reading {
		return Reading{Experience: protocol.Experience{Boot: &protocol.DiagBoot{Slow: l}}}
	}
	l := Causes([]Reading{{}, pc(protocol.DiagBootSlow{Kind: "programa", Name: "Nuvem", Seconds: 20}, protocol.DiagBootSlow{Kind: "servico", Name: "S", Seconds: 50}),
		pc(protocol.DiagBootSlow{Kind: "programa", Name: "NUVEM", Seconds: 40})})
	if len(l) != 2 || l[0].Text() != "Nuvem" || l[0].Computers != 2 || l[0].Time() != "30 s" || l[1].Text() != "serviço S" {
		t.Errorf("%+v", l)
	}
}
