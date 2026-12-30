package chatwin

import (
	"math"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/protocol"
)

func TestQuandoChamarAPessoa(t *testing.T) {
	inicio := time.Date(2026, 12, 30, 9, 0, 0, 0, time.UTC)
	type passo struct {
		seg     int
		ultima  int64
		chamou  int
		parada  time.Duration // sem teclado nem mouse
		percebe bool          // depois do passo
		quer    Level
		cartoes bool
	}
	for nome, passos := range map[string][]passo{
		"sem perceber, chama de novo três vezes e para": {
			{0, 1, 0, 0, false, Strong, true}, {10, 1, 0, 0, false, Quiet, true}, {25, 1, 0, 0, false, Strong, true},
			{60, 1, 0, 0, false, Quiet, true}, {85, 1, 0, 0, false, Strong, true}, {205, 1, 0, 0, false, Strong, true},
			{400, 1, 0, 0, false, Quiet, true}, {900, 1, 0, 0, false, Quiet, true}},
		"percebeu: não chama mais": {
			{0, 1, 0, 0, true, Strong, true}, {30, 1, 0, 0, false, Quiet, false}, {300, 1, 0, 0, false, Quiet, false}},
		"na conversa, a mensagem nova só toca": {
			{0, 1, 0, 0, true, Strong, true}, {20, 2, 0, 0, false, Soft, false}, {45, 2, 0, 0, false, Strong, true}},
		"voltou ao trabalho, e a mensagem nova chama em todos os monitores": {
			{0, 1, 0, 0, true, Strong, true}, {120, 2, 0, 0, false, Strong, true}},
		"longe da mesa: chama quando volta": {
			{0, 1, 0, 10 * time.Minute, false, Strong, true}, {25, 1, 0, 10 * time.Minute, false, Quiet, true},
			{600, 1, 0, 20 * time.Minute, false, Quiet, true}, {700, 1, 0, time.Second, false, Strong, true}, {725, 1, 0, 0, false, Strong, true}},
		"o técnico chama a atenção de quem já tinha percebido": {
			{0, 1, 0, 0, true, Strong, true}, {5, 1, 0, 0, false, Quiet, false}, {6, 1, 1, 0, false, Strong, true}, {7, 1, 1, 0, true, Quiet, true}, {40, 1, 1, 0, false, Quiet, false}},
		"nada da TI ainda": {{0, 0, 0, 0, false, Quiet, false}},
	} {
		var a Attention
		for i, p := range passos {
			agora := inicio.Add(time.Duration(p.seg) * time.Second)
			if l := a.Step(Now{At: agora, Last: p.ultima, Nudges: p.chamou, Idle: p.parada}); l != p.quer || a.Cards() != p.cartoes {
				t.Errorf("%s, passo %d: %d, cartões %v", nome, i, l, a.Cards())
			}
			if p.percebe {
				a.Touch(agora)
			}
		}
	}
}

