// Package mutter vê a tela de uma sessão GNOME no Wayland e mexe nela, pelas interfaces com que o próprio GNOME compartilha a tela
// (docs/tela-remota.md): org.gnome.Mutter.RemoteDesktop, o mouse e o teclado, e org.gnome.Mutter.ScreenCast, a imagem, que sai pelo PipeWire. Quem
// lê o PipeWire é o gst-launch-1.0, que vem com o Ubuntu. Quem usa este pacote roda como a pessoa, na sessão dela; enquanto dura, o GNOME mostra na
// barra que a tela está sendo compartilhada, e deixa a pessoa parar por lá.
package mutter

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	"io"
	"os"
	"os/exec"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/godbus/dbus/v5"

	"github.com/tasantiago/patchd/internal/x11"
)

const (
	remoteName = "org.gnome.Mutter.RemoteDesktop"
	remotePath = "/org/gnome/Mutter/RemoteDesktop"
	castName   = "org.gnome.Mutter.ScreenCast"
	castPath   = "/org/gnome/Mutter/ScreenCast"

	callTime  = 5 * time.Second
	maxFrame  = 128 << 20
	framePace = 200 * time.Millisecond // entre uma imagem e outra, o gst-launch espera, e só a mais nova fica na fila dele
	keyPause  = 4 * time.Millisecond
	wakePause = 150 * time.Millisecond
	// As teclas passam por outro programa (o IBus) antes de chegar ao que está na tela, e o Shift, não: solto cedo demais, ele chega antes da
	// letra, e a maiúscula sai minúscula. holdPause é o tempo em volta dele; numberPause, o de cada número de uma letra, que é o IBus que junta.
	holdPause   = 25 * time.Millisecond
	numberPause = 40 * time.Millisecond
)

var (
	gstPath  = "/usr/bin/gst-launch-1.0" // quem lê a imagem
	openTime = 10 * time.Second
	// retryAfter: quem liga a imagem do GNOME a quem a lê é outro programa (o WirePlumber), e de vez em quando ele não completa a ligação.
	retryAfter = 2500 * time.Millisecond
)

// Os botões do mouse, como o kernel os numera.
const (
	buttonLeft  = 0x110
	buttonRight = 0x111
)

// ErrStopped: o GNOME encerrou o compartilhamento: a pessoa parou pela barra ou saiu.
var ErrStopped = errors.New("o GNOME encerrou o compartilhamento da tela")

// ErrLocked: a tela foi bloqueada, e o GNOME não mostra a ninguém uma tela bloqueada.
var ErrLocked = errors.New("a tela foi bloqueada, e o GNOME não deixa ver uma tela bloqueada. Quando a pessoa desbloquear, peça de novo")

// Screen é uma sessão aberta.
type Screen struct {
	bus     *dbus.Conn
	session dbus.BusObject
	stream  dbus.ObjectPath
	signals chan *dbus.Signal
	layout  func(ctx context.Context) map[x11.Keysym]int

	mouse, keyboard bool // já houve um toque nesta sessão

	mu      sync.Mutex
	gst     *exec.Cmd // quem lê a imagem agora
	closing bool      // o GNOME encerrou, e watch está vendo por quê
	changed *sync.Cond
	raw     []byte      // a última imagem: azul, verde, vermelho e um byte sem uso, em cada ponto
	size    image.Point // das imagens, como o gst-launch o diz
	seq     int
	err     error
	seen    int // a última que virou img
	img     *image.RGBA
}

// ready: há uma imagem, e o tamanho que se conhece é o dela.
func (s *Screen) ready() bool { return len(s.raw) > 0 && s.size.X*s.size.Y*4 == len(s.raw) }

// Open pede ao GNOME o monitor principal, com o ponteiro na imagem, e espera ele começar a mandar.
func Open(ctx context.Context) (*Screen, error) {
	ctx, cancel := context.WithTimeout(ctx, openTime)
	defer cancel()
	bus, err := dbus.ConnectSessionBus()
	if err != nil {
		return nil, fmt.Errorf("falar com a sessão da pessoa: %w", err)
	}
	s := &Screen{bus: bus, signals: make(chan *dbus.Signal, 32), layout: currentLayout}
	s.changed = sync.NewCond(&s.mu)
	if err := s.start(ctx); err != nil {
		_ = s.Close()
		return nil, fmt.Errorf("pedir a tela ao GNOME: %w", err)
	}
	return s, nil
}

