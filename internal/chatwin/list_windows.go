package chatwin

import (
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

// A lista de mensagens.

type row struct {
	line   Line
	box    Rect // o balão, a partir do alto da lista
	text   Rect
	time   Rect
	shape  Radii
	inTurn bool // a de cima é da mesma pessoa
}

const sameTurn = 5 * time.Minute

// flow calcula o lugar de cada mensagem na largura de agora.
func (u *ui) flow() {
	w, page := u.at.list.W(), u.at.list.H()
	px := u.mon.px
	s := newSurface(1, 1)
	defer s.free()
	u.rows = u.rows[:0]
	y := px(14)
	lines := u.view.Lines
	for i, l := range lines {
		r := row{line: l}
		joined := func(j int) bool {
			return j >= 0 && j < len(lines) && lines[j].From == l.From && l.From != Note && l.At.Sub(lines[j].At).Abs() < sameTurn
		}
		r.inTurn = joined(i - 1)
		if i > 0 {
			y += px(map[bool]float64{true: 3, false: 12}[r.inTurn])
		}
		if l.From == Note {
			tw, th := s.measure(u.fonts.small, l.Text, w-px(2*pad+44), dtWordBreak|dtEditControl)
			x := (w - tw) / 2
			r.text = Rect{x, y + px(6), x + tw, y + px(6) + th}
			r.box = Rect{x - px(12), y, x + tw + px(12), y + th + px(12)}
			r.shape = All(float64(px(12)))
			y = r.box.Y1
			u.rows = append(u.rows, r)
			continue
		}
		tw, th := s.measure(u.fonts.body, l.Text, w*78/100-px(28), dtWordBreak|dtEditControl)
		bw, bh := tw+px(28), th+px(18)
		x := px(pad)
		if l.From == Me {
			x = w - px(pad) - bw
		}
		r.box = Rect{x, y, x + bw, y + bh}
		r.text = Rect{x + px(14), y + px(8), x + px(14) + tw + 2, y + px(8) + th}
		big, small := float64(px(17)), float64(px(5))
		r.shape = All(big)
		if l.From == Me {
			if r.inTurn {
				r.shape[1] = small
			}
			r.shape[2] = small
		} else {
			if r.inTurn {
				r.shape[0] = small
			}
			r.shape[3] = small
		}
		y = r.box.Y1
		if !joined(i + 1) {
			r.time = Rect{px(pad + 4), y + px(3), w - px(pad+4), y + px(20)}
			y = r.time.Y1
		}
		u.rows = append(u.rows, r)
	}
	u.height = y + px(10)
	u.scroll = min(max(u.scroll, 0), max(u.height-page, 0))
	u.unread = u.unread && u.scroll >= px(20)
}

// top: em que altura da janela a lista começa. As poucas mensagens ficam em cima; as muitas, no fim.
func (u *ui) top() int {
	_, page := clientSize(u.list)
	if u.height <= page {
		return 0
	}
	return page - u.height + u.scroll
}

func (u *ui) scrollBy(d int) {
	_, page := clientSize(u.list)
	u.scroll = min(max(u.scroll+d, 0), max(u.height-page, 0))
	if u.scroll < u.mon.px(20) {
		u.unread = false
	}
	invalidate(u.list)
}

func (u *ui) drawList(dc uintptr) {
	w, h := clientSize(u.list)
	u.listBack = u.listBack.reuse(w, h)
	s, t, f, px := u.listBack, u.theme, u.fonts, u.mon.px
	s.Clear(t.Back)
	top := u.top()
	k := u.mon.scale()
	move := func(r Rect) Rect { return Rect{r.X0, r.Y0 + top, r.X1, r.Y1 + top} }
	for _, r := range u.rows {
		b := move(r.box)
		if b.Y1 < -px(30) || b.Y0 > h {
			continue
		}
		box := Box{float64(b.X0), float64(b.Y0), float64(b.X1), float64(b.Y1)}
		switch r.line.From {
		case Note:
			s.Fill(box, r.shape, t.Safe, 1)
			s.text(f.small, move(r.text), r.line.Text, t.SafeText, dtWordBreak|dtEditControl|dtCenter)
		case Me:
			s.Gradient(box, r.shape, t.Mine, t.Mine2)
			s.text(f.body, move(r.text), r.line.Text, t.MineText, dtWordBreak|dtEditControl)
		default:
			s.Fill(Box{box.X0, box.Y0 + 1.5*k, box.X1, box.Y1 + 1.5*k}, r.shape, t.Border.Mix(t.Muted, .18), .6)
			s.Fill(box, r.shape, t.Theirs, 1)
			s.Stroke(box, r.shape, max(k, 1), t.Border, 1)
			s.text(f.body, move(r.text), r.line.Text, t.TheirsText, dtWordBreak|dtEditControl)
		}
		if r.time.H() > 0 {
			align := uintptr(0)
			if r.line.From == Me {
				align = dtRight
			}
			s.text(f.small, move(r.time), r.line.At.Format("15:04"), t.Muted, dtSingleLine|dtVCenter|align)
		}
	}
	if thumb, ok := u.thumb(); ok {
		tb := Box{float64(thumb.X0), float64(thumb.Y0), float64(thumb.X1), float64(thumb.Y1)}
		s.Fill(tb, All(tb.W()/2), t.Muted, map[bool]float64{true: .6, false: .28}[u.hoverList || u.dragThumb])
	}
	if u.unread {
		p := u.pill()
		box := Box{float64(p.X0), float64(p.Y0), float64(p.X1), float64(p.Y1)}
		s.Fill(box, All(box.H()/2), t.Accent, 1)
		s.text(f.chip, p, "Mensagem nova ↓", t.AccentText, dtSingleLine|dtVCenter|dtCenter)
	}
	s.show(dc)
}

func (u *ui) pill() Rect {
	w, h := clientSize(u.list)
	pw, ph := u.mon.px(150), u.mon.px(30)
	return Rect{(w - pw) / 2, h - ph - u.mon.px(8), (w + pw) / 2, h - u.mon.px(8)}
}

func (u *ui) thumb() (Rect, bool) {
	w, page := clientSize(u.list)
	if u.height <= page || page <= 0 {
		return Rect{}, false
	}
	size := max(page*page/u.height, u.mon.px(28))
	y := (page - size) * -u.top() / (u.height - page)
	return Rect{w - u.mon.px(8), y + 2, w - u.mon.px(3), y + size - 2}, true
}

func listProc(h, m, wp, lp uintptr) uintptr {
	u := theUI
	if u == nil || u.list != h {
		r, _, _ := procDefWindowProc.Call(h, m, wp, lp)
		return r
	}
	x, y := lo(lp), hi(lp)
	switch m {
	case wmPaint:
		var ps paintStruct
		dc, _, _ := procBeginPaint.Call(h, uintptr(unsafe.Pointer(&ps)))
		u.drawList(dc)
		_, _, _ = procEndPaint.Call(h, uintptr(unsafe.Pointer(&ps)))
		return 0
	case wmEraseBkgnd:
		return 1
	case wmMouseWheel:
		u.touch()
		u.scrollBy(hi(wp) * u.mon.px(60) / 120)
		return 0
	case wmLButtonDown:
		u.touch()
		_, _, _ = procSetForegroundWindow.Call(u.main)
		if p := u.pill(); u.unread && x >= p.X0 && x < p.X1 && y >= p.Y0 && y < p.Y1 {
			u.scrollBy(-u.height)
			return 0
		}
		if t, ok := u.thumb(); ok && x >= t.X0-u.mon.px(6) {
			u.dragThumb, u.thumbFrom, u.thumbY = true, u.scroll, y
			_, _, _ = procSetCapture.Call(h)
		}
		return 0
	case wmMouseMove:
		if u.dragThumb {
			if t, ok := u.thumb(); ok {
				_, page := clientSize(h)
				if free := page - t.H(); free > 0 {
					u.scroll = u.thumbFrom
					u.scrollBy(-(y - u.thumbY) * (u.height - page) / free)
				}
			}
			return 0
		}
		if !u.hoverList {
			u.hoverList = true
			invalidate(h)
		}
		tm := trackMouse{Flags: 3, Wnd: h, HoverTime: 600}
		tm.Size = uint32(unsafe.Sizeof(tm))
		_, _, _ = procTrackMouseEvent.Call(uintptr(unsafe.Pointer(&tm)))
	case wmMouseHover:
		u.hovered()
	case wmMouseLeave:
		u.hoverList = false
		invalidate(h)
	case wmLButtonUp:
		if u.dragThumb {
			u.dragThumb = false
			_, _, _ = procReleaseCapture.Call()
			invalidate(h)
		}
		return 0
	case wmRButtonUp:
		u.touch()
		u.copyMenu(x, y)
		return 0
	}
	r, _, _ := procDefWindowProc.Call(h, m, wp, lp)
	return r
}

// copyMenu: o botão direito num balão copia a mensagem.
func (u *ui) copyMenu(x, y int) {
	top := u.top()
	for _, r := range u.rows {
		if y-top < r.box.Y0 || y-top >= r.box.Y1 || x < r.box.X0 || x >= r.box.X1 {
			continue
		}
		menu, _, _ := user32.NewProc("CreatePopupMenu").Call()
		if menu == 0 {
			return
		}
		defer user32.NewProc("DestroyMenu").Call(menu)
		_, _, _ = user32.NewProc("AppendMenuW").Call(menu, 0, 1, uintptr(unsafe.Pointer(utf16("Copiar a mensagem"))))
		var p point
		_, _, _ = procGetCursorPos.Call(uintptr(unsafe.Pointer(&p)))
		_, _, _ = procSetForegroundWindow.Call(u.main)
		const returnCmd = 0x100
		if c, _, _ := user32.NewProc("TrackPopupMenu").Call(menu, returnCmd, uintptr(p.X), uintptr(p.Y), 0, u.main, 0); c == 1 { // #nosec G115 -- a coordenada pode ser negativa, e vai como está
			u.copy(r.line.Text)
		}
		return
	}
}

func (u *ui) copy(text string) {
	const moveable, unicodeText = 0x2, 13
	b, err := windows.UTF16FromString(text)
	if err != nil {
		return
	}
	if r, _, _ := user32.NewProc("OpenClipboard").Call(u.main); r == 0 {
		return
	}
	defer user32.NewProc("CloseClipboard").Call()
	_, _, _ = user32.NewProc("EmptyClipboard").Call()
	mem, _, _ := procGlobalAlloc.Call(moveable, uintptr(len(b)*2))
	if mem == 0 {
		return
	}
	ptr, _, _ := kernel32.NewProc("GlobalLock").Call(mem)
	if ptr == 0 {
		return
	}
	copy(unsafe.Slice(*(**uint16)(unsafe.Pointer(&ptr)), len(b)), b)
	_, _, _ = kernel32.NewProc("GlobalUnlock").Call(mem)
	_, _, _ = user32.NewProc("SetClipboardData").Call(unicodeText, mem) // a memória passa a ser do Windows
}
