package solve

import (
	"strings"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/deskapps"
	"github.com/tasantiago/patchd/internal/diag"
	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/sound"
)

// clique: o que a Central oferece fazer na primeira conferência que tem um botão.
func clique(problema string, e Evidence) string {
	e.Now, e.Loc = agora, agora.Location()
	for _, c := range Judge(problema, e).Checks {
		if c.Act != "" {
			return c.Act
		}
	}
	return ""
}

func TestLento(t *testing.T) {
	const gb = uint64(1) << 30
	folga := &protocol.DiagLoad{CPU: 12, Memory: 45}
	progs := []diag.Program{{Name: "chrome.exe", CPU: 3, Memory: 6*gb + gb/5, Count: 31, Mine: true}, {Name: "svchost.exe", CPU: 1, Memory: 2 * gb, Count: 80}, {Name: "EXCEL.EXE", Memory: 900 << 20, Count: 1, Mine: true}, {Name: "nota.exe", Memory: 20 << 20, Count: 1, Mine: true}}
	abertos := []deskapps.App{{Exe: "chrome.exe", Title: "a"}, {Exe: "EXCEL.EXE", Title: "b"}}
	boot := func(d time.Duration) *time.Time { x := agora.Add(-d); return &x }
	com := func(nome string, cpu float64) []diag.Program {
		return append([]diag.Program{{Name: nome, CPU: cpu, Memory: gb, Mine: nome == "cad.exe"}}, progs...)
	}
	casos := []caso{
		{nome: "folgado", e: Evidence{Load: folga, Programs: progs, Open: abertos, BootAt: boot(5 * time.Hour)}, estado: OK, cabeca: "Nada está pesando", tem: []string{"ok: Processador (12%) e memória (45%) com folga"}, naoTem: []string{"sem reiniciar"}},
		{nome: "não deu para ler", e: Evidence{}, estado: Unknown, cabeca: "Não deu para ver o que está pesando", naoTem: []string{"Nada está pesando"}},
		{nome: "travou", e: Evidence{Load: folga, Programs: progs, Open: append([]deskapps.App{{Exe: "WINWORD.EXE", Title: "Ofício", Hung: true}}, abertos...)}, estado: Bad, cabeca: "Word parou de responder", tem: []string{"não foi salvo nele se perde"}},
		{nome: "travou a área de trabalho", e: Evidence{Load: folga, Programs: progs, Open: []deskapps.App{{Exe: "explorer.exe", Hung: true}}}, estado: Bad, cabeca: "Explorador de Arquivos parou de responder", tem: []string{"Ctrl+Alt+Del"}},
		{nome: "memória cheia", e: Evidence{Load: &protocol.DiagLoad{CPU: 20, Memory: 93}, Programs: progs, Open: abertos}, estado: Bad, cabeca: "A memória está cheia (93%)", tem: []string{"Quem mais usa: Google Chrome (6,2 GB), Excel (900 MB). Feche as abas"}, naoTem: []string{"svchost", "nota"}},
		{nome: "memória quase cheia, no Linux", e: Evidence{OS: "linux", Load: &protocol.DiagLoad{CPU: 20, Memory: 84}, Programs: []diag.Program{{Name: "postgres", Memory: 3 * gb}, {Name: "soffice.bin", Memory: 2 * gb, Mine: true}}, BootAt: boot(60 * 24 * time.Hour)}, estado: Warn, cabeca: "quase cheia (84%)", tem: []string{"LibreOffice (2,0 GB). Feche os programas"}, naoTem: []string{"sem reiniciar"}},
		{nome: "o antivírus", e: Evidence{Load: &protocol.DiagLoad{CPU: 96, Memory: 50}, Programs: com("MsMpEng.exe", 71), Open: abertos}, estado: Warn, cabeca: "O antivírus está conferindo os arquivos, e usa 71% do processador", tem: []string{"na tomada"}},
		{nome: "um programa", e: Evidence{Load: &protocol.DiagLoad{CPU: 60, Memory: 50}, Programs: com("cad.exe", 55), Open: append([]deskapps.App{{Exe: "cad.exe"}}, abertos...)}, estado: Bad, cabeca: "cad está usando 55% do processador"},
		{nome: "um serviço", e: Evidence{Load: &protocol.DiagLoad{CPU: 96, Memory: 50}, Programs: com("postgres", 71), Open: abertos}, estado: Warn, cabeca: "Um serviço do sistema (postgres) está trabalhando, e usa 71%"},
		{nome: "tudo ao mesmo tempo", e: Evidence{Load: &protocol.DiagLoad{CPU: 97, Memory: 50}, Programs: progs, Open: abertos}, estado: Warn, cabeca: "no limite (97%), com muita coisa"},
		{nome: "semanas ligado", e: Evidence{Load: folga, Programs: progs, BootAt: boot(23 * 24 * time.Hour)}, estado: Warn, cabeca: "há 23 dias sem reiniciar", tem: []string{"Desligar só faz o sistema adormecer"}, aba: TabReboot},
		{nome: "reinício pendente", e: Evidence{Load: folga, Programs: progs, Reboot: true}, estado: Warn, cabeca: "espera um reinício", aba: TabReboot},
		{nome: "disco cheio", e: Evidence{Load: folga, Programs: progs, Mine: []protocol.MyItem{{ID: "disco", Level: protocol.MyAct, Title: "O disco está quase cheio"}}}, estado: Bad, cabeca: "quase cheio", aba: "espaco"},
	}
	confere(t, Slow, casos)
	// O botão: encerrar só o que travou, fechar só o que é da pessoa, e nunca o navegador, que pode ser esta tela.
	for i, quer := range []string{"", "", "encerrar:WINWORD.EXE", "", "fechar:EXCEL.EXE", "", "", "fechar:cad.exe", "", "", "", "", ""} {
		casos[i].e.OS = map[bool]string{true: "linux", false: "windows"}[casos[i].e.OS == "linux"]
		if g := clique(Slow, casos[i].e); g != quer {
			t.Errorf("%s: %q, quero %q", casos[i].nome, g, quer)
		}
	}
	// Um programa travado também aparece em quem disse que "o programa não abre".
	confere(t, Program, []caso{{nome: "travado agora", e: Evidence{CrashesOK: true, Open: []deskapps.App{{Exe: "EXCEL.EXE", Hung: true}}}, estado: Bad, cabeca: "Excel parou de responder"}})
}

