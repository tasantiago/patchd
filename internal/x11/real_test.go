package x11

import (
	"errors"
	"image"
	"image/color"
	"strings"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/x11/x11test"
)

// Com um servidor X de verdade (x11test).

type tela struct{ display, auth string }

func abreServidor(t *testing.T, tamanho string) tela {
	t.Helper()
	display, auth := x11test.Start(t, tamanho)
	return tela{display, auth}
}

func (s tela) abre(t *testing.T) *Conn {
	t.Helper()
	x, err := Dial(s.display, s.auth)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = x.Close() })
	return x
}

// alvo é um programa qualquer da pessoa: uma janela que ouve o teclado e o mouse.
type alvo struct {
	x *Conn
	k *Conn // para perguntar do teclado sem perder os eventos da outra
}

func (s tela) alvo(t *testing.T, em image.Rectangle) *alvo {
	t.Helper()
	x := s.abre(t)
	w := x.newID()
	var b body
	b.u32(w, x.s.root)
	b.i16(em.Min.X, em.Min.Y, em.Dx(), em.Dy(), 0)
	b.u16(1)
	b.u32(0, 1<<1|1<<11, 0x3366cc, 1|1<<2) // cor de fundo; teclas e botões
	erro := x.send(opCreateWindow, 0, b)
	b = nil
	b.u32(w)
	if erro == nil {
		erro = x.send(opMapWindow, 0, b)
	}
	if erro == nil {
		erro = x.sync()
	}
	const setInputFocus = 42
	b = nil
	b.u32(w, 0)
	if erro == nil {
		erro = x.send(setInputFocus, 1, b)
	}
	if erro = firstErr(erro, x.sync()); erro != nil {
		t.Fatal(erro)
	}
	return &alvo{x, s.abre(t)}
}

func firstErr(a, b error) error {
	if a != nil {
		return a
	}
	return b
}

// lido é o que a janela recebeu: as letras, como o servidor as diz naquela hora, e os cliques.
func (a *alvo) lido(t *testing.T, quantos int, faz func() error) (texto string, cliques []image.Point) {
	t.Helper()
	fez := make(chan error, 1)
	go func() { fez <- faz() }() // ao mesmo tempo, como um programa de verdade
	defer func() {
		if err := <-fez; err != nil {
			t.Error(err)
		}
	}()
	for n := 0; n < quantos; {
		_ = a.x.c.SetReadDeadline(time.Now().Add(5 * time.Second))
		p, err := a.x.packet()
		if err != nil {
			t.Fatalf("depois de %q e %v: %v", texto, cliques, err)
		}
		switch p[0] & 0x7f {
		case buttonPress:
			cliques = append(cliques, image.Pt(int(le.Uint16(p[24:])), int(le.Uint16(p[26:]))))
			n++
		case keyPress:
			k, err := a.k.keyboard()
			if err != nil {
				t.Fatal(err)
			}
			linha, nivel := k.row(int(p[1]-k.min)), int(le.Uint16(p[28:])&1)
			if g := int(le.Uint16(p[28:]) >> 13 & 3); g > 0 && len(linha) > g*2+1 && linha[g*2] != 0 {
				nivel += g * 2
			}
			switch s := linha[nivel]; {
			case s > 0x01000000:
				texto += string(rune(s - 0x01000000))
				n++
			case s >= 0xff00: // Shift, Control, Enter: não é letra
				if s == KeyReturn {
					texto += "⏎"
					n++
				}
			default:
				if le.Uint16(p[28:])&4 != 0 {
					texto += "^"
				}
				texto += string(rune(s))
				n++
			}
		}
	}
	return texto, cliques
}

