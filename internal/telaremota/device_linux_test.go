package telaremota

import (
	"bytes"
	"errors"
	"image"
	"image/jpeg"
	"io"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/mutter"
	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/x11"
	"github.com/tasantiago/patchd/internal/x11/x11test"
)

// auxiliarLinux roda o tela-auxiliar inteiro contra um servidor X de verdade, e fala com ele como o agente.
func auxiliarLinux(t *testing.T, modo string) (h *HelperSource, fim chan error) {
	t.Helper()
	inR, inW := io.Pipe()
	outR, outW := io.Pipe()
	fim = make(chan error, 1)
	go func() {
		err := RunHelper([]string{"-por", "rui.lima", "-modo", modo, "-ate", time.Now().Add(time.Hour).UTC().Format(time.RFC3339)}, inR, outW)
		_ = outW.CloseWithError(io.EOF)
		_ = inR.CloseWithError(io.EOF)
		fim <- err
	}()
	h = NewHelperSource(inW, outR, inW.Close)
	t.Cleanup(func() { _ = h.Close() })
	return h, fim
}

func TestAuxiliarDoLinux(t *testing.T) {
	display, auth := x11test.Start(t, "1920x1080x24")
	t.Setenv("DISPLAY", display)
	t.Setenv("XAUTHORITY", auth)
	h, fim := auxiliarLinux(t, "controlar")
	f, err := h.Frame(t.Context(), 960)
	if err != nil || !f.Changed || f.W != 960 || f.H != 540 || f.ScreenW != 1920 || f.ScreenH != 1080 {
		t.Fatalf("%+v %v", f, err)
	}
	img, err := jpeg.Decode(bytes.NewReader(f.JPEG))
	if err != nil {
		t.Fatal(err)
	}
	// O botão Encerrar, em vermelho, no alto da imagem.
	botao := image.Rectangle{}
	for y := range 60 {
		for x := range 960 {
			if r, g, b, _ := img.At(x, y).RGBA(); r>>8 > 0x90 && g>>8 < 0x50 && b>>8 < 0x60 {
				botao = botao.Union(image.Rect(x, y, x+1, y+1))
			}
		}
	}
	if botao.Dx() < 30 {
		t.Fatalf("o aviso não aparece na imagem: %v", botao)
	}
	if f, err := h.Frame(t.Context(), 960); err != nil || f.Changed {
		t.Errorf("a tela parada: %+v %v", f.Changed, err)
	}
	for _, in := range []protocol.ScreenInput{{Kind: protocol.ScreenText, Text: "ação 1"}, {Kind: protocol.ScreenScroll, Delta: -2}, {Kind: protocol.ScreenClick, X: 30000, Y: 30000, Button: protocol.ScreenRight}, {Kind: protocol.ScreenKey, Key: "alt+tab"}} {
		if err := h.Input(t.Context(), in); err != nil {
			t.Errorf("%+v: %v", in, err)
		}
	}
	// Quem está na máquina clica em Encerrar.
	c := botao.Min.Add(botao.Size().Div(2)).Mul(2)
	if err := h.Input(t.Context(), protocol.ScreenInput{Kind: protocol.ScreenClick, X: c.X, Y: c.Y, Button: protocol.ScreenLeft}); err != nil {
		t.Fatal(err)
	}
	for i := 0; ; i++ {
		if _, err = h.Frame(t.Context(), 960); errors.Is(err, ErrEndedByUser) {
			break
		}
		if i > 100 {
			t.Fatalf("não encerrou: %v", err)
		}
		time.Sleep(20 * time.Millisecond)
	}
	if err := <-fim; err != nil {
		t.Errorf("o auxiliar: %v", err)
	}
}

func TestAuxiliarDoLinuxSoVer(t *testing.T) {
	display, auth := x11test.Start(t, "800x600x24")
	t.Setenv("DISPLAY", display)
	t.Setenv("XAUTHORITY", auth)
	h, _ := auxiliarLinux(t, "ver")
	if f, err := h.Frame(t.Context(), 0); err != nil || f.W != 800 {
		t.Fatalf("%+v %v", f, err)
	}
	if err := h.Input(t.Context(), protocol.ScreenInput{Kind: protocol.ScreenKey, Key: "enter"}); err == nil || !strings.Contains(err.Error(), "só para ver") {
		t.Errorf("só ver, e aceitou uma tecla: %v", err)
	}
	t.Setenv("XAUTHORITY", "/nao/existe")
	h, fim := auxiliarLinux(t, "ver")
	if err := <-fim; err == nil || !strings.Contains(err.Error(), "abrir a tela") {
		t.Errorf("sem o cookie: %v", err)
	}
	h.why = func() string { return "abrir a tela :0: recusada" }
	if _, err := h.Frame(t.Context(), 0); err == nil || err.Error() != "o auxiliar da tela parou: abrir a tela :0: recusada" {
		t.Errorf("o motivo se perdeu: %v", err)
	}
}

