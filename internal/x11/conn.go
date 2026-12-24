// Package x11 fala com o servidor X da sessão gráfica pelo próprio protocolo, com a biblioteca padrão e mais nada: o bastante para a Tela
// remota (docs/tela-remota.md) ver a tela, mexer no mouse e no teclado e pôr um aviso nela. Quem o usa roda como a pessoa, com o cookie da
// sessão dela. Os números dos pedidos são os do X Window System Protocol, versão 11, e os das extensões XTEST, XFIXES e RANDR.
package x11

import (
	"bufio"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"strconv"
	"strings"
	"time"
)

// Os pedidos do núcleo do protocolo.
const (
	opCreateWindow     = 1
	opMapWindow        = 8
	opConfigureWindow  = 12
	opGetGeometry      = 14
	opInternAtom       = 16
	opGetProperty      = 20
	opQueryPointer     = 38
	opGetInputFocus    = 43
	opOpenFont         = 45
	opQueryTextExtents = 48
	opCreatePixmap     = 53
	opCreateGC         = 55
	opFillRectangle    = 70
	opPutImage         = 72
	opGetImage         = 73
	opImageText8       = 76
	opQueryExtension   = 98
	opChangeKeyMapping = 100
	opGetKeyMapping    = 101
)

const (
	replyTime = 10 * time.Second // o servidor X que não responde não prende o auxiliar
	maxReply  = 256 << 20        // a tela inteira de 8 K, com folga
	maxBody   = 200 << 10        // o maior pedido sem a extensão BIG-REQUESTS é de 256 KB
)

var le = binary.LittleEndian

// Conn é uma conexão, para uma linha de execução só.
type Conn struct {
	c       net.Conn
	r       *bufio.Reader
	seq     uint16
	nextID  uint32
	s       setup
	ext     map[string]byte // o número de cada extensão; 0: o servidor não a tem
	failure error           // o erro de um pedido sem resposta, dito no próximo que a tem
}

// Error é a recusa de um pedido pelo servidor.
type Error struct{ Code, Op, Minor byte }

func (e Error) Error() string {
	return fmt.Sprintf("o servidor X recusou o pedido %d.%d (erro %d)", e.Op, e.Minor, e.Code)
}

// Dial abre a sessão gráfica: display é o DISPLAY (":0"), e xauthority, o arquivo com o cookie dela.
func Dial(display, xauthority string) (*Conn, error) {
	n, err := displayNumber(display)
	if err != nil {
		return nil, err
	}
	var errs []error
	for _, cookie := range append(cookies(xauthority, n), nil) { // o último: o servidor que aceita sem cookie
		c, err := socket(n)
		if err != nil {
			return nil, fmt.Errorf("abrir a tela %s: %w", display, err)
		}
		x, err := newConn(c, cookie)
		if err == nil {
			return x, nil
		}
		_ = c.Close()
		errs = append(errs, err)
	}
	return nil, fmt.Errorf("abrir a tela %s: %w", display, errors.Join(errs...))
}

// Close fecha a conexão. Pode ser chamado de outra linha de execução, para soltar quem espera.
func (x *Conn) Close() error { return x.c.Close() }

// displayNumber: só telas deste computador, como o logind as informa: ":0" ou ":0.0".
func displayNumber(display string) (string, error) {
	s, ok := strings.CutPrefix(display, ":")
	s, _, _ = strings.Cut(s, ".")
	if _, err := strconv.ParseUint(s, 10, 16); !ok || err != nil {
		return "", fmt.Errorf("tela %q inválida", display)
	}
	return s, nil
}

func socket(n string) (net.Conn, error) {
	var errs []error
	for _, a := range []string{"@/tmp/.X11-unix/X" + n, "/tmp/.X11-unix/X" + n} { // o primeiro não depende de ver o /tmp do computador
		c, err := net.DialTimeout("unix", a, replyTime)
		if err == nil {
			return c, nil
		}
		errs = append(errs, err)
	}
	return nil, errors.Join(errs...)
}

const cookieName = "MIT-MAGIC-COOKIE-1"

// cookies lê do Xauthority os cookies que servem à tela n. Não confere o nome do computador: ele pode ter mudado depois do login.
func cookies(file, n string) (out [][]byte) {
	b, err := os.ReadFile(file) // #nosec G304,G703 -- o arquivo da própria pessoa, que é quem roda isto
	if err != nil {
		return nil
	}
	field := func() []byte { // tamanho em dois bytes, o maior primeiro, e o conteúdo
		if len(b) < 2 {
			b = nil
			return nil
		}
		k := int(b[0])<<8 | int(b[1])
		if b = b[2:]; len(b) < k {
			b = nil
			return nil
		}
		f := b[:k]
		b = b[k:]
		return f
	}
	for len(b) > 2 {
		b = b[2:] // a família do endereço
		_, number, name, data := field(), field(), field(), field()
		if string(name) == cookieName && len(data) > 0 && (len(number) == 0 || string(number) == n) {
			out = append(out, data)
		}
	}
	return out
}

