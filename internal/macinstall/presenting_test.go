package macinstall

import (
	"context"
	"errors"
	"io"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/jobs"
)

// O que o pmset responde num Mac: quem segura a tela acesa, e quem segura só o sistema.
const seguram = `2026-12-23 19:49:42 +0000
Assertion status system-wide:
   PreventUserIdleDisplaySleep    1
   PreventUserIdleSystemSleep     1
Listed by owning process:
   pid 456(vigia): [0x0000000100018a2b] 00:00:05 NoDisplaySleepAssertion named: "Exemplo sleeplessness"
   pid 138(WindowServer): [0x0000000900098b1f] 00:00:00 UserIsActive named: "com.apple.iohideventsystem.queue.tickle"
	Timeout will fire in 600 secs Action=TurnOff
   pid 512(coreaudiod): [0x0000000100018a2c] 01:00:05 PreventUserIdleSystemSleep named: "com.apple.audio.context.preventuseridlesleep"
   pid 700(caffeinate): [0x0000000100018a2d] 09:10:11 PreventUserIdleDisplaySleep named: "caffeinate command-line tool"
   pid 701(Amphetamine): [0x0000000100018a2e] 09:10:11 NoDisplaySleepAssertion named: "Amphetamine"
No kernel assertions.
`

var executaveis = map[string]string{
	"456": "/Library/Application Support/Exemplo/vigia", "700": "/usr/bin/caffeinate", "701": "/Applications/Amphetamine.app/Contents/MacOS/Amphetamine",
	"812": "/Applications/Google Chrome.app/Contents/Frameworks/Google Chrome Framework.framework/Versions/159/Helpers/Google Chrome Helper (Renderer).app/Contents/MacOS/Google Chrome Helper (Renderer)",
	"813": "/System/Volumes/Preboot/Cryptexes/App/System/Library/Frameworks/WebKit.framework/Versions/A/XPCServices/com.apple.WebKit.GPU.xpc/Contents/MacOS/com.apple.WebKit.GPU",
	"814": "/System/Applications/FaceTime.app/Contents/MacOS/FaceTime",
	"815": "/System/Library/CoreServices/Dock.app/Contents/MacOS/Dock",
	"816": "/Users/ana.souza/Applications/Palestra.app/Contents/MacOS/Palestra",
}

// macFalso responde pelo pmset e pelo ps, e passa adiante o resto.
func macFalso(pmset *string) runner {
	return func(ctx context.Context, name string, args []string, log io.Writer) ([]byte, int, error) {
		switch name {
		case pmsetPath:
			if *pmset == "" {
				return nil, -1, errors.New("não respondeu")
			}
			return []byte(*pmset), 0, nil
		case psPath:
			return []byte(executaveis[args[len(args)-1]] + "\n"), 0, nil
		}
		return execRun(ctx, name, args, log)
	}
}

func TestApresentacao(t *testing.T) {
	linha := func(pid, tipo string) string {
		return seguram + "   pid " + pid + "(Um Programa (Renderer)): [0x0000000100018aff] 00:12:33 " + tipo + ` named: "Video Wake Lock"` + "\n"
	}
	for nome, c := range map[string]struct {
		pmset string
		quer  bool
	}{
		"um serviço e quem mantém a tela acesa":   {seguram, false},
		"o macOS não respondeu":                   {"", false},
		"vídeo no Chrome":                         {linha("812", "NoDisplaySleepAssertion"), true},
		"vídeo no Safari":                         {linha("813", "PreventUserIdleDisplaySleep"), true},
		"FaceTime":                                {linha("814", "PreventUserIdleDisplaySleep"), true},
		"um programa da pessoa":                   {linha("816", "NoDisplaySleepAssertion"), true},
		"o próprio macOS":                         {linha("815", "NoDisplaySleepAssertion"), false},
		"o Chrome segura o sistema, e não a tela": {linha("812", "PreventUserIdleSystemSleep"), false},
		"o programa já saiu":                      {linha("999", "NoDisplaySleepAssertion"), false},
	} {
		if got := (&Executor{}).presenting(t.Context(), macFalso(&c.pmset)); got != c.quer {
			t.Errorf("%s: %t", nome, got)
		}
	}
}

