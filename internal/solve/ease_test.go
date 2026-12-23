package solve

import (
	"slices"
	"strings"
	"testing"

	"github.com/tasantiago/patchd/internal/ease"
	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/screens"
)

var (
	abnt2 = ease.Layout{ID: "f0110416", Name: "Português (Brasil ABNT2)", Ours: true}
	eua   = ease.Layout{ID: "04090409", Name: "Inglês (Estados Unidos)"}
)

// noWindows é o que o Windows deixa fazer.
func noWindows(f func(*ease.State)) *ease.State {
	s := &ease.State{Read: true, Layout: &ease.Layout{ID: abnt2.ID, Name: abnt2.Name, Ours: true}, CanUse: true, CanOff: []string{ease.SlowKeys, ease.Sticky, ease.MouseKeys, ease.Swapped},
		Pages: []string{ease.PageKeyboard, ease.PageLanguage, ease.PageDisplay, ease.PageBar, ease.Magnifier, ease.Reader, ease.Contrast, ease.Gray, ease.Colors, ease.OnScreen}}
	if f != nil {
		f(s)
	}
	return s
}

func ligado(o ...string) *ease.State { return noWindows(func(s *ease.State) { s.On = o }) }

func emIngles(outros ...ease.Layout) *ease.State {
	return noWindows(func(s *ease.State) { s.Layout, s.Others = &eua, outros })
}

func TestTecladoEstranho(t *testing.T) {
	confere(t, Keyboard, []caso{
		{nome: "nada", e: Evidence{Ease: noWindows(nil)}, estado: OK, cabeca: "o problema deve ser nele", tem: []string{"Troque a pilha", "ok: O teclado está em Português (Brasil ABNT2)", "dá para escrever com o mouse"}, naoTem: []string{"tecla Ç"}},
		{nome: "filtragem", e: Evidence{Ease: ligado(ease.SlowKeys, ease.Sticky)}, estado: Bad, cabeca: "As teclas de filtragem estão ligadas", tem: []string{"8 segundos", "atencao: As teclas de aderência estão ligadas"}, naoTem: []string{"Troque a pilha"}},
		{nome: "números", e: Evidence{Ease: ligado(ease.MouseKeys)}, estado: Warn, cabeca: "movendo a setinha", tem: []string{"Para desligar, aperte Alt e Shift da esquerda, com Num Lock."}},
		{nome: "botões", e: Evidence{Ease: ligado(ease.Swapped)}, estado: Warn, cabeca: "Os botões do mouse estão trocados", tem: []string{"mão esquerda"}},
		{nome: "maiúsculas", e: Evidence{Ease: noWindows(func(s *ease.State) { s.Caps, s.NumOff = true, true })}, estado: Warn, cabeca: "O Caps Lock está ligado", tem: []string{"ok: O Num Lock está desligado"}},
		{nome: "em inglês, com o do Brasil", e: Evidence{Ease: emIngles(abnt2)}, estado: Warn, cabeca: "O teclado está em Inglês (Estados Unidos)", tem: []string{"o Ç, os acentos"}, naoTem: []string{"Falta pôr"}},
		{nome: "em inglês, sem outro", e: Evidence{Ease: emIngles()}, estado: Warn, cabeca: "O teclado está em Inglês", tem: []string{"Falta pôr o do Brasil"}},
		{nome: "no do Brasil, com o inglês", e: Evidence{Ease: noWindows(func(s *ease.State) { s.Others = []ease.Layout{eua} })}, estado: OK, cabeca: "o problema deve ser nele", tem: []string{"O seu não tem a tecla Ç? Então troque para Inglês (Estados Unidos)."}},
		{nome: "sem teclado", e: Evidence{Ease: noWindows(func(s *ease.State) { s.NoKeyboard = true })}, estado: Bad, cabeca: "não vê nenhum teclado", tem: []string{"dá para escrever com o mouse"}},
		{nome: "de longe", e: Evidence{Ease: &ease.State{Read: true, Remote: true}}, estado: Unknown, cabeca: "de longe"},
		{nome: "não deu para ler", e: Evidence{}, estado: Unknown, cabeca: "Não deu para conferir o teclado", tem: []string{"Reinicie"}},
		{nome: "no Mac, o americano é o comum", e: Evidence{OS: "darwin", Ease: &ease.State{Read: true, Layout: &ease.Layout{ID: "ABC", Name: "ABC"}}}, estado: OK, cabeca: "o problema deve ser nele", tem: []string{"ok: O teclado está em ABC"}},
	})
	atos := func(problema string, e Evidence) string {
		e.Now, e.OS = agora, "windows"
		var out []string
		for _, c := range Judge(problema, e).Checks {
			if c.Act != "" {
				out = append(out, c.Act)
			}
		}
		return strings.Join(out, " ")
	}
	for quer, e := range map[string]*ease.State{
		"desligar:filtragem desligar:aderencia configurar:teclado-virtual": ligado(ease.SlowKeys, ease.Sticky),
		"desligar:numerico desligar:botoes configurar:teclado-virtual":     ligado(ease.MouseKeys, ease.Swapped),
		"arranjo:f0110416 configurar:teclado-virtual":                      emIngles(abnt2),
		"configurar:idioma configurar:teclado-virtual":                     emIngles(),
		"": {Read: true, On: []string{ease.SlowKeys}, Layout: &eua}, // sem como mudar daqui, só se diz
	} {
		if got := atos(Keyboard, Evidence{Ease: e}); got != quer {
			t.Errorf("botões %q, era %q", got, quer)
		}
	}
	if got := atos(Looks, Evidence{Ease: ligado(ease.Magnifier, ease.NoIcons)}); got != "configurar:lupa" {
		t.Errorf("a Lupa se desliga nas configurações: %q", got)
	}
}

