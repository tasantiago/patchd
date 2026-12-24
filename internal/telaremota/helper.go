package telaremota

import (
	"bufio"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"image"
	"io"
	"strings"
	"sync"
	"time"

	"github.com/tasantiago/patchd/internal/jobs"
	"github.com/tasantiago/patchd/internal/protocol"
)

// O auxiliar roda na sessão do usuário (só lá dá para ver a tela) e conversa com o agente
// (o serviço, na sessão 0) por stdin e stdout, com mensagens curtas: um byte de tipo, quatro
// de tamanho e o conteúdo. O auxiliar não fala com a rede: só o agente fala com o servidor.
//
//	agente → auxiliar: 'c' captura (JSON {"w":largura}), 'i' entrada (JSON), 'q' fim
//	auxiliar → agente: 'f' quadro (16 bytes de tamanhos + JPEG), 's' igual ao anterior (8 bytes
//	                   da tela), 'k' entrada aplicada, 'e' erro (texto), 'x' a pessoa encerrou

// maxMessage: a maior mensagem aceita (um quadro de 1920 de largura cabe com folga).
const maxMessage = protocol.MaxScreenFrame + 64

// ErrEndedByUser: quem está na máquina encerrou (o botão do aviso na tela).
var ErrEndedByUser = errors.New("quem está na máquina encerrou a sessão")

// question é a pergunta a quem está na máquina.
func question(p jobs.ScreenParams) (title, text string) {
	what := "VER"
	if p.Mode == jobs.ScreenControl {
		what = "VER E CONTROLAR (mouse e teclado)"
	}
	return "patchd: pedido para ver a sua tela", fmt.Sprintf("%s, do suporte, quer %s a tela deste computador.\n\nMotivo: %s\n\n"+
		"Vale até as %s. Enquanto durar, um aviso fica no alto da tela, com o botão Encerrar.\n\n"+
		"Permitir? (sem resposta em 1 minuto, o pedido é recusado)", p.By, what, p.Reason, p.Until.Local().Format("15:04"))
}

// HelperArgs: a linha de comando do auxiliar (o que o aviso na tela mostra).
func HelperArgs(p jobs.ScreenParams) []string {
	return []string{"tela-auxiliar", "-por", p.By, "-modo", p.Mode, "-ate", p.Until.UTC().Format(time.RFC3339)}
}

// helperOptions é a linha de comando, do lado do auxiliar.
type helperOptions struct {
	by      string
	control bool // senão, só ver: o auxiliar recusa toda entrada
	until   time.Time
}

func parseHelperArgs(args []string) (o helperOptions, err error) {
	fs := flag.NewFlagSet("tela-auxiliar", flag.ContinueOnError)
	fs.StringVar(&o.by, "por", "", "quem vê a tela")
	mode := fs.String("modo", "", "ver ou controlar")
	until := fs.String("ate", "", "o fim da sessão (RFC 3339)")
	if err := fs.Parse(args); err != nil {
		return o, err
	}
	o.control = *mode == jobs.ScreenControl
	if o.until, err = time.Parse(time.RFC3339, *until); err != nil {
		return o, fmt.Errorf("-ate inválido: %w", err)
	}
	return o, nil
}

// notice: o texto do aviso na tela, numa linha.
func (o helperOptions) notice() string {
	what := "vendo"
	if o.control {
		what = "vendo e controlando"
	}
	return fmt.Sprintf("patchd: %s está %s a sua tela, até as %s.", strings.Join(strings.Fields(o.by), " "), what, o.until.Local().Format("15:04"))
}

var errViewOnly = errors.New("sessão só para ver: entrada recusada")

// Device: a tela de verdade (no Windows, GDI e SendInput; no Linux, o servidor X).
type Device interface {
	// Capture devolve a tela inteira (o monitor principal). ErrEndedByUser: a pessoa encerrou.
	Capture() (*image.RGBA, error)
	// Input aplica a entrada, em pixels da tela.
	Input(in protocol.ScreenInput) error
}

func writeMsg(w io.Writer, kind byte, payload []byte) error {
	var head [5]byte
	head[0] = kind
	binary.BigEndian.PutUint32(head[1:], uint32(len(payload))) // #nosec G115 -- limitado por maxMessage
	if _, err := w.Write(head[:]); err != nil {
		return err
	}
	if len(payload) == 0 {
		return nil // uma escrita vazia num cano síncrono esperaria um leitor que não vem
	}
	_, err := w.Write(payload)
	return err
}

func readMsg(r io.Reader) (byte, []byte, error) {
	var head [5]byte
	if _, err := io.ReadFull(r, head[:]); err != nil {
		return 0, nil, err
	}
	n := binary.BigEndian.Uint32(head[1:])
	if n > maxMessage {
		return 0, nil, fmt.Errorf("mensagem de %d bytes (o limite é %d)", n, maxMessage)
	}
	p := make([]byte, n)
	if _, err := io.ReadFull(r, p); err != nil {
		return 0, nil, err
	}
	return head[0], p, nil
}

type captureReq struct {
	W int `json:"w"`
}