func TestTelaDeVerdade(t *testing.T) {
	s := abreServidor(t, "1280x720x24")
	if _, err := Dial(s.display, "/nao/existe"); err == nil {
		t.Error("abriu sem o cookie")
	}
	x := s.abre(t)
	em := image.Rect(100, 200, 500, 400)
	a := s.alvo(t, em)

	monitor, err := x.Primary()
	if err != nil || monitor != image.Rect(0, 0, 1280, 720) {
		t.Fatalf("o monitor: %v %v", monitor, err)
	}
	img, err := x.Capture(monitor)
	if err != nil || img.Rect != monitor {
		t.Fatal(img, err)
	}
	if c := img.RGBAAt(120, 220); c != (color.RGBA{0x33, 0x66, 0xcc, 0xff}) {
		t.Errorf("a cor da janela: %v", c)
	}
	if c := img.RGBAAt(120, 180); c == (color.RGBA{0x33, 0x66, 0xcc, 0xff}) {
		t.Error("a janela saiu do lugar")
	}
	parte, err := x.Capture(image.Rect(110, 210, 130, 220))
	if err != nil || parte.Rect.Dx() != 20 || parte.RGBAAt(0, 0) != (color.RGBA{0x33, 0x66, 0xcc, 0xff}) {
		t.Errorf("um pedaço: %v", err)
	}
	if _, err := x.Capture(image.Rect(0, 0, 5000, 5000)); err == nil || !strings.Contains(err.Error(), "copiar a tela") {
		t.Errorf("fora da tela: %v", err)
	}

	if _, c := a.lido(t, 2, func() error { return x.Click(image.Pt(150, 250), ButtonLeft, 2) }); c[0] != image.Pt(50, 50) || c[1] != c[0] {
		t.Errorf("o duplo: %v", c)
	}
	if _, c := a.lido(t, 3, func() error { return x.Scroll(-3) }); len(c) != 3 {
		t.Errorf("a roda: %v", c)
	}

	// As letras que o teclado tem, as que não tem, e mais letras diferentes do que teclas emprestadas de uma vez.
	k := x.Keys()
	for _, texto := range []string{"Senha-1 a%B", "Ação à força: ÇÃÕÉÍÓÚâêô ñ € → 日本", "àèìòùäëïöüÿ", strings.Repeat("αβγδεζηθικλμνξοπρστυφχψω", 2)} {
		if lido, _ := a.lido(t, len([]rune(texto)), func() error { return k.Type(texto) }); lido != texto {
			t.Errorf("digitou %q; quero %q", lido, texto)
		}
	}
	if lido, _ := a.lido(t, 2, func() error { return firstErr(k.Press(KeyControl, 'c'), k.Press(KeyReturn)) }); lido != "^c⏎" {
		t.Errorf("teclas: %q", lido)
	}
	antes, _ := x.keyboard()
	if err := k.Restore(); err != nil {
		t.Fatal(err)
	}
	if depois, err := x.keyboard(); err != nil || len(depois.free()) <= len(antes.free()) {
		t.Errorf("as teclas emprestadas não voltaram: %d, eram %d; %v", len(depois.free()), len(antes.free()), err)
	}
}

// Quem usa dois idiomas no teclado: com o segundo ligado, a mesma tecla escreve outra letra. E com o Caps Lock ligado, a maiúscula continua
// sendo a que se pediu.
func TestDigitarComOutraDisposicaoECapsLock(t *testing.T) {
	s := abreServidor(t, "640x480x24")
	x := s.abre(t)
	kb, err := x.keyboard()
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range "abc" { // a segunda disposição, em cirílico
		code, _, _ := kb.find(Keysym(r))
		var b body
		b.u8(code, 4, 0, 0)
		b.u32(uint32(r), uint32(r-32), uint32(KeysymOf(r-'a'+'а')), uint32(KeysymOf(r-'a'+'А')))
		if err := x.send(opChangeKeyMapping, 1, b); err != nil {
			t.Fatal(err)
		}
	}
	if err := x.sync(); err != nil {
		t.Fatal(err)
	}
	var versao body
	versao.u16(1, 0)
	xkb, err := x.extension("XKEYBOARD", versao)
	if err != nil || xkb == 0 {
		t.Skip("sem o XKB:", err)
	}
	trava := func(caps, grupo byte) {
		t.Helper()
		const latchLockState, teclado, lockMask = 5, 0x100, 2
		var b body
		b.u16(teclado)
		b.u8(lockMask, caps*lockMask, 1, grupo, 0, 0, 0, 0)
		b.u16(0)
		if err := firstErr(x.send(xkb, latchLockState, b), x.sync()); err != nil {
			t.Fatal(err)
		}
		if k, err := x.keyboard(); err != nil || k.group != int(grupo) || k.caps != (caps == 1) {
			t.Fatalf("o teclado: grupo %d, caps %v, %v", k.group, k.caps, err)
		}
	}
	a := s.alvo(t, image.Rect(0, 0, 200, 200))
	k := x.Keys()
	trava(0, 1)
	for _, texto := range []string{"abC", "bac"} {
		if lido, _ := a.lido(t, 3, func() error { return k.Type(texto) }); lido != texto {
			t.Errorf("com a segunda disposição: %q; quero %q", lido, texto)
		}
	}
	trava(1, 0)
	if lido, _ := a.lido(t, 3, func() error { return k.Type("aBc") }); lido != "aBc" {
		t.Errorf("com o Caps Lock: %q", lido)
	}
	if kb, err := x.keyboard(); err != nil || !kb.caps {
		t.Errorf("o Caps Lock da pessoa não voltou: %v", err)
	}
}