func TestTelaEstranha(t *testing.T) {
	tela := func(f func(*screens.Screen)) screens.Screen {
		x := screens.Screen{Name: "Dell", Plug: "HDMI", Active: true, Device: "DISPLAY1", Size: screens.Size{W: 1920, H: 1080}, Best: screens.Size{W: 1920, H: 1080}}
		if f != nil {
			f(&x)
		}
		return x
	}
	uma := func(f func(*screens.Screen)) *screens.State {
		return &screens.State{CanSet: true, Screens: []screens.Screen{tela(f)}}
	}
	menor := func(x *screens.Screen) { x.Size = screens.Size{W: 1024, H: 768} }
	confere(t, Looks, []caso{
		{nome: "nada", e: Evidence{Ease: noWindows(nil), Screens: uma(nil)}, estado: OK, cabeca: "Nada de diferente", tem: []string{"Ctrl + 0", "F11", "foto feita pelo celular"}},
		{nome: "de cabeça para baixo", e: Evidence{Ease: noWindows(nil), Screens: uma(func(x *screens.Screen) { x.Turned = 180 })}, estado: Bad, cabeca: "A tela está de cabeça para baixo", naoTem: []string{"Dell"}},
		{nome: "de lado, com duas", e: Evidence{Ease: noWindows(nil), Screens: &screens.State{Screens: []screens.Screen{tela(nil), tela(func(x *screens.Screen) { x.Turned, x.Name, x.Device = 90, "LG", "DISPLAY2" })}}}, estado: Warn, cabeca: "A tela (LG, pelo HDMI) está virada de lado", tem: []string{"em pé de propósito"}},
		{nome: "menor", e: Evidence{Ease: noWindows(nil), Screens: uma(menor)}, estado: Warn, cabeca: "está em 1024 × 768, e o tamanho dela é 1920 × 1080", tem: []string{"Resolução da tela"}},
		{nome: "menor, por causa do projetor", e: Evidence{Ease: noWindows(nil), Screens: &screens.State{CanSet: true, Mode: screens.Repeat, Screens: []screens.Screen{tela(menor)}}}, estado: Warn, cabeca: "1024 × 768", tem: []string{"a outra tela aceita"}, naoTem: []string{"Resolução da tela"}},
		{nome: "lupa", e: Evidence{Ease: ligado(ease.Magnifier)}, estado: Bad, cabeca: "A Lupa está ligada", tem: []string{"aperte Windows + Esc"}},
		{nome: "preto e branco", e: Evidence{Ease: ligado(ease.Gray)}, estado: Bad, cabeca: "As cores da tela estão desligadas", tem: []string{"Windows + Ctrl + C"}},
		{nome: "ícones e barra", e: Evidence{Ease: ligado(ease.NoIcons, ease.BarHides)}, estado: Warn, cabeca: "Os ícones da área de trabalho estão escondidos", tem: []string{"Nada foi apagado", "atencao: A barra de tarefas se esconde sozinha"}},
		{nome: "o computador fala", e: Evidence{Ease: ligado(ease.Reader)}, estado: Warn, cabeca: "O leitor de tela está ligado", tem: []string{"Windows + Ctrl + Enter"}},
		{nome: "sem as configurações, com a tela virada", e: Evidence{Screens: uma(func(x *screens.Screen) { x.Turned = 180 })}, estado: Bad, cabeca: "de cabeça para baixo", tem: []string{"nao-sei: Não deu para conferir"}},
		{nome: "de longe", e: Evidence{Ease: &ease.State{Read: true, Remote: true}, Screens: &screens.State{Remote: true}}, estado: Unknown, cabeca: "de longe"},
	})
	r := Judge(Looks, Evidence{Now: agora, OS: "windows", Ease: noWindows(nil), Screens: uma(func(x *screens.Screen) { x.Turned = 180 })})
	if r.Checks[0].Act != "desvirar:DISPLAY1" || !r.Offers("desvirar:DISPLAY1") || r.Offers("desvirar:DISPLAY2") {
		t.Errorf("%+v", r.Checks)
	}
}