// Toda tecla que o painel oferece tem um código aqui, e a última do grupo é a que se aperta.
func TestTeclasDoLinux(t *testing.T) {
	mods := []x11.Keysym{x11.KeyControl, x11.KeyAlt, x11.KeyShift, x11.KeySuper}
	for _, k := range protocol.ScreenKeys {
		syms := xKeys[k]
		if len(syms) != strings.Count(k, "+")+1 {
			t.Errorf("%s: %x", k, syms)
			continue
		}
		for _, m := range syms[:len(syms)-1] {
			if !slices.Contains(mods, m) {
				t.Errorf("%s: %x não é um modificador", k, m)
			}
		}
	}
	for k := range xKeys {
		if !slices.Contains(protocol.ScreenKeys, k) {
			t.Errorf("%s não está na lista do protocolo", k)
		}
	}
}

func TestFimDoQueOAuxiliarDisse(t *testing.T) {
	d := &tail{}
	_, _ = d.Write(bytes.Repeat([]byte("x"), 5000))
	_, _ = d.Write([]byte("\numa linha\nabrir a tela :0: recusada\n"))
	if d.last() != "abrir a tela :0: recusada" || len(d.b) > 600 {
		t.Errorf("%q", d.last())
	}
}

// mesaFalsa é a sessão gráfica de uma pessoa, sem tela nenhuma.
type mesaFalsa struct {
	img     *image.RGBA
	erro    error
	cliques []image.Point
	teclas  int
}

func (m *mesaFalsa) Capture() (*image.RGBA, error) { return m.img, m.erro }
func (m *mesaFalsa) Click(p image.Point, _ bool, _ int) error {
	m.cliques = append(m.cliques, p)
	return nil
}
func (m *mesaFalsa) Scroll(int) error          { return nil }
func (m *mesaFalsa) Type(string) error         { return nil }
func (m *mesaFalsa) Press(...x11.Keysym) error { m.teclas++; return nil }
func (m *mesaFalsa) Close() error              { return nil }

// O que vale para qualquer sessão, X11 ou Wayland: o clique dentro da imagem, e quem encerrou.
func TestSessaoGraficaQualquer(t *testing.T) {
	m := &mesaFalsa{img: image.NewRGBA(image.Rect(0, 0, 800, 600))}
	d := &linuxDevice{desktop: m, ended: &atomic.Bool{}}
	clique := protocol.ScreenInput{Kind: protocol.ScreenClick, X: 9999, Y: 20, Button: protocol.ScreenLeft}
	if err := d.Input(clique); err == nil {
		t.Error("clique antes da primeira imagem")
	}
	if _, err := d.Capture(); err != nil {
		t.Fatal(err)
	}
	if err := d.Input(clique); err != nil || !slices.Equal(m.cliques, []image.Point{{X: 799, Y: 20}}) {
		t.Errorf("%v %v", m.cliques, err)
	}
	for k := range xKeys {
		if err := d.Input(protocol.ScreenInput{Kind: protocol.ScreenKey, Key: k}); err != nil {
			t.Errorf("%s: %v", k, err)
		}
	}
	if m.teclas != len(xKeys) {
		t.Errorf("%d teclas de %d", m.teclas, len(xKeys))
	}
	// Bloquear a tela não é a pessoa encerrando; parar pela barra do GNOME é.
	m.erro = mutter.ErrLocked
	if _, err := d.Capture(); !errors.Is(err, mutter.ErrLocked) || errors.Is(err, ErrEndedByUser) {
		t.Errorf("bloqueada: %v", err)
	}
	m.erro = mutter.ErrStopped
	if _, err := d.Capture(); !errors.Is(err, ErrEndedByUser) {
		t.Errorf("parada pela barra: %v", err)
	}
	d.ended.Store(true)
	if _, err := d.Capture(); !errors.Is(err, ErrEndedByUser) {
		t.Errorf("parada pelo aviso: %v", err)
	}
	if err := d.Input(clique); !errors.Is(err, ErrEndedByUser) {
		t.Errorf("entrada depois do fim: %v", err)
	}
}
