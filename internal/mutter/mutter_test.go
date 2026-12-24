package mutter

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	"image/color"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/godbus/dbus/v5"
	"github.com/godbus/dbus/v5/prop"

	"github.com/tasantiago/patchd/internal/x11"
)

// O programa dos testes faz também o papel do gst-launch: diz o tamanho e escreve duas imagens, a segunda de outro tamanho.
func TestMain(m *testing.M) {
	switch os.Getenv("PATCHD_TESTE_GST") {
	case "":
		os.Exit(m.Run())
	case "erro":
		fmt.Fprintln(os.Stderr, "Setting pipeline to PAUSED ...\nWARNING: erroneous pipeline: no element \"pipewiresrc\"")
		os.Exit(1)
	}
	if marca := os.Getenv("PATCHD_TESTE_GST_MUDO"); marca != "" { // na primeira vez, a ligação não se completa
		if f, err := os.OpenFile(marca, os.O_CREATE|os.O_EXCL, 0o600); err == nil {
			_ = f.Close()
			time.Sleep(time.Minute)
		}
	}
	if !slices.Contains(os.Args, "path=42") {
		fmt.Fprintln(os.Stderr, "não é a imagem que o GNOME ofereceu")
		os.Exit(1)
	}
	out := os.NewFile(3, "imagens")
	mostra := func(w, h int, ponto ...byte) {
		_, _ = fmt.Fprintf(out, "\r\n--quadro\r\nContent-Type: video/x-raw\r\nContent-Length: %d\r\n\r\n", w*h*4)
		_, _ = out.Write(bytes.Repeat(ponto, w*h))
		fmt.Printf("/GstPipeline:pipeline0/GstCapsFilter:quadro.GstPad:src: caps = video/x-raw, format=(string)BGRx, width=(int)%d, height=(int)%d, framerate=(fraction)0/1\n", w, h)
	}
	mostra(4, 2, 1, 2, 3, 0)
	time.Sleep(400 * time.Millisecond)
	mostra(6, 3, 10, 20, 30, 0)
	time.Sleep(time.Minute)
}

// gnomeFalso atende, num barramento só do teste, o que o GNOME atende, e anota o que lhe pedem.
type gnomeFalso struct {
	bus *dbus.Conn

	mu       sync.Mutex
	pedidos  []string
	bloqueou bool
}

const (
	sessaoFalsa = dbus.ObjectPath("/org/gnome/Mutter/RemoteDesktop/Session/u1")
	imagemFalsa = dbus.ObjectPath("/org/gnome/Mutter/ScreenCast/Stream/u3")
)

func (g *gnomeFalso) anota(f string, a ...any) *dbus.Error {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.pedidos = append(g.pedidos, fmt.Sprintf(f, a...))
	return nil
}

func (g *gnomeFalso) tira() []string {
	g.mu.Lock()
	defer g.mu.Unlock()
	l := g.pedidos
	g.pedidos = nil
	return l
}

func (g *gnomeFalso) encerra(t *testing.T) {
	t.Helper()
	if err := g.bus.Emit(sessaoFalsa, remoteName+".Session.Closed"); err != nil {
		t.Fatal(err)
	}
}