// O Caps Lock e o teclado em inglês explicam a senha que não entra.
func TestSenhaEOTeclado(t *testing.T) {
	boa := []protocol.MyItem{{ID: "conta", Level: protocol.MyFine, Title: "Conta ativa"}, {ID: "senha", Level: protocol.MyFine, Title: "Senha em dia"}}
	confere(t, Password, []caso{
		{nome: "maiúsculas", e: Evidence{Net: rede(nil), Mine: boa, Ease: noWindows(func(s *ease.State) { s.Caps = true })}, estado: Warn, cabeca: "O Caps Lock está ligado agora", tem: []string{"não é aceita"}},
		{nome: "em inglês", e: Evidence{Net: rede(nil), Mine: boa, Ease: emIngles(abnt2)}, estado: Warn, cabeca: "O teclado está em Inglês (Estados Unidos)", tem: []string{"Ele sai trocado"}},
		{nome: "nada", e: Evidence{Net: rede(nil), Mine: boa, Ease: noWindows(nil)}, estado: OK, cabeca: "A sua conta não está bloqueada", tem: []string{"desenho do olho"}, naoTem: []string{"Caps Lock"}},
	})
}

// O problema citado numa dica vira um botão; o resto, com aspas ou sem, continua texto.
func TestDicasQueLevamAOutroProblema(t *testing.T) {
	mostra := func(s string) string {
		out := ""
		for _, x := range Tips(s) {
			out += "[" + x.Text + "|" + x.ID + "]"
		}
		return out
	}
	for s, quer := range map[string]string{
		"Reinicie.": "[Reinicie.|]", "": "",
		"Confira " + other(Site) + ", ou " + other(Folder) + ".": "[Confira |][Um site ou sistema não abre|site][, ou |][Uma pasta de rede não abre|pasta][.|]",
		other(Busy):                        "[Um arquivo só abre para leitura, ou está em uso|ocupado]",
		"Escolha “Paisagem” e reinicie.":   "[Escolha “Paisagem” e reinicie.|]",
		"Diz “bloqueado, e não fecha":      "[Diz “bloqueado, e não fecha|]",
		"“a” e “b” e " + other(File) + "!": "[“a” e “b” e |][Não acho um arquivo|arquivo][!|]",
	} {
		if got := mostra(s); got != quer {
			t.Errorf("%q: %s, era %s", s, got, quer)
		}
	}
	// Toda dica que cita um problema cita um que existe, com o nome de agora.
	for _, s := range Symptoms {
		for _, e := range []Evidence{{OS: "windows"}, {OS: "darwin", CrashesOK: true, InUseOK: true}, {OS: "linux", Net: rede(nil), CrashesOK: true}} {
			e.Now = agora
			for _, d := range Judge(s.ID, e).Try {
				if strings.Contains(d, "Volte e escolha") {
					t.Errorf("%s: %q", s.ID, d)
				}
			}
		}
	}
}

// Todo problema está na tela, uma vez só, e a dica não vai no chamado.
func TestGruposEDicas(t *testing.T) {
	n := map[string]int{}
	for _, g := range Groups {
		for _, id := range g.IDs {
			if _, ok := ByID(id); !ok || g.Title == "" {
				t.Errorf("%s em %q", id, g.Title)
			}
			n[id]++
		}
	}
	for _, s := range Symptoms {
		if n[s.ID] != 1 {
			t.Errorf("%s: em %d grupos", s.ID, n[s.ID])
		}
	}
	r := Judge(Keyboard, Evidence{Now: agora, OS: "windows", Ease: ligado(ease.SlowKeys)})
	if s := r.Text(agora.Location()); !strings.Contains(s, "[problema] As teclas de filtragem estão ligadas") || strings.Contains(s, "com o mouse") {
		t.Errorf("o chamado: %s", s)
	}
}

// Cada recurso tem o que dizer, e o que a pessoa escreve acha o problema.
func TestPalavrasDoAtalhoSemQuerer(t *testing.T) {
	for _, f := range ease.Features {
		if w := easeWords[f]; w.title == "" || w.do == "" || w.state == "" {
			t.Errorf("%s: sem palavras", f)
		}
	}
	for busca, quer := range map[string]string{"meu teclado não faz o ç, troca as teclas": Keyboard, "os números não saem": Keyboard, "botão do mouse trocado": Keyboard, "a tela virou de cabeça para baixo": Looks, "ficou tudo em preto e branco": Looks,
		"sumiram os ícones": Looks, "letras muito grandes": Looks, "o computador está falando sozinho": Looks, "o projetor não aparece": Display, "a tela do projetor": Display} {
		l := Find(busca)
		if i := slices.IndexFunc(l, func(s Symptom) bool { return s.ID == quer }); i != 0 {
			t.Errorf("%q: %v", busca, l)
		}
	}
}