func newConn(c net.Conn, cookie []byte) (*Conn, error) {
	x := &Conn{c: c, r: bufio.NewReaderSize(c, 256<<10), ext: map[string]byte{}}
	name := []byte(cookieName)
	if cookie == nil {
		name = nil
	}
	var b body
	b.u8('l', 0)                                            // os números, com o byte menor primeiro
	b.u16(11, 0, uint16(len(name)), uint16(len(cookie)), 0) // #nosec G115 -- lidos com tamanho de 16 bits
	b.pad(name)
	b.pad(cookie)
	_ = c.SetDeadline(time.Now().Add(replyTime))
	if _, err := c.Write(b); err != nil {
		return nil, err
	}
	var head [8]byte
	if _, err := io.ReadFull(x.r, head[:]); err != nil {
		return nil, err
	}
	rest := make([]byte, int(le.Uint16(head[6:]))*4)
	if _, err := io.ReadFull(x.r, rest); err != nil {
		return nil, err
	}
	if head[0] != 1 {
		return nil, fmt.Errorf("o servidor X não aceitou a sessão: %s", strings.TrimSpace(strings.TrimRight(string(rest[:min(int(head[1]), len(rest))]), "\x00\n")))
	}
	var err error
	if x.s, err = parseSetup(rest); err != nil {
		return nil, err
	}
	x.nextID = x.s.idBase
	return x, nil
}

// setup: o que o servidor diz de si na abertura.
type setup struct {
	idBase, idMask     uint32
	msbImage, msbBit   bool // a ordem dos bytes de um pixel e dos bits de uma máscara
	minKey, maxKey     byte
	root               uint32
	depth              byte
	bpp, scanPad       int // da profundidade da raiz: bits por pixel e múltiplo de cada linha
	red, green, blue   uint32
	formats            map[byte][2]int
	rootW, rootH       int
	white, black, visu uint32
}

func parseSetup(p []byte) (s setup, err error) {
	b := &reader{b: p}
	b.skip(4) // a versão do servidor
	s.idBase, s.idMask = b.u32(), b.u32()
	b.skip(4)
	vendor := int(b.u16())
	b.skip(2)
	screens, formats := int(b.u8()), int(b.u8())
	s.msbImage, s.msbBit = b.u8() == 1, b.u8() == 1
	b.skip(2)
	s.minKey, s.maxKey = b.u8(), b.u8()
	b.skip(4 + (vendor+3)/4*4)
	s.formats = map[byte][2]int{}
	for range formats {
		d, bpp, pad := b.u8(), b.u8(), b.u8()
		b.skip(5)
		s.formats[d] = [2]int{int(bpp), int(pad)}
	}
	if screens < 1 {
		return s, errors.New("o servidor X não tem nenhuma tela")
	}
	s.root = b.u32()
	b.skip(4)
	s.white, s.black = b.u32(), b.u32()
	b.skip(4)
	s.rootW, s.rootH = int(b.u16()), int(b.u16())
	b.skip(8)
	s.visu = b.u32()
	b.skip(2)
	s.depth = b.u8()
	for range b.u8() { // as profundidades, cada uma com os formatos de cor dela
		b.skip(2)
		n := int(b.u16())
		b.skip(4)
		for range n {
			id := b.u32()
			b.skip(4)
			r, g, bl := b.u32(), b.u32(), b.u32()
			b.skip(4)
			if id == s.visu {
				s.red, s.green, s.blue = r, g, bl
			}
		}
	}
	f := s.formats[s.depth]
	s.bpp, s.scanPad = f[0], f[1]
	switch {
	case b.short:
		return s, errors.New("a apresentação do servidor X veio cortada")
	case s.bpp != 16 && s.bpp != 24 && s.bpp != 32 || s.scanPad < 8 || s.red == 0 || s.green == 0 || s.blue == 0:
		return s, fmt.Errorf("a tela usa um formato de cor que o patchd não lê (%d bits)", s.depth)
	}
	return s, nil
}

// reader lê os números de uma resposta. short: acabou antes da hora.
type reader struct {
	b     []byte
	short bool
}