// Trocar a disposição refaz o mapa inteiro do teclado, e as teclas emprestadas para o texto anterior ficam vazias. A pessoa, a área de trabalho ou
// um teclado que se liga fazem isso no meio da sessão.
func TestDigitarDepoisDeTrocarADisposicao(t *testing.T) {
	s := abreServidor(t, "640x480x24")
	x := s.abre(t)
	a := s.alvo(t, image.Rect(0, 0, 200, 200))
	k := x.Keys()
	const texto = "Ação à distância: ç ñ € 100% ÀÉÎÕÜ «ok» [a]{b} ~^`\"'´¨ ẽ ő – “x” ≥ 😀"
	for _, d := range [][]string{{"br"}, {"us", "-variant", "intl"}, {"us,br"}, {"br"}, {"br"}} {
		x11test.Layout(t, s.display, append([]string{"-layout"}, d...)...)
		if lido, _ := a.lido(t, len([]rune(texto)), func() error { return k.Type(texto) }); lido != texto {
			t.Errorf("com %v: %q", d, lido)
		}
	}
	// E no fim, com o teclado trocado, só se devolve o que ainda é emprestado: as teclas da pessoa ficam como estão.
	if err := k.Restore(); err != nil {
		t.Fatal(err)
	}
	depois, err := x.keyboard()
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range "aç10" {
		if _, _, ok := depois.find(KeysymOf(r)); !ok {
			t.Errorf("a pessoa ficou sem o %c", r)
		}
	}
}

// O mapa do teclado, com duas disposições de verdade.
func TestDisposicaoDeVerdade(t *testing.T) {
	s := abreServidor(t, "640x480x24")
	x := s.abre(t)
	x11test.Layout(t, s.display, "-layout", "us,br")
	us, err1 := x.Layout(0)
	br, err2 := x.Layout(1)
	if err := errors.Join(err1, err2); err != nil {
		t.Fatal(err)
	}
	const til, circunflexo, cedilha = 0xfe53, 0xfe52, 'ç'
	if _, ok := us[til]; ok || us['a'] != 0 || us['A'] != 1 || us['['] != 0 {
		t.Errorf("a americana: %v", us)
	}
	if n, ok := br[til]; !ok || n != 0 || br[circunflexo] != 1 || br['~'] != 2 || br['`'] != 3 || br['A'] != 1 {
		t.Errorf("a brasileira: %v", br)
	}
	if _, ok := br[cedilha]; !ok {
		t.Error("a brasileira, sem o ç")
	}
}

func TestAvisoNaTela(t *testing.T) {
	s := abreServidor(t, "1366x768x24")
	fechou := make(chan bool, 2)
	aviso := s.abre(t)
	if err := aviso.Notice("patchd: rui.lima está vendo e controlando a sua tela, até as 15:04.", "Encerrar", func() { fechou <- true }); err != nil {
		t.Fatal(err)
	}
	x := s.abre(t)
	acha := func() (r image.Rectangle) { // o botão, pela cor
		img, err := x.Capture(image.Rect(0, 0, 1366, 768))
		if err != nil {
			t.Fatal(err)
		}
		for y := range 100 {
			for i := range 1366 {
				if img.RGBAAt(i, y) == noticeButton {
					r = r.Union(image.Rect(i, y, i+1, y+1))
				}
			}
		}
		return r
	}
	botao := acha()
	if botao.Dx() < 40 || botao.Dy() < 10 || botao.Max.X > 1366 {
		t.Fatalf("o botão: %v", botao)
	}
	// Uma janela por cima: o aviso volta para a frente.
	s.alvo(t, image.Rect(0, 0, 1366, 300))
	for i := 0; acha().Empty(); i++ {
		if i > 50 {
			t.Fatal("o aviso ficou escondido")
		}
		time.Sleep(50 * time.Millisecond)
	}
	fora := image.Pt(botao.Min.X-40, (botao.Min.Y+botao.Max.Y)/2)
	if err := x.Click(fora, ButtonLeft, 1); err != nil {
		t.Fatal(err)
	}
	select {
	case <-fechou:
		t.Fatal("um clique no texto encerrou")
	case <-time.After(200 * time.Millisecond):
	}
	if err := x.Click(botao.Min.Add(botao.Size().Div(2)), ButtonLeft, 1); err != nil {
		t.Fatal(err)
	}
	select {
	case <-fechou:
	case <-time.After(5 * time.Second):
		t.Fatal("o botão não encerra")
	}
}

// Uma tela de 16 bits por ponto, como a de algumas sessões remotas.
func TestTelaDe16Bits(t *testing.T) {
	s := abreServidor(t, "640x480x16")
	aviso := s.abre(t)
	if err := aviso.Notice("Um texto que não cabe numa tela pequena, e por isso é cortado antes do botão, que precisa aparecer inteiro.", "Encerrar", func() {}); err != nil {
		t.Fatal(err)
	}
	img, err := s.abre(t).Capture(image.Rect(0, 0, 640, 480))
	if err != nil {
		t.Fatal(err)
	}
	botao := 0
	for i := range 640 {
		if c := img.RGBAAt(i, 6); c.R > 0xa0 && c.R < 0xc0 && c.G < 0x40 && c.B < 0x50 {
			botao++
		}
	}
	if botao < 40 {
		t.Errorf("o botão tem %d pontos de largura", botao)
	}
}