func novoGNOME(t *testing.T) *gnomeFalso {
	t.Helper()
	bin, err := exec.LookPath("dbus-daemon")
	if err != nil {
		t.Skip("sem o dbus-daemon")
	}
	cmd := exec.Command(bin, "--session", "--nofork", "--print-address")
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Skip("o dbus-daemon não abriu:", err)
	}
	t.Cleanup(func() { _ = cmd.Process.Kill(); _ = cmd.Wait() })
	end, err := bufio.NewReader(out).ReadString('\n')
	if err != nil {
		t.Skip("o dbus-daemon não abriu:", err)
	}
	t.Setenv("DBUS_SESSION_BUS_ADDRESS", strings.TrimSpace(end))
	g := &gnomeFalso{}
	if g.bus, err = dbus.ConnectSessionBus(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = g.bus.Close() })
	exporta := func(path dbus.ObjectPath, iface string, m map[string]any) {
		t.Helper()
		if err := g.bus.ExportMethodTable(m, path, iface); err != nil {
			t.Fatal(err)
		}
	}
	exporta(remotePath, remoteName, map[string]any{"CreateSession": func() (dbus.ObjectPath, *dbus.Error) { return sessaoFalsa, nil }})
	if _, err := prop.Export(g.bus, sessaoFalsa, prop.Map{remoteName + ".Session": {"SessionId": {Value: "a-sessao"}}}); err != nil {
		t.Fatal(err)
	}
	exporta(sessaoFalsa, remoteName+".Session", map[string]any{
		"Start": func() *dbus.Error {
			go func() { _ = g.bus.Emit(imagemFalsa, castName+".Stream.PipeWireStreamAdded", uint32(42)) }()
			return nil
		},
		"Stop":                        func() *dbus.Error { return g.anota("fim") },
		"NotifyPointerMotionAbsolute": func(s string, x, y float64) *dbus.Error { return g.anota("%s %v,%v", s[len(s)-2:], x, y) },
		"NotifyPointerMotionRelative": func(x, y float64) *dbus.Error { return g.anota("anda %v,%v", x, y) },
		"NotifyPointerButton":         func(b int32, on bool) *dbus.Error { return g.anota("botão %#x %v", b, on) },
		"NotifyPointerAxisDiscrete":   func(axis uint32, n int32) *dbus.Error { return g.anota("roda %d %d", axis, n) },
		"NotifyKeyboardKeysym": func(k uint32, on bool) *dbus.Error {
			return g.anota("%s%x", map[bool]string{true: "+", false: "-"}[on], k)
		},
	})
	const cast = dbus.ObjectPath("/org/gnome/Mutter/ScreenCast/Session/u2")
	exporta(castPath, castName, map[string]any{"CreateSession": func(o map[string]dbus.Variant) (dbus.ObjectPath, *dbus.Error) {
		if o["remote-desktop-session-id"].Value() != "a-sessao" {
			return "/", dbus.MakeFailedError(errors.New("a imagem não é da sessão do mouse"))
		}
		return cast, nil
	}})
	exporta(cast, castName+".Session", map[string]any{"RecordMonitor": func(monitor string, o map[string]dbus.Variant) (dbus.ObjectPath, *dbus.Error) {
		if monitor != "" || o["cursor-mode"].Value() != uint32(1) {
			return "/", dbus.MakeFailedError(errors.New("não é o monitor principal com o ponteiro"))
		}
		return imagemFalsa, nil
	}})
	exporta("/org/gnome/ScreenSaver", "org.gnome.ScreenSaver", map[string]any{"GetActive": func() (bool, *dbus.Error) {
		g.mu.Lock()
		defer g.mu.Unlock()
		return g.bloqueou, nil
	}})
	for _, nome := range []string{remoteName, castName, "org.gnome.ScreenSaver"} {
		if r, err := g.bus.RequestName(nome, dbus.NameFlagDoNotQueue); err != nil || r != dbus.RequestNameReplyPrimaryOwner {
			t.Fatal(nome, r, err)
		}
	}
	t.Setenv("PATCHD_TESTE_GST", "imagens")
	antes := gstPath
	gstPath = os.Args[0]
	t.Cleanup(func() { gstPath = antes })
	return g
}

