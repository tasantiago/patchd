package telaremota

import (
	"context"
	"errors"
	"fmt"
	"image"
	"io"
	"os"
	"sync/atomic"
	"time"

	"github.com/tasantiago/patchd/internal/mutter"
	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/x11"
)

// O auxiliar (patchd-agent tela-auxiliar) roda como a pessoa, na sessão gráfica dela: copia o monitor principal, imita o mouse e o teclado e
// mantém o aviso com o botão Encerrar. No X11, tudo pelo protocolo do servidor X; no Wayland, a imagem e a entrada são com o GNOME.

// desktop é a sessão gráfica da pessoa. Os cliques são em pontos da última imagem.
type desktop interface {
	Capture() (*image.RGBA, error)
	Click(at image.Point, right bool, times int) error
	Scroll(n int) error
	Type(text string) error
	Press(keys ...x11.Keysym) error
	Close() error
}

// xDesktop: a sessão X11.
type xDesktop struct {
	*x11.Conn
	*x11.Keys
	at image.Rectangle // o monitor da última imagem
}

func (d *xDesktop) Capture() (*image.RGBA, error) {
	at, err := d.Primary()
	if err != nil {
		return nil, err
	}
	d.at = at
	return d.Conn.Capture(at)
}

func (d *xDesktop) Click(at image.Point, right bool, times int) error {
	button := byte(x11.ButtonLeft)
	if right {
		button = x11.ButtonRight
	}
	return d.Conn.Click(d.at.Min.Add(at), button, times)
}

func (d *xDesktop) Close() error { return errors.Join(d.Restore(), d.Conn.Close()) }

// linuxDevice: a tela e a entrada de verdade.
type linuxDevice struct {
	desktop
	size     image.Point // da última imagem
	ended    *atomic.Bool
	viewOnly bool
}

func (d *linuxDevice) Capture() (*image.RGBA, error) {
	if d.ended.Load() {
		return nil, ErrEndedByUser
	}
	img, err := d.desktop.Capture()
	if errors.Is(err, mutter.ErrStopped) { // pela barra do GNOME
		return nil, ErrEndedByUser
	}
	if err == nil {
		d.size = img.Rect.Size()
	}
	return img, err
}

// xKeys: as teclas da lista fechada (protocol.ScreenKeys): os modificadores e, por último, a tecla.
var xKeys = map[string][]x11.Keysym{
	"enter": {x11.KeyReturn}, "tab": {x11.KeyTab}, "esc": {x11.KeyEscape}, "backspace": {x11.KeyBackSpace}, "delete": {x11.KeyDelete},
	"up": {x11.KeyUp}, "down": {x11.KeyDown}, "left": {x11.KeyLeft}, "right": {x11.KeyRight},
	"home": {x11.KeyHome}, "end": {x11.KeyEnd}, "pageup": {x11.KeyPageUp}, "pagedown": {x11.KeyPageDown},
	"win": {x11.KeySuper}, "f5": {x11.KeyF1 + 4},
	"ctrl+a": {x11.KeyControl, 'a'}, "ctrl+c": {x11.KeyControl, 'c'}, "ctrl+v": {x11.KeyControl, 'v'}, "ctrl+x": {x11.KeyControl, 'x'}, "ctrl+z": {x11.KeyControl, 'z'},
	"alt+tab": {x11.KeyAlt, x11.KeyTab}, "alt+f4": {x11.KeyAlt, x11.KeyF1 + 3}, "alt+f2": {x11.KeyAlt, x11.KeyF1 + 1},
	"win+d": {x11.KeySuper, 'd'}, "win+r": {x11.KeySuper, 'r'}, "win+e": {x11.KeySuper, 'e'},
	"ctrl+shift+esc": {x11.KeyControl, x11.KeyShift, x11.KeyEscape}, "ctrl+alt+t": {x11.KeyControl, x11.KeyAlt, 't'},
}

// Input aplica a entrada (já conferida pelo ServeHelper).
func (d *linuxDevice) Input(in protocol.ScreenInput) error {
	if d.ended.Load() {
		return ErrEndedByUser
	}
	if d.viewOnly {
		return errViewOnly
	}
	switch in.Kind {
	case protocol.ScreenClick:
		if d.size == (image.Point{}) {
			return errors.New("clique antes da primeira imagem")
		}
		times := 1
		if in.Button == protocol.ScreenDouble {
			times = 2
		}
		return d.Click(image.Pt(min(in.X, d.size.X-1), min(in.Y, d.size.Y-1)), in.Button == protocol.ScreenRight, times)
	case protocol.ScreenScroll:
		return d.Scroll(in.Delta)
	case protocol.ScreenText:
		return d.Type(in.Text)
	case protocol.ScreenKey:
		if syms, ok := xKeys[in.Key]; ok {
			return d.Press(syms...)
		}
		return fmt.Errorf("tecla %q sem código", in.Key)
	}
	return fmt.Errorf("entrada %q desconhecida", in.Kind)
}

// RunHelper é o "patchd-agent tela-auxiliar": abre a tela da sessão, põe o aviso nela e atende o agente por stdin e stdout até o fim.
func RunHelper(args []string, in io.Reader, out io.Writer) error {
	o, err := parseHelperArgs(args)
	if err != nil {
		return err
	}
	// Garantia: o auxiliar não passa do fim da sessão, nem se o agente esquecer dele.
	time.AfterFunc(time.Until(o.until)+time.Minute, func() { os.Exit(3) })
	wayland := os.Getenv("WAYLAND_DISPLAY") != ""
	d, err := openDesktop(wayland)
	if err != nil {
		return err
	}
	defer d.Close()
	ended := &atomic.Bool{}
	notice, err := dialX() // o aviso espera cliques: tem uma conexão só dele. No Wayland, ele fala com o X que o GNOME mantém para os programas antigos
	if err == nil {
		defer notice.Close()
		err = notice.Notice(o.notice(), "Encerrar", func() { ended.Store(true) })
	}
	if err != nil && !wayland {
		return err // sem o aviso, a pessoa não teria como encerrar; no Wayland, o GNOME põe o dele na barra
	}
	return ServeHelper(in, out, &linuxDevice{desktop: d, ended: ended, viewOnly: !o.control})
}

func dialX() (*x11.Conn, error) { return x11.Dial(os.Getenv("DISPLAY"), os.Getenv("XAUTHORITY")) }

func openDesktop(wayland bool) (desktop, error) {
	if wayland {
		return mutter.Open(context.Background())
	}
	x, err := dialX()
	if err != nil {
		return nil, err
	}
	return &xDesktop{Conn: x, Keys: x.Keys()}, nil
}