func (s *Screen) start(ctx context.Context) error {
	var session, cast dbus.ObjectPath
	if err := s.bus.Object(remoteName, remotePath).CallWithContext(ctx, remoteName+".CreateSession", 0).Store(&session); err != nil {
		return err
	}
	s.session = s.bus.Object(remoteName, session)
	id, err := s.session.GetProperty(remoteName + ".Session.SessionId")
	if err != nil {
		return err
	}
	if err := s.bus.Object(castName, castPath).CallWithContext(ctx, castName+".CreateSession", 0, map[string]dbus.Variant{"remote-desktop-session-id": id}).Store(&cast); err != nil {
		return err
	}
	const pointerInside = uint32(1)
	if err := s.bus.Object(castName, cast).CallWithContext(ctx, castName+".Session.RecordMonitor", 0, "", map[string]dbus.Variant{"cursor-mode": dbus.MakeVariant(pointerInside)}).Store(&s.stream); err != nil {
		return err
	}
	s.bus.Signal(s.signals)
	for path, name := range map[dbus.ObjectPath]string{s.stream: castName + ".Stream", session: remoteName + ".Session"} {
		if err := s.bus.AddMatchSignalContext(ctx, dbus.WithMatchObjectPath(path), dbus.WithMatchInterface(name)); err != nil {
			return err
		}
	}
	if err := s.session.CallWithContext(ctx, remoteName+".Session.Start", 0).Err; err != nil {
		return err
	}
	for {
		select {
		case <-ctx.Done():
			return errors.New("ele não mandou a imagem a tempo")
		case sig, ok := <-s.signals:
			if !ok || sig.Name == remoteName+".Session.Closed" {
				return ErrStopped
			}
			if sig.Name != castName+".Stream.PipeWireStreamAdded" || len(sig.Body) == 0 {
				continue
			}
			node, ok := sig.Body[0].(uint32)
			if !ok {
				return errors.New("resposta inesperada")
			}
			go s.watch()
			return s.read(node)
		}
	}
}

// watch espera o GNOME encerrar.
func (s *Screen) watch() {
	for sig := range s.signals {
		if sig.Name == remoteName+".Session.Closed" {
			s.mu.Lock()
			s.closing = true
			s.mu.Unlock()
			if s.locked() {
				s.fail(ErrLocked)
			}
			break
		}
	}
	s.fail(ErrStopped)
}

// locked: a tela está bloqueada. O GNOME encerra o compartilhamento antes de a cortina terminar de descer: até lá, ele diz que não.
func (s *Screen) locked() bool {
	for range 10 {
		var on bool
		ctx, cancel := context.WithTimeout(context.Background(), callTime)
		err := s.bus.Object("org.gnome.ScreenSaver", "/org/gnome/ScreenSaver").CallWithContext(ctx, "org.gnome.ScreenSaver.GetActive", 0).Store(&on)
		cancel()
		if err != nil || on {
			return on
		}
		time.Sleep(wakePause)
	}
	return false
}

func (s *Screen) fail(err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.err == nil {
		s.err = err
	}
	s.changed.Broadcast()
}

// boundary separa uma imagem da outra na saída do gst-launch, e dá nome ao trecho em que ele diz o tamanho delas.
const boundary = "quadro"

func gstArgs(node uint32) []string {
	return strings.Fields("-v pipewiresrc path=" + strconv.FormatUint(uint64(node), 10) + " always-copy=true ! " +
		"queue leaky=downstream max-size-buffers=1 max-size-bytes=0 max-size-time=0 ! " + // só a mais nova espera
		"videoconvert ! capsfilter name=" + boundary + " caps=video/x-raw,format=BGRx ! " +
		"multipartmux boundary=" + boundary + " ! fdsink fd=3 sync=false")
}