func abre(t *testing.T) *Screen {
	t.Helper()
	s, err := Open(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	return s
}

func TestTelaDoGNOME(t *testing.T) {
	g := novoGNOME(t)
	s := abre(t)
	img, err := s.Capture()
	if err != nil || img.Rect != image.Rect(0, 0, 4, 2) || img.At(3, 1) != (color.RGBA{3, 2, 1, 255}) {
		t.Fatalf("a primeira imagem: %v %v", img, err)
	}
	for fim := time.Now().Add(10 * time.Second); img.Rect.Dx() == 4 && time.Now().Before(fim); time.Sleep(20 * time.Millisecond) {
		if img, err = s.Capture(); err != nil {
			t.Fatal(err)
		}
	}
	if img.Rect != image.Rect(0, 0, 6, 3) || img.At(5, 2) != (color.RGBA{30, 20, 10, 255}) {
		t.Errorf("a segunda imagem, de outro tamanho: %v", img)
	}

	// O primeiro clique e a primeira tecla de uma sessão pagam o de graça; os outros, não.
	pede := func(nome string, erro error, quer ...string) {
		t.Helper()
		if l := g.tira(); erro != nil || !slices.Equal(l, quer) {
			t.Errorf("%s: %q; quero %q (%v)", nome, l, quer, erro)
		}
	}
	pede("clique", s.Click(image.Pt(5, 2), false, 1), "u3 4,2", "u3 5,2", "botão 0x110 true", "botão 0x110 false")
	pede("duplo", s.Click(image.Pt(1, 0), false, 2), "u3 1,0", "botão 0x110 true", "botão 0x110 false", "botão 0x110 true", "botão 0x110 false")
	pede("direito", s.Click(image.Pt(1, 1), true, 1), "u3 1,1", "botão 0x111 true", "botão 0x111 false")
	pede("rolar para cima", s.Scroll(3), "roda 0 -3")
	pede("Ctrl+C", s.Press(x11.KeyControl, 'c'), "+ffe1", "-ffe1", "+ffe3", "+63", "-63", "-ffe3")
	s.layout = func(context.Context) map[x11.Keysym]int { return map[x11.Keysym]int{'a': 0, 0xfe53: 0} }
	pede("texto", s.Type("ã"), "+fe53", "-fe53", "+61", "-61")
}

func TestPrimeiraRolagem(t *testing.T) {
	g := novoGNOME(t)
	s := abre(t)
	if err := s.Scroll(-1); err != nil {
		t.Fatal(err)
	}
	if l := g.tira(); !slices.Equal(l, []string{"anda 1,0", "anda -1,0", "roda 0 1"}) {
		t.Errorf("%q", l)
	}
}

// Quando o GNOME encerra: pela barra, foi a pessoa; com a tela bloqueada, não.
func TestGNOMEEncerra(t *testing.T) {
	for _, c := range []struct {
		bloqueou bool
		quer     error
	}{{false, ErrStopped}, {true, ErrLocked}} {
		t.Run(fmt.Sprint(c.bloqueou), func(t *testing.T) {
			g := novoGNOME(t)
			g.bloqueou = c.bloqueou
			s := abre(t)
			if _, err := s.Capture(); err != nil {
				t.Fatal(err)
			}
			g.encerra(t)
			var err error
			for fim := time.Now().Add(10 * time.Second); err == nil && time.Now().Before(fim); time.Sleep(20 * time.Millisecond) {
				_, err = s.Capture()
			}
			if !errors.Is(err, c.quer) {
				t.Errorf("%v; quero %v", err, c.quer)
			}
			if err := s.Close(); err != nil {
				t.Error(err)
			}
			if l := g.tira(); !slices.Contains(l, "fim") {
				t.Errorf("a sessão não foi encerrada: %q", l)
			}
		})
	}
}

func TestALigacaoDaImagemQueNaoSeCompleta(t *testing.T) {
	novoGNOME(t)
	t.Setenv("PATCHD_TESTE_GST_MUDO", filepath.Join(t.TempDir(), "marca"))
	antes := retryAfter
	retryAfter = 300 * time.Millisecond
	t.Cleanup(func() { retryAfter = antes })
	s := abre(t)
	if img, err := s.Capture(); err != nil || img.Rect.Dx() < 4 {
		t.Fatalf("%v %v", img, err)
	}
	time.Sleep(3 * wakePause) // o que foi trocado termina, e isso não é uma falha
	if _, err := s.Capture(); err != nil {
		t.Errorf("depois da troca: %v", err)
	}
}

func TestSemQuemLeiaAImagem(t *testing.T) {
	novoGNOME(t)
	t.Setenv("PATCHD_TESTE_GST", "erro")
	s := abre(t)
	if _, err := s.Capture(); err == nil || !strings.Contains(err.Error(), `no element "pipewiresrc"`) {
		t.Errorf("o motivo: %v", err)
	}
	gstPath = "/nao/existe"
	if _, err := Open(t.Context()); err == nil || !strings.Contains(err.Error(), "falta o gst-launch-1.0") {
		t.Errorf("sem o programa: %v", err)
	}
}

func TestSemGNOME(t *testing.T) {
	g := novoGNOME(t)
	if _, err := g.bus.ReleaseName(remoteName); err != nil {
		t.Fatal(err)
	}
	if _, err := Open(t.Context()); err == nil || !strings.Contains(err.Error(), "pedir a tela ao GNOME") {
		t.Errorf("%v", err)
	}
	t.Setenv("DBUS_SESSION_BUS_ADDRESS", "unix:path=/nao/existe")
	if _, err := Open(t.Context()); err == nil || !strings.Contains(err.Error(), "falar com a sessão") {
		t.Errorf("%v", err)
	}
}

func FuzzImagemDoGstLaunch(f *testing.F) {
	f.Add([]byte("\r\n--quadro\r\nContent-Type: video/x-raw\r\nContent-Length: 4\r\n\r\nabcd\r\n--quadro\r\ncontent-length:1\r\n\r\nx"))
	f.Add([]byte("Content-Length: -1\r\n\r\n"))
	f.Add([]byte("Content-Length: 99999999999\r\n\r\n"))
	f.Fuzz(func(t *testing.T, in []byte) {
		r := bufio.NewReader(bytes.NewReader(in))
		var b []byte
		for {
			var err error
			if b, err = readFrame(r, b); err != nil {
				return
			}
			if len(b) == 0 || len(b) > len(in) {
				t.Fatalf("%d bytes de %d", len(b), len(in))
			}
		}
	})
}

func TestImagensDoGstLaunch(t *testing.T) {
	r := bufio.NewReader(strings.NewReader("\r\n--quadro\r\nContent-Type: video/x-raw\r\nContent-Length: 4\r\n\r\nabcd\r\n--quadro\r\ncontent-length:2\r\n\r\n\r\n"))
	b, err := readFrame(r, nil)
	if string(b) != "abcd" || err != nil {
		t.Errorf("%q %v", b, err)
	}
	guarda := &b[0]
	if b, err = readFrame(r, b); string(b) != "\r\n" || err != nil || &b[0] != guarda {
		t.Errorf("a segunda, no mesmo lugar da memória: %q %v", b, err)
	}
	if _, err = readFrame(r, b); !errors.Is(err, io.EOF) {
		t.Errorf("no fim: %v", err)
	}
}