func TestSomEMicrofone(t *testing.T) {
	som := func(f func(*sound.State)) *sound.State {
		s := &sound.State{OutRead: true, MicRead: true, CamRead: true, Settings: true, Out: &sound.Device{Name: "Fone (Jabra)", Volume: 60}, Mic: &sound.Device{Name: "Microfone (Jabra)", Volume: 80}, Cameras: []sound.Camera{{Name: "Integrated Camera"}}}
		if f != nil {
			f(s)
		}
		return s
	}
	casos := []struct {
		caso
		act string
	}{
		{caso{nome: "em ordem", e: Evidence{Sound: som(nil)}, estado: OK, cabeca: "em ordem", tem: []string{"O som sai por Fone (Jabra), a 60%", "O microfone é Microfone (Jabra), a 80%", "cadeado"}}, ""},
		{caso{nome: "sai pelo monitor", e: Evidence{Sound: som(func(s *sound.State) { s.Out.Name, s.Others = "Monitor", []string{"Fone (Jabra)"} })}, estado: OK, cabeca: "em ordem", tem: []string{"Também há: Fone (Jabra)."}}, "abrir:som"},
		{caso{nome: "mudo", e: Evidence{Sound: som(func(s *sound.State) { s.Out.Muted = true })}, estado: Bad, cabeca: "O som do computador está desligado"}, "ligar:som"},
		{caso{nome: "baixo", e: Evidence{Sound: som(func(s *sound.State) { s.Out.Volume = 4 })}, estado: Bad, cabeca: "muito baixo (4%)"}, "ligar:som"},
		{caso{nome: "sem volume conhecido", e: Evidence{Sound: som(func(s *sound.State) { s.Out.Volume, s.Mic.Volume = -1, -1 })}, estado: OK, cabeca: "em ordem", naoTem: []string{"%"}}, ""},
		{caso{nome: "sem fone", e: Evidence{Sound: som(func(s *sound.State) { s.Out = nil })}, estado: Bad, cabeca: "não acha alto-falante nem fone"}, ""},
		{caso{nome: "no mixer", e: Evidence{Sound: som(func(s *sound.State) { s.MutedApps = []string{"ms-teams.exe"} })}, estado: Bad, cabeca: "Sem som no mixer de volume: Teams"}, "ligar:som"},
		{caso{nome: "microfone mudo", e: Evidence{Sound: som(func(s *sound.State) { s.Mic.Muted = true })}, estado: Bad, cabeca: "O microfone está desligado no computador"}, "ligar:microfone"},
		{caso{nome: "sem microfone", e: Evidence{Sound: som(func(s *sound.State) { s.Mic = nil })}, estado: Bad, cabeca: "não acha nenhum microfone"}, ""},
		{caso{nome: "proibido na conta", e: Evidence{Sound: som(func(s *sound.State) { s.MicAccess = sound.DeniedHere })}, estado: Bad, cabeca: "proibido para os programas, nas configurações da sua conta", naoTem: []string{"O microfone é"}}, "abrir:microfone"},
		{caso{nome: "proibido no computador", e: Evidence{Sound: som(func(s *sound.State) { s.MicAccess = sound.DeniedAll })}, estado: Bad, cabeca: "proibido neste computador", tem: []string{"abra um chamado"}}, ""},
		{caso{nome: "sem leitura", e: Evidence{}, estado: Unknown, cabeca: "Não deu para ler o som", naoTem: []string{"em ordem"}}, ""},
		{caso{nome: "só o microfone lido", e: Evidence{Sound: som(func(s *sound.State) { s.OutRead, s.Out = false, nil })}, estado: Unknown, cabeca: "Não deu para ler por onde o som sai", tem: []string{"O microfone é"}, naoTem: []string{"não acha"}}, ""},
	}
	for _, c := range casos {
		confere(t, Sound, []caso{c.caso})
		if g := clique(Sound, c.e); g != c.act {
			t.Errorf("%s: %q, quero %q", c.nome, g, c.act)
		}
	}
	confere(t, Webcam, []caso{
		{nome: "em ordem", e: Evidence{Sound: som(nil)}, estado: OK, cabeca: "A câmera está em ordem", tem: []string{"vê a câmera: Integrated Camera", "tampa"}},
		{nome: "em uso", e: Evidence{Sound: som(func(s *sound.State) { s.CamUse = []string{"Zoom.exe", "MSTeams"} })}, estado: Warn, cabeca: "em uso agora: Zoom, Teams"},
		{nome: "nenhuma", e: Evidence{Sound: som(func(s *sound.State) { s.Cameras = nil })}, estado: Bad, cabeca: "não acha nenhuma câmera"},
		{nome: "desativada", e: Evidence{Sound: som(func(s *sound.State) { s.Cameras[0].Problem = "desativada" })}, estado: Bad, cabeca: "Integrated Camera está desativada"},
		{nome: "uma boa basta", e: Evidence{Sound: som(func(s *sound.State) { s.Cameras = append(s.Cameras, sound.Camera{Name: "USB", Problem: "desativada"}) })}, estado: OK, cabeca: "em ordem", naoTem: []string{"USB"}},
		{nome: "proibida", e: Evidence{Sound: som(func(s *sound.State) { s.CamAccess = sound.DeniedHere })}, estado: Bad, cabeca: "A câmera está proibida para os programas"},
		{nome: "sem leitura", e: Evidence{Sound: &sound.State{}}, estado: Unknown, cabeca: "Não deu para ler as câmeras"},
	})
}

// O chamado leva o que a tela não precisa dizer: quem usa a memória, o nome do aparelho mudo.
func TestNotasDoChamado(t *testing.T) {
	r := Judge(Slow, Evidence{Now: agora, Loc: agora.Location(), OS: "linux", Load: &protocol.DiagLoad{CPU: 20, Memory: 95}, Programs: []diag.Program{{Name: "firefox", Memory: 3 << 30, Mine: true}}})
	if s := r.Text(agora.Location()); !strings.Contains(s, "no lugar dela (Firefox 3,0 GB)\n") {
		t.Error(s)
	}
	r = Judge(Sound, Evidence{Now: agora, Loc: agora.Location(), Sound: &sound.State{OutRead: true, MicRead: true, Out: &sound.Device{Name: "Fone", Volume: 50}, Mic: &sound.Device{Name: "Microfone USB", Muted: true}}})
	if s := r.Text(agora.Location()); !strings.Contains(s, "- [problema] O microfone está desligado no computador (Microfone USB)\n") {
		t.Error(s)
	}
}
