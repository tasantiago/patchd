package telaremota

import (
	"errors"
	"fmt"
	"image"
	"io"
	"os"
	"sync/atomic"
	"time"

	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/x11"
)

// O auxiliar (patchd-agent tela-auxiliar) roda como a pessoa, na sessão gráfica dela: copia o monitor principal, imita o mouse e o teclado e
// mantém o aviso com o botão Encerrar, tudo pelo protocolo do servidor X, sem instalar nada no computador.

// xDevice: a tela e a entrada de verdade.
type xDevice struct {
	x        *x11.Conn
	keys     *x11.Keys
	at       image.Rectangle // o monitor da última captura: é nele que os cliques valem
	ended    *atomic.Bool
	viewOnly bool
}

func (d *xDevice) Capture() (*image.RGBA, error) {
	if d.ended.Load() {
		return nil, ErrEndedByUser
	}
	at, err := d.x.Primary()
	if err != nil {
		return nil, err
	}
	d.at = at
	return d.x.Capture(at)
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
func (d *xDevice) Input(in protocol.ScreenInput) error {
	if d.ended.Load() {
		return ErrEndedByUser
	}
	if d.viewOnly {
		return errViewOnly
	}
	switch in.Kind {
	case protocol.ScreenClick:
		if d.at.Empty() {
			return errors.New("clique antes da primeira imagem")
		}
		button, times := byte(x11.ButtonLeft), 1
		switch in.Button {
		case protocol.ScreenRight:
			button = x11.ButtonRight
		case protocol.ScreenDouble:
			times = 2
		}
		return d.x.Click(d.at.Min.Add(image.Pt(min(in.X, d.at.Dx()-1), min(in.Y, d.at.Dy()-1))), button, times)
	case protocol.ScreenScroll:
		return d.x.Scroll(in.Delta)
	case protocol.ScreenText:
		return d.keys.Type(in.Text)
	case protocol.ScreenKey:
		if syms, ok := xKeys[in.Key]; ok {
			return d.keys.Press(syms...)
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
	open := func() (*x11.Conn, error) { return x11.Dial(os.Getenv("DISPLAY"), os.Getenv("XAUTHORITY")) }
	x, err := open()
	if err != nil {
		return err
	}
	defer x.Close()
	notice, err := open() // o aviso espera cliques: tem uma conexão só dele
	if err != nil {
		return err
	}
	defer notice.Close()
	ended := &atomic.Bool{}
	if err := notice.Notice(o.notice(), "Encerrar", func() { ended.Store(true) }); err != nil {
		return err // sem o aviso, a pessoa não teria como encerrar
	}
	d := &xDevice{x: x, keys: x.Keys(), ended: ended, viewOnly: !o.control}
	defer func() { _ = d.keys.Restore() }()
	return ServeHelper(in, out, d)
}