var sizeLine = regexp.MustCompile(boundary + `\.GstPad:src: caps = .*width=\(int\)([0-9]{1,5}),.*height=\(int\)([0-9]{1,5})`)

// read lê a imagem que o GNOME oferece. Sem a primeira a tempo, liga de novo.
func (s *Screen) read(node uint32) error {
	if err := s.launch(node); err != nil {
		return err
	}
	wait, total := retryAfter, openTime
	go func() {
		for waited := wait; waited < total; waited += wait {
			time.Sleep(wait)
			s.mu.Lock()
			settled := s.seq > 0 || s.err != nil || s.closing
			s.mu.Unlock()
			if settled || s.launch(node) != nil {
				return
			}
		}
	}()
	return nil
}

// launch abre o gst-launch, no lugar do que houver.
func (s *Screen) launch(node uint32) error {
	frames, w, err := os.Pipe()
	if err != nil {
		return err
	}
	said := &bytes.Buffer{}                        // só se lê depois do fim dele
	gst := exec.Command(gstPath, gstArgs(node)...) // #nosec G204 -- programa fixo; o número veio do GNOME
	gst.Stderr, gst.ExtraFiles = said, []*os.File{w}
	talk, err := gst.StdoutPipe()
	if err == nil {
		if err = gst.Start(); err != nil {
			err = fmt.Errorf("falta o gst-launch-1.0, que lê a imagem: %w", err)
		}
	}
	_ = w.Close()
	if err != nil {
		_ = frames.Close()
		return err
	}
	s.mu.Lock()
	before := s.gst
	s.gst = gst
	s.mu.Unlock()
	if before != nil {
		_ = before.Process.Kill()
	}
	go func() {
		for l := bufio.NewScanner(talk); l.Scan(); {
			if m := sizeLine.FindStringSubmatch(l.Text()); m != nil {
				width, _ := strconv.Atoi(m[1])
				height, _ := strconv.Atoi(m[2])
				s.mu.Lock()
				s.size = image.Pt(width, height)
				s.changed.Broadcast()
				s.mu.Unlock()
			}
		}
	}()
	go func() {
		defer frames.Close()
		r := bufio.NewReader(frames)
		var next []byte
		for {
			if next, err = readFrame(r, next); err != nil {
				_ = gst.Process.Kill()
				_ = gst.Wait()
				time.Sleep(wakePause) // quando é o GNOME que encerra, o aviso dele chega junto
				s.mu.Lock()
				over := s.closing || s.gst != gst // já há outro no lugar deste
				s.mu.Unlock()
				if over {
					return
				}
				lines := strings.Split(strings.TrimSpace(said.String()), "\n")
				s.fail(fmt.Errorf("a leitura da tela parou: %s (%w)", strings.TrimSpace(lines[len(lines)-1]), err))
				return
			}
			s.mu.Lock()
			s.raw, next, s.seq = next, s.raw, s.seq+1
			s.changed.Broadcast()
			s.mu.Unlock()
			time.Sleep(framePace)
		}
	}()
	return nil
}

// readFrame lê uma imagem da saída do multipartmux: linhas de cabeçalho, uma linha vazia e os bytes que o Content-Length diz. b é reaproveitado.
func readFrame(r *bufio.Reader, b []byte) ([]byte, error) {
	size := -1
	for {
		line, err := r.ReadSlice('\n')
		if err != nil {
			return nil, err
		}
		text := strings.TrimRight(string(line), "\r\n")
		if name, v, ok := strings.Cut(text, ":"); ok && strings.EqualFold(name, "Content-Length") {
			if size, err = strconv.Atoi(strings.TrimSpace(v)); err != nil || size < 1 || size > maxFrame {
				return nil, fmt.Errorf("imagem de %q bytes", v)
			}
		}
		if text == "" && size > 0 {
			break
		}
	}
	if cap(b) < size {
		b = make([]byte, size)
	}
	b = b[:size]
	_, err := io.ReadFull(r, b)
	return b, err
}