// Com alguém apresentando, a instalação espera, sem baixar nada; e não espera para sempre: o Mac que mostra um painel o dia inteiro
// também se atualiza.
func TestEsperaAApresentacaoComLimite(t *testing.T) {
	e, p, baixados := montar(t)
	tela := seguram + "   pid 814(FaceTime): [0x01] 00:12:33 NoDisplaySleepAssertion named: \"x\"\n"
	agora := time.Date(2026, 12, 23, 14, 0, 0, 0, time.UTC)
	e.Run, e.now = macFalso(&tela), func() time.Time { return agora }
	instala := func(quer bool, quando string) {
		t.Helper()
		detail, err := e.Install(t.Context(), 1, p)
		if quer && err != nil || !quer && (!errors.Is(err, jobs.ErrRetry) || !errors.Is(err, jobs.ErrBusy) || detail != "") {
			t.Errorf("%s: %q %v", quando, detail, err)
		}
	}
	for h := range 4 {
		instala(false, "hora "+string(rune('0'+h)))
		agora = agora.Add(time.Hour)
	}
	if *baixados != 0 {
		t.Error("baixou o Installomator com alguém apresentando")
	}
	instala(true, "depois de 4 horas")
	instala(false, "a espera recomeça depois de instalar")
	agora = agora.Add(26 * time.Hour)
	instala(false, "outro dia, outra apresentação")
	agora = agora.Add(3 * time.Hour)
	instala(false, "a espera antiga foi esquecida")
	tela = seguram
	instala(true, "a apresentação acabou")
	tela += "   pid 814(FaceTime): [0x01] 00:12:33 NoDisplaySleepAssertion named: \"x\"\n"
	agora = agora.Add(time.Hour)
	instala(false, "a espera é outra")
	// A que acaba e recomeça antes das 4 horas também é outra.
	tela = seguram
	instala(true, "acabou de novo")
	com := seguram + "   pid 814(FaceTime): [0x01] 00:12:33 NoDisplaySleepAssertion named: \"x\"\n"
	tela = com
	for range 4 {
		instala(false, "chamada longa")
		agora = agora.Add(time.Hour)
	}
	tela = seguram
	instala(true, "a chamada longa acabou")
	tela = com
	instala(false, "logo depois, outra chamada")
	outro := p
	outro.App = "vscode"
	agora = agora.Add(time.Hour)
	if _, err := e.Install(t.Context(), 2, outro); !errors.Is(err, jobs.ErrBusy) {
		t.Errorf("a espera é de cada programa: %v", err)
	}
}

// O programa aberto: o agente recebe o nome para vigiar, e a TI lê qual é.
func TestQualProgramaEstaAberto(t *testing.T) {
	saida := "2026-12-23 19:50:01 : INFO  : slack : found blocking process Slack\n" +
		"2026-12-23 19:50:01 : ERROR : slack : ERROR: blocking process 'Slack' found, aborting\n" +
		"2026-12-23 19:50:01 : ERROR : slack : ERROR: blocking process 'Slack' found, aborting\n" +
		"2026-12-23 19:50:01 : REQ   : slack : ################## End Installomator, exit code 12 \n"
	last, err := result("slack", 12, []byte(saida))
	var open *jobs.OpenError
	if !errors.As(err, &open) || !slices.Equal(open.Names, []string{"Slack"}) || !errors.Is(err, jobs.ErrRetry) || !errors.Is(err, jobs.ErrProgramOpen) || !strings.Contains(err.Error(), "programa aberto (Slack)") {
		t.Errorf("%v", err)
	}
	if last != "ERROR: blocking process 'Slack' found, aborting" {
		t.Errorf("a linha de enfeite do Installomator não diz nada: %q", last)
	}
	if _, err := result("slack", 11, []byte("sem o nome")); !errors.Is(err, jobs.ErrProgramOpen) || !strings.Contains(err.Error(), "programa aberto") {
		t.Errorf("sem o nome: %v", err)
	}
}

// O que não depende deste Mac é dito com o nome certo: o site do fabricante mudou, ou o GitHub limitou a rede.
func TestOutrosMotivos(t *testing.T) {
	for _, c := range []struct {
		code  int
		saida string
		is    error
		quer  string
	}{
		{1, "2026 : ERROR : x : need to provide 'downloadURL'", jobs.ErrNotStarted, "site do fabricante"},
		{1, "2026 : ERROR : x : ERROR: unknown label x", jobs.ErrRefused, "não conhece o rótulo"},
		{14, "could not retrieve download URL for a/b", jobs.ErrRetry, "GitHub"},
		{24, "active display sleep assertion detected, aborting", jobs.ErrBusy, "reunião ou apresentação"},
	} {
		if _, err := result("x", c.code, []byte(c.saida)); !errors.Is(err, c.is) || !strings.Contains(err.Error(), c.quer) {
			t.Errorf("código %d: %v", c.code, err)
		}
	}
}

func TestProgramaAberto(t *testing.T) {
	codigo, erro := map[string]int{"Slack": 0, "Google Chrome": 1, "estranho": 2}, error(nil)
	run := func(_ context.Context, name string, args []string, _ io.Writer) ([]byte, int, error) {
		if name != pgrepPath || !slices.Equal(args[:2], []string{"-x", "--"}) {
			t.Errorf("%s %v", name, args)
		}
		return nil, codigo[args[2]], erro
	}
	for _, c := range []struct {
		nomes  []string
		aberto bool
		falha  bool
	}{{nil, false, false}, {[]string{"Google Chrome"}, false, false}, {[]string{"Google Chrome", "Slack"}, true, false}, {[]string{"estranho"}, false, true}} {
		if got, err := Open(t.Context(), c.nomes, run); got != c.aberto || (err != nil) != c.falha {
			t.Errorf("%v: %t %v", c.nomes, got, err)
		}
	}
	if erro = errors.New("sem o pgrep"); true {
		if got, err := Open(t.Context(), []string{"Slack"}, run); got || err == nil {
			t.Errorf("sem saber: %t %v", got, err)
		}
	}
}