// ServeHelper é o laço do auxiliar: atende o agente até 'q' ou o fim do stdin.
func ServeHelper(in io.Reader, out io.Writer, dev Device) error {
	r := bufio.NewReader(in)
	w := bufio.NewWriter(out)
	enc := NewEncoder()
	reply := func(kind byte, p []byte) error {
		if err := writeMsg(w, kind, p); err != nil {
			return err
		}
		return w.Flush()
	}
	for {
		kind, p, err := readMsg(r)
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return err
		}
		switch kind {
		case 'q':
			return nil
		case 'c':
			var req captureReq
			if err := json.Unmarshal(p, &req); err != nil {
				return fmt.Errorf("pedido de captura ilegível: %w", err)
			}
			img, err := dev.Capture()
			if errors.Is(err, ErrEndedByUser) {
				_ = reply('x', nil)
				return nil
			}
			if err != nil {
				if e := reply('e', []byte(err.Error())); e != nil {
					return e
				}
				continue
			}
			f, changed, err := enc.Encode(img, req.W)
			switch {
			case err != nil:
				err = reply('e', []byte("codificar o quadro: "+err.Error()))
			case !changed:
				var s [8]byte
				binary.BigEndian.PutUint32(s[0:], uint32(f.ScreenW)) // #nosec G115 -- tamanho de tela
				binary.BigEndian.PutUint32(s[4:], uint32(f.ScreenH)) // #nosec G115 -- tamanho de tela
				err = reply('s', s[:])
			default:
				b := make([]byte, 16, 16+len(f.JPEG))
				for i, v := range []int{f.W, f.H, f.ScreenW, f.ScreenH} {
					binary.BigEndian.PutUint32(b[i*4:], uint32(v)) // #nosec G115 -- tamanho de tela
				}
				err = reply('f', append(b, f.JPEG...))
			}
			if err != nil {
				return err
			}
		case 'i':
			var ev protocol.ScreenInput
			err := json.Unmarshal(p, &ev)
			if err == nil {
				err = ev.Check()
			}
			if err == nil {
				err = dev.Input(ev)
			}
			if errors.Is(err, ErrEndedByUser) {
				_ = reply('x', nil)
				return nil
			}
			if err != nil {
				err = reply('e', []byte(err.Error()))
			} else {
				err = reply('k', nil)
			}
			if err != nil {
				return err
			}
		default:
			return fmt.Errorf("mensagem %q desconhecida", kind)
		}
	}
}

// Frame: o que a fonte devolve a cada captura.
type Frame struct {
	Encoded
	Changed bool
}

// Source: a tela vista pelo agente (o auxiliar, ou uma falsa nos testes).
type Source interface {
	Frame(ctx context.Context, maxW int) (Frame, error)
	Input(ctx context.Context, in protocol.ScreenInput) error
	Close() error
}

// HelperSource fala com o auxiliar pelos canos dele.
type HelperSource struct {
	mu    sync.Mutex
	w     io.Writer
	r     *bufio.Reader
	close func() error
	ended bool
	why   func() string // o que o auxiliar disse antes de parar, se houver quem guarde
}

func (h *HelperSource) stopped(err error) error {
	if h.why != nil {
		if s := h.why(); s != "" {
			return errors.New("o auxiliar da tela parou: " + s)
		}
	}
	return fmt.Errorf("o auxiliar da tela parou: %w", err)
}

// NewHelperSource: w é o stdin do auxiliar; r, o stdout; close encerra o processo.
func NewHelperSource(w io.Writer, r io.Reader, close func() error) *HelperSource {
	return &HelperSource{w: w, r: bufio.NewReader(r), close: close}
}

func (h *HelperSource) call(ctx context.Context, kind byte, p []byte) (byte, []byte, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.ended {
		return 0, nil, ErrEndedByUser
	}
	if err := ctx.Err(); err != nil {
		return 0, nil, err
	}
	if err := writeMsg(h.w, kind, p); err != nil {
		return 0, nil, h.stopped(err)
	}
	k, resp, err := readMsg(h.r)
	if err != nil {
		return 0, nil, h.stopped(err)
	}
	if k == 'x' {
		h.ended = true
		return 0, nil, ErrEndedByUser
	}
	if k == 'e' {
		return 0, nil, errors.New(string(resp))
	}
	return k, resp, nil
}

// Frame pede uma captura.
func (h *HelperSource) Frame(ctx context.Context, maxW int) (Frame, error) {
	req, _ := json.Marshal(captureReq{W: maxW})
	k, p, err := h.call(ctx, 'c', req)
	if err != nil {
		return Frame{}, err
	}
	u := func(i int) int { return int(binary.BigEndian.Uint32(p[i*4:])) }
	switch {
	case k == 's' && len(p) == 8:
		return Frame{Encoded: Encoded{ScreenW: u(0), ScreenH: u(1)}}, nil
	case k == 'f' && len(p) > 16:
		return Frame{Encoded: Encoded{W: u(0), H: u(1), ScreenW: u(2), ScreenH: u(3), JPEG: p[16:]}, Changed: true}, nil
	}
	return Frame{}, fmt.Errorf("resposta %q inesperada do auxiliar", k)
}

// Input manda a entrada.
func (h *HelperSource) Input(ctx context.Context, in protocol.ScreenInput) error {
	p, err := json.Marshal(in)
	if err != nil {
		return err
	}
	k, _, err := h.call(ctx, 'i', p)
	if err == nil && k != 'k' {
		err = fmt.Errorf("resposta %q inesperada do auxiliar", k)
	}
	return err
}

// Close pede o fim e encerra o processo. O pedido tem prazo: um auxiliar travado (ou que não
// lê mais) não segura o agente; close encerra o processo de qualquer jeito.
func (h *HelperSource) Close() error {
	sent := make(chan struct{})
	go func() {
		h.mu.Lock()
		if !h.ended {
			_ = writeMsg(h.w, 'q', nil)
			h.ended = true
		}
		h.mu.Unlock()
		close(sent)
	}()
	t := time.NewTimer(2 * time.Second)
	defer t.Stop()
	select {
	case <-sent:
	case <-t.C:
	}
	if h.close != nil {
		return h.close()
	}
	return nil
}