// Capture devolve a última imagem; na primeira vez, espera ela chegar. A imagem vale até a próxima chamada.
func (s *Screen) Capture() (*image.RGBA, error) {
	late := false
	timer := time.AfterFunc(openTime, func() {
		s.mu.Lock()
		late = true
		s.changed.Broadcast()
		s.mu.Unlock()
	})
	defer timer.Stop()
	s.mu.Lock()
	defer s.mu.Unlock()
	for !s.ready() && s.err == nil && !late {
		s.changed.Wait()
	}
	switch {
	case s.err != nil:
		return nil, s.err
	case !s.ready():
		return nil, errors.New("o GNOME não mandou a imagem a tempo")
	case s.img != nil && s.seen == s.seq:
		return s.img, nil
	}
	if s.img == nil || s.img.Rect.Size() != s.size {
		s.img = image.NewRGBA(image.Rectangle{Max: s.size})
	}
	from, to := s.raw, s.img.Pix
	for i := 0; i+3 < len(from) && i+3 < len(to); i += 4 {
		to[i], to[i+1], to[i+2], to[i+3] = from[i+2], from[i+1], from[i], 255
	}
	s.seen = s.seq
	return s.img, nil
}

func (s *Screen) notify(method string, args ...any) error {
	ctx, cancel := context.WithTimeout(context.Background(), callTime)
	defer cancel()
	return s.session.CallWithContext(ctx, remoteName+".Session."+method, 0, args...).Err
}

// first diz se é a primeira vez. Num computador sem mouse ou sem teclado ligado, os programas só ficam sabendo que agora há um no primeiro toque, que
// se perde: quem chama gasta nele um que não faz nada, e espera.
func first(done *bool) bool {
	was := *done
	*done = true
	return !was
}

// Click põe o ponteiro no lugar, em pontos da imagem, e clica. times: 2 é o duplo.
func (s *Screen) Click(at image.Point, right bool, times int) error {
	button := int32(buttonLeft)
	if right {
		button = buttonRight
	}
	move := func(x int) error {
		return s.notify("NotifyPointerMotionAbsolute", string(s.stream), float64(x), float64(at.Y))
	}
	if first(&s.mouse) {
		_ = move(max(at.X-1, 0))
		time.Sleep(wakePause)
	}
	err := move(at.X)
	for range times {
		if err != nil {
			return err
		}
		err = errors.Join(s.notify("NotifyPointerButton", button, true), s.notify("NotifyPointerButton", button, false))
	}
	return err
}

// Scroll rola: para cima, com n positivo.
func (s *Screen) Scroll(n int) error {
	if first(&s.mouse) {
		_ = s.notify("NotifyPointerMotionRelative", 1.0, 0.0)
		time.Sleep(wakePause)
		_ = s.notify("NotifyPointerMotionRelative", -1.0, 0.0)
	}
	const vertical = uint32(0)
	return s.notify("NotifyPointerAxisDiscrete", vertical, int32(-n)) // #nosec G115 -- de -10 a 10; para o GNOME, positivo é para baixo
}

// Press aperta uma combinação: os modificadores e, por último, a tecla.
func (s *Screen) Press(keys ...x11.Keysym) error {
	var err error
	if first(&s.keyboard) {
		err = s.Press(x11.KeyShift)
		time.Sleep(wakePause)
	}
	last := len(keys) - 1
	hold := func() {
		if last > 0 {
			time.Sleep(holdPause)
		}
	}
	hold() // a letra de antes também precisa ter chegado
	for i, k := range keys {
		if i == last {
			hold()
		}
		err = errors.Join(err, s.notify("NotifyKeyboardKeysym", uint32(k), true))
	}
	hold()
	for _, k := range slices.Backward(keys) {
		err = errors.Join(err, s.notify("NotifyKeyboardKeysym", uint32(k), false))
	}
	hold()
	return err
}

// Close encerra o compartilhamento.
func (s *Screen) Close() error {
	if s.session != nil {
		_ = s.notify("Stop")
	}
	s.fail(ErrStopped)
	s.mu.Lock()
	gst := s.gst
	s.mu.Unlock()
	if gst != nil {
		_ = gst.Process.Kill()
	}
	return s.bus.Close()
}