func TestLugarEmCadaMonitor(t *testing.T) {
	esquerda := Monitor{Handle: 1, Bounds: Rect{-1920, 0, 0, 1080}, Work: Rect{-1920, 0, 0, 1040}, DPI: 96}
	principal := Monitor{Handle: 2, Bounds: Rect{0, 0, 3840, 2160}, Work: Rect{0, 0, 3840, 2080}, DPI: 192}
	pequena := Monitor{Handle: 3, Bounds: Rect{3840, 0, 4640, 480}, Work: Rect{3840, 0, 4640, 440}, DPI: 96}
	if r := esquerda.Corner(392, 580); r != (Rect{-406, 446, -14, 1026}) {
		t.Errorf("à esquerda do principal, os números são negativos: %+v", r)
	}
	if r := principal.Corner(392, 580); r != (Rect{3028, 892, 3812, 2052}) {
		t.Errorf("com zoom de 200%%, o dobro: %+v", r)
	}
	if r := pequena.Corner(392, 580); r.Y0 != 14 || r.Y1 != 426 || r.W() != 392 {
		t.Errorf("na tela baixa, encolhe: %+v", r)
	}
	for _, m := range []Monitor{esquerda, principal, pequena} {
		dentro := Rect{m.Work.X1 - 50, m.Work.Y1 - 50, m.Work.X1 + 300, m.Work.Y1 + 300}
		if r := m.Keep(dentro); r.X1 != m.Work.X1 || r.Y1 != m.Work.Y1 || r.W() != 350 {
			t.Errorf("empurrar para dentro: %+v em %+v", r, m.Work)
		}
		for i, s := range m.Strips(26) {
			if s.W() <= 0 || s.H() <= 0 || s.X0 < m.Bounds.X0 || s.Y0 < m.Bounds.Y0 || s.X1 > m.Bounds.X1 || s.Y1 > m.Bounds.Y1 {
				t.Errorf("faixa %d fora do monitor: %+v", i, s)
			}
		}
	}
	todas := []Monitor{esquerda, principal, pequena}
	if l := others(todas, 2); len(l) != 2 || l[0].Handle != 1 || l[1].Handle != 3 {
		t.Errorf("os outros: %+v", l)
	}
	if m, ok := monitorOf(todas, 99); !ok || m.Handle != 1 {
		t.Error("o monitor que sumiu dá lugar ao primeiro")
	}
	if _, ok := monitorOf(nil, 1); ok {
		t.Error("sem monitor nenhum")
	}
	if (Monitor{DPI: 0}).px(100) != 100 {
		t.Error("sem saber o zoom, 100%")
	}
}

func TestDesenho(t *testing.T) {
	c := NewCanvas(40, 40)
	c.Clear(0xffffff)
	c.Fill(Box{0, 0, 40, 40}, All(20), 0x102030, 1)
	if c.Pix[20*40+20] != 0xff102030 || c.Pix[0] != 0xffffffff {
		t.Errorf("o círculo: %x no meio, %x no canto", c.Pix[20*40+20], c.Pix[0])
	}
	if borda := c.Pix[6*40+6]; borda == 0xff102030 || borda == 0xffffffff {
		t.Logf("a borda pode ser lisa noutro ponto: %x", borda)
	}
	meio := 0
	for _, p := range c.Pix {
		if p != 0xff102030 && p != 0xffffffff {
			meio++
		}
	}
	if meio < 40 {
		t.Errorf("a borda deveria ser lisa: %d pixels no meio do caminho", meio)
	}

	// O cartão recortado: opaco dentro, sombra em volta, nada na ponta.
	c = NewCanvas(80, 60)
	c.Clear(0xff0000)
	c.Cutout(Box{16, 16, 64, 44}, All(8), 12, .4)
	alpha := func(x, y int) uint32 { return c.Pix[y*80+x] >> 24 }
	if c.Pix[30*80+40] != 0xffff0000 || alpha(0, 0) != 0 || alpha(40, 48) == 0 || alpha(40, 48) > 110 {
		t.Errorf("recorte: %x %d %d", c.Pix[30*80+40], alpha(0, 0), alpha(40, 48))
	}
	for i, p := range c.Pix { // a cor já vem multiplicada pela opacidade: maior que ela, o Windows desenha lixo
		if a := p >> 24; p>>16&255 > a || p>>8&255 > a || p&255 > a {
			t.Fatalf("pixel %d: %x", i, p)
		}
	}
	for edge, ponto := range [4][2]int{{10, 0}, {29, 10}, {10, 29}, {0, 10}} {
		g := NewCanvas(30, 30)
		g.Glow(edge, 0xff8a1f)
		longe := [4][2]int{{10, 29}, {0, 10}, {10, 0}, {29, 10}}[edge]
		if g.Pix[ponto[1]*30+ponto[0]]>>24 < 200 || g.Pix[longe[1]*30+longe[0]]>>24 > 5 {
			t.Errorf("a faixa %d não acende na borda da tela", edge)
		}
	}
	NewCanvas(0, -3).Fill(Box{-5, -5, 5, 5}, All(3), 0, 1) // fora da imagem, não quebra
}

