package chatwin

import (
	"context"
	"errors"
	"fmt"
	"runtime"
	"sync"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

// As medidas, a 100% de zoom.
const (
	winW, winH = 392, 580
	headH      = 78
	safeH      = 34
	pad        = 14
	chipH      = 34
	sendW      = 42
	footH      = 34
	bubbleW    = 84 // a bolinha, com a sombra
)

// Os botões.
const (
	idMin = 1 + iota
	idSend
	idEnd
	idEdit
	idList
	idChip // e os seguintes
)

// Os relógios.
const (
	tickAttention = 1 + iota
	tickSlide
	tickEnd
	tickGlow
)

// Window é a janela da conversa. Os métodos valem de qualquer goroutine.
type Window struct {
	host  Host
	ready chan error
	stop  chan struct{} // o programa está acabando
	done  chan struct{}

	mu      sync.Mutex
	wnd     uintptr
	views   []View // as que chegaram, e a janela ainda não leu
	outcome *sent  // como foi a última mensagem
	closed  bool
}

type sent struct{ text, problem string }

// Start abre a linha da janela, ainda sem mostrar nada. Ela vive até o fim de ctx.
func Start(ctx context.Context, h Host) (*Window, error) {
	w := &Window{host: h, ready: make(chan error, 1), stop: make(chan struct{}), done: make(chan struct{})}
	go w.run()
	if err := <-w.ready; err != nil {
		return nil, err
	}
	context.AfterFunc(ctx, func() { close(w.stop); w.post(wmClose) })
	return w, nil
}

// Done se fecha quando a janela acaba.
func (w *Window) Done() <-chan struct{} { return w.done }

// Show leva à janela a conversa como ela está. A conversa nova aparece na tela; a que já estava é atualizada. false: não há mais janela.
func (w *Window) Show(v View) bool {
	w.mu.Lock()
	w.views = append(w.views, v)
	w.mu.Unlock()
	return w.post(wmUpdate)
}

// Reveal traz a janela para a frente, com o teclado: a pessoa pediu.
func (w *Window) Reveal() bool { return w.post(wmReveal) }

func (w *Window) post(m uintptr) bool {
	w.mu.Lock()
	h, closed := w.wnd, w.closed
	w.mu.Unlock()
	if h == 0 || closed {
		return false
	}
	r, _, _ := procPostMessage.Call(h, m, 0, 0)
	return r != 0
}

type mode int

const (
	hidden mode = iota
	open
	bubble
)

// ui é o que só a linha da janela toca.
type ui struct {
	w                    *Window
	main, list, edit     uintptr
	buttons              map[uintptr]*button
	view                 View
	mode                 mode
	mon                  Monitor
	fonts                *fonts
	theme                Theme
	editBrush            uintptr
	back, listBack       *surface
	at                   layout
	rows                 []row
	height, scroll       int // da lista
	unread               bool
	lines                int // do campo de escrever
	att                  Attention
	busy                 bool
	problem              string
	confirmEnd           bool
	moved                bool // a pessoa arrastou a janela
	cards                []*card
	dot                  *card
	glow                 []*strip
	glowAt               time.Time
	slideAt              time.Time
	shake                bool
	target               Rect
	placing              bool // a janela está indo para um monitor que já se conhece
	endedAt              time.Time
	hoverList, dragThumb bool
	thumbFrom, thumbY    int
}

type button struct {
	id        int
	text      string
	hover     bool
	old       uintptr
	face      *surface
	invisible bool
}

type layout struct {
	head, safe, list, chips, input, edit, send, foot, end, min Rect
	chip                                                       []Rect
}

var (
	theUI     *ui // uma janela por processo
	classOnce sync.Once
	classErr  error
	instance  windows.Handle

	mainProcPtr, listProcPtr, cardProcPtr, stripProcPtr, childProcPtr uintptr
)

const (
	mainClass  = "patchdConversa"
	listClass  = "patchdConversaLista"
	cardClass  = "patchdConversaCartao"
	stripClass = "patchdConversaMoldura"
)

func registerClasses() error {
	classOnce.Do(func() {
		if err := windows.GetModuleHandleEx(0, nil, &instance); err != nil {
			classErr = err
			return
		}
		mainProcPtr, listProcPtr = windows.NewCallback(mainProc), windows.NewCallback(listProc)
		cardProcPtr, stripProcPtr, childProcPtr = windows.NewCallback(cardProc), windows.NewCallback(stripProc), windows.NewCallback(childProc)
		arrow, _, _ := procLoadCursor.Call(0, 32512)
		hand, _, _ := procLoadCursor.Call(0, 32649)
		icon, _, _ := procLoadImage.Call(uintptr(instance), 1, 1, 0, 0, 0x40) // o ícone da Central
		for _, c := range []struct {
			name   string
			proc   uintptr
			style  uint32
			cursor uintptr
		}{{mainClass, mainProcPtr, csHRedraw | csVRedraw | csDropShadow, arrow}, {listClass, listProcPtr, csHRedraw | csVRedraw, arrow},
			{cardClass, cardProcPtr, 0, hand}, {stripClass, stripProcPtr, 0, arrow}} {
			wc := wndClassEx{Style: c.style, WndProc: c.proc, Instance: uintptr(instance), Cursor: c.cursor, ClassName: utf16(c.name), Icon: icon, IconSm: icon}
			wc.Size = uint32(unsafe.Sizeof(wc))
			if r, _, err := procRegisterClassEx.Call(uintptr(unsafe.Pointer(&wc))); r == 0 {
				classErr = fmt.Errorf("RegisterClassEx %s: %w", c.name, err)
				return
			}
		}
	})
	return classErr
}

func create(ex uintptr, class, title string, style uintptr, r Rect, parent uintptr, id int) uintptr {
	h, _, _ := procCreateWindowEx.Call(ex, uintptr(unsafe.Pointer(utf16(class))), uintptr(unsafe.Pointer(utf16(title))), style,
		uintptr(r.X0), uintptr(r.Y0), uintptr(r.W()), uintptr(r.H()), parent, uintptr(id), uintptr(instance), 0)
	return h
}

func (w *Window) run() {
	runtime.LockOSThread() // as janelas e as mensagens delas ficam na mesma linha
	defer runtime.UnlockOSThread()
	defer close(w.done)
	defer func() {
		w.mu.Lock()
		w.closed = true
		w.mu.Unlock()
	}()
	// Cada tela com o seu zoom, sem a imagem esticada. Vale só para esta linha; o Windows antigo não tem, e estica.
	if procSetThreadDpi.Find() == nil {
		for _, c := range []int{-4, -3} { // por monitor, versão 2 e versão 1
			if r, _, _ := procSetThreadDpi.Call(uintptr(c)); r != 0 {
				break
			}
		}
	}
	if err := registerClasses(); err != nil {
		w.ready <- err
		return
	}
	u := &ui{w: w, buttons: map[uintptr]*button{}, lines: 1}
	if theUI != nil { // uma por programa: os procedimentos das janelas não levam estado
		w.ready <- errors.New("a janela da conversa já existe")
		return
	}
	theUI = u
	defer func() { theUI = nil }()
	if err := u.build(); err != nil {
		w.ready <- err
		return
	}
	w.mu.Lock()
	w.wnd = u.main
	w.mu.Unlock()
	w.ready <- nil
	var m message
	for {
		r, _, _ := procGetMessage.Call(uintptr(unsafe.Pointer(&m)), 0, 0, 0)
		if int32(r) <= 0 { // #nosec G115 -- um BOOL: 0 é o fim, -1 é erro
			return
		}
		if u.key(&m) {
			continue
		}
		_, _, _ = procTranslateMessage.Call(uintptr(unsafe.Pointer(&m)))
		_, _, _ = procDispatchMessage.Call(uintptr(unsafe.Pointer(&m)))
	}
}

// screens são os monitores, com o tamanho de texto que a pessoa escolheu somado ao zoom de cada um.
func screens() []Monitor {
	l, t := monitors(), textScale()
	for i := range l {
		l[i].DPI = int(float64(l[i].DPI) * t)
	}
	return l
}

func (u *ui) build() error {
	m, ok := monitorOf(screens(), whereThePersonIs())
	if !ok {
		return errors.New("não há monitor")
	}
	u.mon = m
	u.main = create(wsExTopmost|wsExAppWindow, mainClass, "Conversa com a TI", wsPopup|wsClipChildren|wsMinimizeBox|wsSysMenu, m.Corner(winW, winH), 0, 0)
	if u.main == 0 {
		return errors.New("a janela da conversa não foi criada")
	}
	u.list = create(0, listClass, "Mensagens", wsChild|wsVisible|wsTabStop, Rect{0, 0, 10, 10}, u.main, idList)
	u.edit = create(0, "EDIT", "", wsChild|wsVisible|wsTabStop|esMultiline|esAutoVScroll, Rect{0, 0, 10, 10}, u.main, idEdit)
	if u.list == 0 || u.edit == 0 {
		return errors.New("a lista ou o campo da conversa não foi criado")
	}
	_, _, _ = procSendMessage.Call(u.edit, emLimitText, maxText, 0)
	u.subclass(u.edit, &button{id: idEdit})
	texts := []struct {
		id   int
		text string
	}{{idMin, "Minimizar a conversa"}, {idSend, "Enviar"}, {idEnd, "Encerrar a conversa"}}
	for i, q := range quick {
		texts = append(texts, struct {
			id   int
			text string
		}{idChip + i, q})
	}
	for _, t := range texts {
		h := create(0, "BUTTON", t.text, wsChild|wsVisible|wsTabStop|bsOwnerDraw, Rect{0, 0, 10, 10}, u.main, t.id)
		if h == 0 {
			return errors.New("um botão da conversa não foi criado")
		}
		u.subclass(h, &button{id: t.id, text: t.text})
	}
	const dwmRound, round = 33, 2 // os cantos redondos do Windows 11; no 10, a janela fica reta
	v := uint32(round)
	if procDwmSetWindowAttribute.Find() == nil {
		_, _, _ = procDwmSetWindowAttribute.Call(u.main, dwmRound, uintptr(unsafe.Pointer(&v)), 4)
	}
	u.restyle()
	return nil
}

const maxText = 1000 // protocol.MaxTalkText

func (u *ui) subclass(h uintptr, b *button) {
	const gwlpWndProc = ^uintptr(3) // -4
	u.buttons[h] = b
	b.old, _, _ = procSetWindowLongPtr.Call(h, gwlpWndProc, childProcPtr)
}

func (u *ui) byID(id int) uintptr {
	for h, b := range u.buttons {
		if b.id == id {
			return h
		}
	}
	return 0
}

// restyle refaz as letras e as cores: outro monitor, outro zoom, outro tema.
func (u *ui) restyle() {
	old := u.fonts
	u.fonts = newFonts(u.mon.scale())
	switch {
	case highContrast():
		u.theme = contrastTheme()
	case u.view.Dark && preferDark():
		u.theme = dark
	default:
		u.theme = light
	}
	if u.editBrush != 0 {
		_, _, _ = procDeleteObject.Call(u.editBrush)
	}
	u.editBrush, _, _ = procCreateSolidBrush.Call(u.theme.Panel.ref())
	_, _, _ = procSendMessage.Call(u.edit, wmSetFont, u.fonts.body, 1)
	_, _, _ = procSendMessage.Call(u.edit, emSetMargins, 3, 0)
	old.free()
	u.arrange()
}

// strip é a faixa embaixo do cabeçalho: o que não foi, onde responder ao pedido, ou o lembrete.
func (u *ui) strip() (text string, warn bool) {
	if u.problem != "" {
		return u.problem, true
	}
	return u.view.safety()
}

func (u *ui) showChips() bool { return u.view.Ended == "" && !u.view.answered() && !u.busy }

// arrange calcula o lugar de tudo e move os controles.
func (u *ui) arrange() {
	w, h := clientSize(u.main)
	px, a := u.mon.px, layout{}
	a.head = Rect{0, 0, w, px(headH)}
	a.min = Rect{w - px(46), px(12), w - px(12), px(46)}
	sh := px(safeH)
	if text, warn := u.strip(); warn {
		s := newSurface(1, 1)
		_, th := s.measure(u.fonts.chip, text, w-px(2*pad+30), dtWordBreak)
		s.free()
		sh = max(sh, th+px(18))
	}
	a.safe = Rect{0, a.head.Y1, w, a.head.Y1 + sh}
	a.foot = Rect{0, h - px(footH), w, h}
	lines := min(max(u.lines, 1), 4)
	eh := lines*u.fonts.line + px(22)
	a.input = Rect{px(pad), a.foot.Y0 - eh, w - px(pad), a.foot.Y0}
	a.send = Rect{a.input.X1 - px(4) - px(sendW-8), a.input.Y1 - px(4) - px(sendW-8), a.input.X1 - px(4), a.input.Y1 - px(4)}
	a.edit = Rect{a.input.X0 + px(14), a.input.Y0 + px(11), a.send.X0 - px(8), a.input.Y1 - px(11)}
	a.end = Rect{px(pad) - px(8), a.foot.Y0 + px(4), px(pad) + px(190), a.foot.Y1 - px(4)}
	bottom := a.input.Y0 - px(10)
	if u.showChips() {
		a.chips = Rect{px(pad), bottom - px(chipH), w - px(pad), bottom}
		x, s := a.chips.X0, newSurface(1, 1)
		for _, q := range quick {
			tw, _ := s.measure(u.fonts.chip, q, 1000, dtSingleLine)
			c := Rect{x, a.chips.Y0, min(x+tw+px(26), a.chips.X1), a.chips.Y1}
			a.chip = append(a.chip, c)
			x = c.X1 + px(8)
		}
		s.free()
		bottom = a.chips.Y0 - px(8)
	}
	a.list = Rect{1, a.safe.Y1, w - 1, max(bottom, a.safe.Y1+px(40))} // a borda da janela fica à mostra
	u.at = a

	over := u.view.Ended != ""
	place := func(id int, r Rect, shown bool) {
		h := u.byID(id)
		b := u.buttons[h]
		_, _, _ = procMoveWindow.Call(h, uintptr(r.X0), uintptr(r.Y0), uintptr(max(r.W(), 0)), uintptr(max(r.H(), 0)), 1)
		if on := shown && r.W() > 0; b.invisible == on {
			b.invisible = !on
			_, _, _ = procShowWindow.Call(h, map[bool]uintptr{true: swShowNoActivate, false: swHide}[on])
		}
	}
	place(idMin, a.min, true)
	place(idSend, a.send, !over)
	place(idEdit, a.edit, !over)
	place(idEnd, a.end, !over)
	for i := range quick {
		if i < len(a.chip) {
			place(idChip+i, a.chip[i], a.chip[i].W() > px(40))
		} else {
			place(idChip+i, Rect{}, false)
		}
	}
	if focus, _, _ := procGetFocus.Call(); over && focus != 0 && (focus == u.edit || focus == u.byID(idSend) || focus == u.byID(idEnd)) {
		_, _, _ = procSetFocus.Call(u.byID(idMin)) // o que estava com o teclado saiu da tela
	}
	_, _, _ = procMoveWindow.Call(u.list, uintptr(a.list.X0), uintptr(a.list.Y0), uintptr(a.list.W()), uintptr(a.list.H()), 1)
	u.flow()
	u.repaint()
}

func (u *ui) repaint() {
	u.draw()
	invalidate(u.main)
	invalidate(u.list)
	for h := range u.buttons {
		invalidate(h)
	}
}

// draw desenha o fundo da janela; os botões copiam dele o pedaço em que estão.
func (u *ui) draw() {
	w, h := clientSize(u.main)
	u.back = u.back.reuse(w, h)
	s, t, f, px, a := u.back, u.theme, u.fonts, u.mon.px, u.at
	fx := func(r Rect) Box { return Box{float64(r.X0), float64(r.Y0), float64(r.X1), float64(r.Y1)} }
	k := u.mon.scale()
	s.Clear(t.Back)
	s.Gradient(fx(a.head), Radii{}, t.Head, t.Head2)

	cy := float64(a.head.H()) / 2
	r := 23 * k
	cx := float64(px(pad)) + r
	s.avatar(f, cx, cy, r, initials(u.view.By), t.HeadText, t.Head2)
	dot := Color(0x35c46a)
	if u.view.Lost {
		dot = 0xf5b83d
	}
	if u.view.Ended != "" {
		dot = 0x9aa7bb
	}
	ring, rr := Circle(cx+r*.72, cy+r*.72, 7*k)
	s.Fill(ring, rr, t.Head.Mix(t.Head2, .3), 1)
	mark, mr := Circle(cx+r*.72, cy+r*.72, 5*k)
	s.Fill(mark, mr, dot, 1)
	x := int(cx+r) + px(12)
	s.text(f.title, Rect{x, int(cy) - px(23), a.min.X0 - px(6), int(cy) + px(1)}, u.view.By, t.HeadText, dtSingleLine|dtVCenter|dtEndEllipsis)
	s.text(f.small, Rect{x, int(cy) + px(2), a.min.X0 - px(6), int(cy) + px(21)}, u.view.status(), t.HeadMuted, dtSingleLine|dtVCenter|dtEndEllipsis)

	text, warn := u.strip()
	bg, fg, font := t.Safe, t.SafeText, f.small
	if warn {
		bg, fg, font = t.Warn, t.WarnText, f.chip
	}
	s.Fill(fx(a.safe), Radii{}, bg, 1)
	iy := float64(a.safe.Y0+a.safe.Y1) / 2
	shield(s.Canvas, float64(px(pad+8)), iy, 8*k, fg, bg)
	tx := Rect{px(pad + 24), a.safe.Y0, w - px(pad), a.safe.Y1}
	if warn {
		_, th := s.measure(font, text, tx.W(), dtWordBreak)
		tx.Y0 += (a.safe.H() - th) / 2
		s.text(font, tx, text, fg, dtWordBreak)
	} else {
		s.text(font, tx, text, fg, dtSingleLine|dtVCenter|dtEndEllipsis)
	}

	if u.view.Ended != "" {
		s.text(f.body, Rect{px(pad), a.input.Y0 - px(4), w - px(pad), h - px(8)}, u.view.Ended, t.Muted, dtWordBreak|dtCenter)
	} else {
		b := fx(a.input)
		s.Fill(b, All(21*k), t.Panel, 1)
		edge, width := t.Border, 1*k
		if fc, _, _ := procGetFocus.Call(); fc == u.edit {
			edge, width = t.Accent, 1.6*k
		}
		s.Stroke(b, All(21*k), width, edge, 1)
		hint, hc := "Enter envia", t.Muted
		if u.problem != "" {
			hint, hc = "Não enviada", t.Badge
		} else if u.busy {
			hint = "Enviando…"
		}
		s.text(f.small, Rect{a.end.X1 - px(60), a.foot.Y0, w - px(pad+2), a.foot.Y1}, hint, hc, dtSingleLine|dtVCenter|dtRight|dtEndEllipsis)
	}
	s.Stroke(Box{0, 0, float64(w), float64(h)}, Radii{}, max(k, 1), t.Border.Mix(t.Head2, .25), 1)
}

// shield é o escudo do lembrete, com o visto.
func shield(c *Canvas, x, y, r float64, col, bg Color) {
	c.Poly(col, x, y-r, x+r*.85, y-r*.62, x+r*.8, y+r*.15, x+r*.45, y+r*.65, x, y+r, x-r*.45, y+r*.65, x-r*.8, y+r*.15, x-r*.85, y-r*.62)
	c.Line(x-r*.36, y+r*.02, x-r*.08, y+r*.3, r*.24, bg)
	c.Line(x-r*.08, y+r*.3, x+r*.4, y-r*.28, r*.24, bg)
}

// drawButton desenha um botão, em cima do pedaço do fundo em que ele está.
func (u *ui) drawButton(b *button, di *drawItem) {
	w, h := int(di.Rect.Right), int(di.Rect.Bottom)
	b.face = b.face.reuse(w, h)
	s, t, f, k := b.face, u.theme, u.fonts, u.mon.scale()
	var at Rect
	switch {
	case b.id == idMin:
		at = u.at.min
	case b.id == idSend:
		at = u.at.send
	case b.id == idEnd:
		at = u.at.end
	case b.id-idChip < len(u.at.chip):
		at = u.at.chip[b.id-idChip]
	}
	if u.back != nil {
		s.Copy(u.back.Canvas, at.X0, at.Y0)
	}
	box := Box{0, 0, float64(w), float64(h)}
	cx, cy := box.Center()
	down := di.State&odsSelected != 0
	ringCol := t.Ring
	radius := float64(h) / 2
	switch b.id {
	case idMin:
		ringCol, radius = t.HeadText, 9*k
		if b.hover || down {
			s.Fill(box, All(radius), t.HeadText, map[bool]float64{true: .28, false: .16}[down])
		}
		if u.view.Ended != "" {
			s.Line(cx-5*k, cy-5*k, cx+5*k, cy+5*k, 1.8*k, t.HeadText)
			s.Line(cx-5*k, cy+5*k, cx+5*k, cy-5*k, 1.8*k, t.HeadText)
		} else {
			s.Line(cx-6*k, cy, cx+6*k, cy, 1.8*k, t.HeadText)
		}
	case idSend:
		col := t.Accent
		if u.busy {
			col = t.Border
		} else if down {
			col = col.Mix(0, .25)
		} else if b.hover {
			col = col.Mix(0, .12)
		}
		s.Fill(box, All(radius), col, 1)
		plane(s.Canvas, cx, cy, 8.5*k, t.AccentText, col)
	case idEnd:
		col, text := t.Muted, "Encerrar a conversa"
		if u.confirmEnd {
			col, text = t.Badge, "Clique de novo para encerrar"
		} else if b.hover || down {
			col = t.Accent
		}
		radius = 8 * k
		s.text(f.small, Rect{int(8 * k), 0, w, h}, text, col, dtSingleLine|dtVCenter|dtEndEllipsis)
	default:
		bg := t.Panel
		if down {
			bg = t.Safe.Mix(t.Accent, .18)
		} else if b.hover {
			bg = t.Safe
		}
		s.Fill(box, All(radius), bg, 1)
		s.Stroke(box, All(radius), max(k, 1), t.Accent, .55)
		s.text(f.chip, Rect{0, 0, w, h - 1}, b.text, t.Accent.Mix(t.TheirsText, .15), dtCenter|dtVCenter|dtSingleLine)
	}
	if di.State&odsFocus != 0 {
		s.Stroke(box.Inset(k), All(radius), 2*k, ringCol, 1)
	}
	s.show(di.DC)
}

// plane é o aviãozinho do Enviar.
func plane(c *Canvas, x, y, r float64, col, bg Color) {
	c.Poly(col, x-r*.85, y-r*.85, x+r*1.05, y, x-r*.85, y+r*.85, x-r*.5, y)
	c.Line(x-r*.5, y, x+r*.25, y, r*.2, bg)
}

func mainProc(h, m, wp, lp uintptr) uintptr {
	u := theUI
	if u == nil || u.main != 0 && u.main != h {
		r, _, _ := procDefWindowProc.Call(h, m, wp, lp)
		return r
	}
	switch m {
	case wmPaint:
		var ps paintStruct
		dc, _, _ := procBeginPaint.Call(h, uintptr(unsafe.Pointer(&ps)))
		if u.back != nil {
			u.back.show(dc)
		}
		_, _, _ = procEndPaint.Call(h, uintptr(unsafe.Pointer(&ps)))
		return 0
	case wmEraseBkgnd:
		return 1
	case wmDrawItem:
		di := *(**drawItem)(unsafe.Pointer(&lp)) // o Windows passa a estrutura pelo lParam
		if b := u.buttons[di.Item]; b != nil {
			u.drawButton(b, di)
		}
		return 1
	case wmCtlColorEdit, wmCtlColorStatic:
		_, _, _ = procSetTextColor.Call(wp, u.theme.Text.ref())
		_, _, _ = procSetBkColor.Call(wp, u.theme.Panel.ref())
		return u.editBrush
	case wmCommand:
		u.command(lo(wp), hi(wp))
		return 0
	case wmNCHitTest: // o cabeçalho arrasta a janela
		p := point{int32(lo(lp)), int32(hi(lp))} // #nosec G115 -- 16 bits
		_, _, _ = procScreenToClient.Call(h, uintptr(unsafe.Pointer(&p)))
		if int(p.Y) < u.at.head.Y1 {
			return htCaption
		}
		return htClient
	case 0x0231: // WM_ENTERSIZEMOVE
		u.moved = true
		killTimer(u.main, tickSlide)
		u.touch()
	case 0x0232: // WM_EXITSIZEMOVE
		u.target = windowRect(h)
	case wmActivate:
		if wp&0xffff != 0 {
			if wp&0xffff == 2 { // com o mouse
				u.touch()
			}
			if u.view.Ended == "" {
				_, _, _ = procSetFocus.Call(u.edit)
			}
			return 0
		}
	case wmMouseMove:
		tm := trackMouse{Flags: 1, Wnd: h, HoverTime: 600}
		tm.Size = uint32(unsafe.Sizeof(tm))
		_, _, _ = procTrackMouseEvent.Call(uintptr(unsafe.Pointer(&tm)))
	case wmMouseHover:
		u.hovered()
	case wmLButtonDown:
		u.touch()
	case wmSysCommand:
		if wp&0xfff0 == 0xF020 { // SC_MINIMIZE: o botão da barra de tarefas
			u.minimize()
			return 0
		}
	case wmSize:
		if wp == 1 && u.mode == open { // o Windows a minimizou (Win+D): sem a bolinha, a pessoa não a acharia mais
			_, _, _ = procPostMessage.Call(h, wmShrink, 0, 0)
		}
	case wmShrink:
		u.shrink()
		return 0
	case wmDPIChanged:
		if !u.placing {
			u.dpiChanged(lp)
		}
		return 0
	case wmDisplayChange, wmSettingChange:
		u.screensChanged()
	case wmTimer:
		u.tick(wp)
		return 0
	case wmUpdate:
		u.update()
		return 0
	case wmReveal:
		u.reveal()
		return 0
	case wmProblem:
		u.sentBack()
		return 0
	case wmClose:
		if lp == 0 && wp == 0 {
			select { // o fim do programa fecha; o Alt+F4 da pessoa só minimiza
			case <-u.w.stop:
				_, _, _ = procDestroyWindow.Call(h)
			default:
				u.minimize()
			}
		}
		return 0
	case wmDestroy:
		u.dropCards()
		u.dropGlow()
		u.dropDot()
		_, _, _ = procPostQuitMessage.Call(0)
		return 0
	}
	r, _, _ := procDefWindowProc.Call(h, m, wp, lp)
	return r
}