func (r *reader) take(n int) []byte {
	if n > len(r.b) {
		r.b, r.short = nil, true
		return make([]byte, 4)
	}
	p := r.b[:n]
	r.b = r.b[n:]
	return p
}
func (r *reader) skip(n int)  { r.take(max(n, 0)) }
func (r *reader) u8() byte    { return r.take(1)[0] }
func (r *reader) u16() uint16 { return le.Uint16(r.take(2)) }
func (r *reader) u32() uint32 { return le.Uint32(r.take(4)) }

// body monta o corpo de um pedido.
type body []byte

func (b *body) u8(v ...byte) { *b = append(*b, v...) }
func (b *body) u16(v ...uint16) {
	for _, n := range v {
		*b = le.AppendUint16(*b, n)
	}
}
func (b *body) u32(v ...uint32) {
	for _, n := range v {
		*b = le.AppendUint32(*b, n)
	}
}

// i16 põe uma medida ou posição: de -32768 a 32767, como o protocolo.
func (b *body) i16(v ...int) {
	for _, n := range v {
		b.u16(uint16(int16(max(min(n, 32767), -32768)))) // #nosec G115 -- limitado na própria linha
	}
}

// pad põe os bytes e completa até um múltiplo de 4.
func (b *body) pad(p []byte) {
	*b = append(*b, p...)
	for len(*b)%4 != 0 {
		*b = append(*b, 0)
	}
}

// newID dá o próximo identificador de janela, fonte ou desenho.
func (x *Conn) newID() uint32 {
	x.nextID++
	return x.s.idBase | (x.nextID-x.s.idBase)&x.s.idMask
}

// send manda um pedido sem esperar. data é o byte que vai junto do número do pedido.
func (x *Conn) send(op, data byte, b body) error {
	if len(b) > maxBody || len(b)%4 != 0 {
		return fmt.Errorf("pedido de %d bytes ao servidor X", len(b))
	}
	p := append(make([]byte, 0, 4+len(b)), op, data, 0, 0)
	le.PutUint16(p[2:], uint16((4+len(b))/4)) // #nosec G115 -- limitado por maxBody
	x.seq++
	_ = x.c.SetWriteDeadline(time.Now().Add(replyTime))
	_, err := x.c.Write(append(p, b...))
	return err
}

// call manda um pedido e espera a resposta: os 32 bytes de sempre e, depois deles, o resto.
func (x *Conn) call(op, data byte, b body) ([]byte, error) {
	if err := x.send(op, data, b); err != nil {
		return nil, err
	}
	for want := x.seq; ; {
		_ = x.c.SetReadDeadline(time.Now().Add(replyTime))
		p, err := x.packet()
		if err != nil {
			return nil, err
		}
		switch seq := le.Uint16(p[2:]); {
		case p[0] == 0:
			e := Error{Code: p[1], Op: p[10], Minor: p[8]}
			if seq == want {
				return nil, e
			}
			x.failure = errors.Join(x.failure, e)
		case p[0] == 1 && seq == want:
			if err := x.failure; err != nil {
				x.failure = nil
				return nil, err
			}
			return p, nil
		}
	}
}

// sync espera o servidor chegar até aqui, e diz o erro que algum pedido sem resposta tenha dado.
func (x *Conn) sync() error {
	_, err := x.call(opGetInputFocus, 0, nil)
	return err
}

// packet lê uma resposta, um erro ou um evento.
func (x *Conn) packet() ([]byte, error) {
	p := make([]byte, 32)
	if _, err := io.ReadFull(x.r, p); err != nil {
		return nil, fmt.Errorf("o servidor X parou de responder: %w", err)
	}
	const genericEvent = 35
	if p[0] != 1 && p[0]&0x7f != genericEvent {
		return p, nil
	}
	n := int64(le.Uint32(p[4:])) * 4
	if n > maxReply {
		return nil, fmt.Errorf("resposta de %d bytes do servidor X", n)
	}
	p = append(p, make([]byte, n)...)
	if _, err := io.ReadFull(x.r, p[32:]); err != nil {
		return nil, fmt.Errorf("o servidor X parou de responder: %w", err)
	}
	return p, nil
}

// extension acha uma extensão e, se o servidor a tem, combina a versão dela.
func (x *Conn) extension(name string, version body) (byte, error) {
	if op, ok := x.ext[name]; ok {
		return op, nil
	}
	var b body
	b.u16(uint16(len(name)), 0) // #nosec G115 -- nomes fixos
	b.pad([]byte(name))
	r, err := x.call(opQueryExtension, 0, b)
	if err != nil {
		return 0, err
	}
	op := byte(0)
	if r[8] != 0 {
		op = r[9]
		if len(version) > 0 {
			if _, err := x.call(op, 0, version); err != nil {
				op = 0
			}
		}
	}
	x.ext[name] = op
	return op, nil
}