func TestTextosDaJanela(t *testing.T) {
	for nome, quer := range map[string]string{"ana.souza": "AS", `EXEMPLO\bruno.lima`: "BL", "Carla Dias Prado": "CP", "davi": "DA", "e": "E", "": "TI", "...": "TI",
		"fabio@exemplo.local": "FA", "ícaro.é": "ÍÉ"} {
		if s := initials(nome); s != quer {
			t.Errorf("%q: %q", nome, s)
		}
	}
	v := View{By: "ana.souza", Brand: "Central", Lines: []Line{{ID: 1, From: IT, Text: "Bom\ndia"}, {ID: 2, From: Note, Text: "aviso"}, {ID: 3, From: Me, Text: "oi"}}}
	if id, s := v.lastIT(); id != 2 || s != "aviso" {
		t.Errorf("a última que chama: %d %q", id, s)
	}
	if !v.answered() || (View{Lines: v.Lines[:2]}).answered() {
		t.Error("as respostas prontas saem quando a pessoa escreve")
	}
	if s := v.transcript(); s != "ana.souza, da TI: Bom\ndia\r\naviso\r\nVocê: oi\r\n" {
		t.Errorf("para o leitor de tela: %q", s)
	}
	if s, warn := v.safety(); warn || s != "A TI nunca pede a sua senha." {
		t.Error(s)
	}
	for quer, w := range map[string]View{"Equipe de TI": {}, "Equipe de TI · Central": v, "Sem contato com o servidor. Tentando de novo…": {Brand: "Central", Lost: true},
		"Conversa encerrada": {Lost: true, Ended: "Você encerrou a conversa."}} {
		if s := w.status(); s != quer {
			t.Errorf("situação: %q, e não %q", s, quer)
		}
	}
	if s := oneLine(" a\n\tb  c "); s != "a b c" {
		t.Errorf("no cartão, uma linha: %q", s)
	}
	for _, s := range quick {
		if protocol.CheckTalkText(s) != nil {
			t.Errorf("o servidor recusaria a resposta pronta %q", s)
		}
	}
	v.Ask = Ask{By: "ana.souza", What: "ver a sua tela"}
	if _, warn := v.safety(); !warn {
		t.Error("com o pedido da tela, a janela diz onde responder")
	}
}

// As letras têm de ser legíveis nos dois temas: 4,5 de contraste, como na Central.
func TestContrasteDasCores(t *testing.T) {
	lum := func(c Color) float64 {
		r, g, b := c.rgb()
		f := func(v float64) float64 {
			if v /= 255; v <= .03928 {
				return v / 12.92
			}
			return math.Pow((v+.055)/1.055, 2.4)
		}
		return .2126*f(r) + .7152*f(g) + .0722*f(b)
	}
	for nome, th := range map[string]Theme{"claro": light, "escuro": dark} {
		for par, c := range map[string][2]Color{"texto": {th.Text, th.Panel}, "da TI": {th.TheirsText, th.Theirs}, "da pessoa": {th.MineText, th.Mine}, "miúdo": {th.Muted, th.Back},
			"miúdo no cartão": {th.Muted, th.Panel}, "cabeçalho": {th.HeadText, th.Head}, "embaixo do nome": {th.HeadMuted, th.Head}, "lembrete": {th.SafeText, th.Safe},
			"pedido da tela": {th.WarnText, th.Warn}, "botão": {th.AccentText, th.Accent}} {
			a, b := lum(c[0]), lum(c[1])
			if r := (max(a, b) + .05) / (min(a, b) + .05); r < 4.5 {
				t.Errorf("%s, %s: contraste %.2f", nome, par, r)
			}
		}
	}
}
