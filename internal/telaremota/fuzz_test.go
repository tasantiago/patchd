package telaremota

import (
	"bytes"
	"encoding/binary"
	"image"
	"io"
	"testing"

	"github.com/tasantiago/patchd/internal/protocol"
)

// FuzzAuxiliar: o que chega ao auxiliar pelo stdin (o agente manda, mas o auxiliar roda como
// SYSTEM na sessão do usuário: nenhuma sequência de bytes o derruba ou passa uma entrada que
// não seja da lista).
func FuzzAuxiliar(f *testing.F) {
	msg := func(k byte, p []byte) []byte {
		b := []byte{k, 0, 0, 0, 0}
		binary.BigEndian.PutUint32(b[1:], uint32(len(p))) // #nosec G115 -- teste
		return append(b, p...)
	}
	f.Add(msg('c', []byte(`{"w":1280}`)))
	f.Add(msg('i', []byte(`{"k":"clique","x":1,"y":2,"b":"esquerdo"}`)))
	f.Add(msg('i', []byte(`{"k":"tecla","t":"ctrl+alt+del"}`)))
	f.Add(msg('i', []byte(`{"k":"texto","s":"a\nb"}`)))
	f.Add(msg('q', nil))
	f.Add([]byte{'c', 0xff, 0xff, 0xff, 0xff})
	f.Fuzz(func(t *testing.T, in []byte) {
		dev := &telaPequena{}
		_ = ServeHelper(bytes.NewReader(in), io.Discard, dev)
		for _, e := range dev.entradas {
			if err := e.Check(); err != nil {
				t.Fatalf("entrada fora da lista chegou à tela: %+v (%v)", e, err)
			}
		}
	})
}

// telaPequena: 32x16, para o fuzz não gastar tempo com JPEG grande.
type telaPequena struct{ entradas []protocol.ScreenInput }

func (t *telaPequena) Capture() (*image.RGBA, error) {
	return image.NewRGBA(image.Rect(0, 0, 32, 16)), nil
}

func (t *telaPequena) Input(in protocol.ScreenInput) error {
	t.entradas = append(t.entradas, in)
	return nil
}

// FuzzEntradaDaTela: a conferência das entradas e do tamanho não entra em pânico, e o que
// ela aceita é o que a lista permite.
func FuzzEntradaDaTela(f *testing.F) {
	f.Add("clique", 1, 2, "duplo", "", "", 0, "1920x1080")
	f.Add("texto", 0, 0, "", "", "olá", 0, "x")
	f.Add("tecla", 0, 0, "", "win+r", "", 0, "16x16")
	f.Fuzz(func(t *testing.T, k string, x, y int, b, key, text string, d int, size string) {
		in := protocol.ScreenInput{Kind: k, X: x, Y: y, Button: b, Key: key, Text: text, Delta: d}
		if in.Check() == nil {
			switch k {
			case protocol.ScreenClick, protocol.ScreenKey, protocol.ScreenText, protocol.ScreenScroll:
			default:
				t.Fatalf("tipo %q aceito", k)
			}
		}
		if w, h, ok := protocol.ParseScreenSize(size); ok && (w < 16 || h < 16 || w > 16384 || h > 16384) {
			t.Fatalf("tamanho %q aceito: %dx%d", size, w, h)
		}
	})
}
