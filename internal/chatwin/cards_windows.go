package chatwin

import (
	"math"
	"time"
	"unsafe"
)

// O que chama a pessoa fora da janela: o cartão nos outros monitores, a moldura em todos e a bolinha da conversa minimizada. São janelas soltas, que não
// recebem o teclado; a moldura nem o mouse.

const (
	cardW, cardH = 380, 132 // com a sombra em volta
	cardEdge     = 14
	glowDepth    = 26
	glowBeat     = 1100 * time.Millisecond // devagar: luz que pisca depressa faz mal a algumas pessoas
	glowBeats    = 4
)

const attentionColor = Color(0xff8a1f)

type card struct {
	wnd        uintptr
	mon        Monitor
	at         Rect
	fonts      *fonts
	face       *surface
	hover      bool
	hoverClose bool
	dot        bool
	ask        bool // o do pedido: não abre a conversa
}

func layered(ex uintptr, class, title string, r Rect) uintptr {
	return create(ex|wsExLayered|wsExTopmost|wsExToolWindow|wsExNoActivate, class, title, wsPopup, r, 0, 0)
}

func (u *ui) showCards() {
	u.dropCards()
	_, text := u.view.lastIT()
	title, on := u.view.By+", da equipe de TI, está falando com você: "+oneLine(text), screens()
	if a := u.view.Ask; !a.None() {
		title = a.By + ", da equipe de TI, pede para " + a.What + ". Responda Sim ou Não na pergunta do Windows."
	}
	if u.mode == open {
		on = others(on, u.mon.Handle)
	}
	for _, m := range on {
		c := &card{mon: m, at: m.Corner(cardW, cardH), fonts: newFonts(m.scale()), ask: !u.view.Ask.None()}
		c.wnd = layered(0, cardClass, title, c.at)
		if c.wnd == 0 {
			c.fonts.free()
			continue
		}
		u.cards = append(u.cards, c)
		u.drawCard(c)
		_, _, _ = procShowWindow.Call(c.wnd, swShowNoActivate)
	}
}

func (u *ui) dropCards() {
	l := u.cards
	u.cards = nil
	for _, c := range l {
		c.drop()
	}
}

func (c *card) drop() {
	_, _, _ = procDestroyWindow.Call(c.wnd)
	c.face.free()
	c.fonts.free()
}

func (u *ui) drawCard(c *card) {
	if c.dot {
		u.drawDot(c)
		return
	}
	c.face = c.face.reuse(c.at.W(), c.at.H())
	s, t, f, k, px := c.face, u.theme, c.fonts, c.mon.scale(), c.mon.px
	who, msg := u.view.By, ""
	if _, text := u.view.lastIT(); c.ask {
		who = u.view.Ask.By
	} else {
		msg = oneLine(text)
	}
	e := float64(px(cardEdge))
	body := Box{e, e * .6, float64(s.W) - e, float64(s.H) - e*1.3}
	s.Clear(t.Panel)
	s.Fill(Box{body.X0, body.Y0, body.X0 + 6*k, body.Y1}, Radii{}, attentionColor, 1)
	r := 22 * k
	cx, cy := body.X0+18*k+r, body.Y0+16*k+r
	s.avatar(f, cx, cy, r, initials(who), t.Accent, t.AccentText)
	x := int(cx+r) + px(12)
	right := int(body.X1) - px(12)
	y := int(body.Y0)
	s.text(f.bold, Rect{x, y + px(11), right - px(22), y + px(32)}, who+", da TI", t.Text, dtSingleLine|dtVCenter|dtEndEllipsis)
	if c.ask {
		s.text(f.small, Rect{x, y + px(34), right, y + px(94)}, "Pede para "+u.view.Ask.What+". Responda Sim ou Não na pergunta do Windows; ela pode estar em outro monitor.", t.Text, dtWordBreak|dtEditControl)
		u.finishCard(c, body)
		return
	}
	s.text(f.small, Rect{x, y + px(33), right, y + px(52)}, msg, t.Muted, dtSingleLine|dtVCenter|dtEndEllipsis)
	b := Rect{x, y + px(60), x + px(128), y + px(90)}
	col := t.Accent
	if c.hover && !c.hoverClose {
		col = col.Mix(0, .12)
	}
	s.Fill(Box{float64(b.X0), float64(b.Y0), float64(b.X1), float64(b.Y1)}, All(15*k), col, 1)
	s.text(f.chip, b, "Responder aqui", t.AccentText, dtSingleLine|dtVCenter|dtCenter)
	s.text(f.small, Rect{b.X1 + px(10), b.Y0, right, b.Y1}, "A TI está chamando", t.Muted, dtSingleLine|dtVCenter|dtEndEllipsis)
	u.finishCard(c, body)
}

// finishCard põe o × e a borda, e recorta com a sombra.
func (u *ui) finishCard(c *card, body Box) {
	s, t, k := c.face, u.theme, c.mon.scale()
	z := c.closeBox()
	zx, zy := z.Center()
	if c.hoverClose {
		s.Fill(z, All(7*k), t.Border, 1)
	}
	s.Line(zx-4*k, zy-4*k, zx+4*k, zy+4*k, 1.6*k, t.Muted)
	s.Line(zx-4*k, zy+4*k, zx+4*k, zy-4*k, 1.6*k, t.Muted)
	s.Stroke(body, All(14*k), max(k, 1), t.Border, 1)
	s.Cutout(body, All(14*k), float64(c.mon.px(cardEdge))*.95, .34)
	s.compose(c.wnd, c.at, 255)
}

func (c *card) closeBox() Box {
	k := c.mon.scale()
	e := float64(c.mon.px(cardEdge))
	x, y := float64(c.at.W())-e-10*k, e*.6+10*k
	return Box{x - 24*k, y, x, y + 24*k}
}

func cardProc(h, m, wp, lp uintptr) uintptr {
	u := theUI
	var c *card
	if u != nil {
		if u.dot != nil && u.dot.wnd == h {
			c = u.dot
		}
		for _, o := range u.cards {
			if o.wnd == h {
				c = o
			}
		}
	}
	if c == nil {
		r, _, _ := procDefWindowProc.Call(h, m, wp, lp)
		return r
	}
	switch m {
	case wmMouseActivate:
		return 3 // MA_NOACTIVATE: quem escolhe é o clique
	case wmMouseMove:
		over := !c.dot && c.closeBox().Contains(float64(lo(lp)), float64(hi(lp)))
		if !c.hover || over != c.hoverClose {
			c.hover, c.hoverClose = true, over
			tm := trackMouse{Flags: 2, Wnd: h}
			tm.Size = uint32(unsafe.Sizeof(tm))
			_, _, _ = procTrackMouseEvent.Call(uintptr(unsafe.Pointer(&tm)))
			u.drawCard(c)
		}
		return 0
	case wmMouseLeave:
		c.hover, c.hoverClose = false, false
		u.drawCard(c)
		return 0
	case wmLButtonUp:
		switch {
		case c.dot:
			u.reveal()
		case c.closeBox().Contains(float64(lo(lp)), float64(hi(lp))):
			u.dropCards()
			u.touch()
		case c.ask:
		default:
			u.bring(c.mon)
		}
		return 0
	}
	r, _, _ := procDefWindowProc.Call(h, m, wp, lp)
	return r
}

// --- A bolinha --------------------------------------------------------------------------------

func (u *ui) showDot() {
	u.dropDot()
	c := &card{mon: u.mon, at: u.mon.Corner(bubbleW, bubbleW), fonts: newFonts(u.mon.scale()), dot: true}
	c.wnd = layered(0, cardClass, "Abrir a conversa com "+u.view.By+", da equipe de TI", c.at)
	if c.wnd == 0 {
		c.fonts.free()
		return
	}
	u.dot = c
	u.drawDot(c)
	_, _, _ = procShowWindow.Call(c.wnd, swShowNoActivate)
}

func (u *ui) dropDot() {
	if c := u.dot; c != nil {
		u.dot = nil
		c.drop()
	}
}

func (u *ui) drawDot(c *card) {
	c.face = c.face.reuse(c.at.W(), c.at.H())
	s, t, k := c.face, u.theme, c.mon.scale()
	mid, r := float64(s.W)/2, 28*k
	if c.hover {
		r = 30 * k
	}
	b, rad := Circle(mid, mid, r)
	s.Clear(t.Head2)
	s.Gradient(b, Radii{}, t.Head, t.Head2)
	s.text(c.fonts.big, Rect{0, 0, s.W, s.H}, initials(u.view.By), t.HeadText, dtSingleLine|dtVCenter|dtCenter)
	s.Cutout(b, rad, 12*k, .4)
	if u.att.Waiting() { // a marca de mensagem nova, por cima do recorte
		x, y := mid+r*.72, mid-r*.72
		s.disc(x, y, 10*k, t.HeadText)
		s.disc(x, y, 7.5*k, t.Badge)
	}
	s.compose(c.wnd, c.at, 255)
}

// disc pinta um círculo numa imagem já recortada.
func (c *Canvas) disc(x, y, r float64, col Color) {
	b, _ := Circle(x, y, r)
	c.each(Box{b.X0 - 1, b.Y0 - 1, b.X1 + 1, b.Y1 + 1}, func(i int, px, py float64) {
		a := clamp01(.5 + r - math.Hypot(px-x, py-y))
		if a == 0 {
			return
		}
		top, old := premultiply(col, a, 0), c.Pix[i]
		var out uint32
		for sh := 0; sh < 32; sh += 8 {
			v := float64(top>>sh&255) + float64(old>>sh&255)*(1-a)
			out |= uint32(min(v+.5, 255)) << sh
		}
		c.Pix[i] = out
	})
}

// --- A moldura --------------------------------------------------------------------------------

type strip struct {
	wnd  uintptr
	at   Rect
	face *surface
}

func (u *ui) showGlow() {
	u.dropGlow()
	for _, m := range screens() {
		for edge, r := range m.Strips(glowDepth) {
			s := &strip{at: r, wnd: layered(wsExTransparent, stripClass, "", r)}
			if s.wnd == 0 {
				continue
			}
			s.face = newSurface(r.W(), r.H())
			s.face.Glow(edge, attentionColor)
			u.glow = append(u.glow, s)
		}
	}
	u.glowAt = time.Now()
	u.pulse()
	for _, s := range u.glow {
		_, _, _ = procShowWindow.Call(s.wnd, swShowNoActivate)
	}
	setTimer(u.main, tickGlow, 40)
}

// pulse acende e apaga a moldura. Sem os efeitos do Windows, ela fica acesa, parada, pelo mesmo tempo.
func (u *ui) pulse() {
	d := time.Since(u.glowAt)
	if d >= glowBeats*glowBeat {
		u.dropGlow()
		return
	}
	level := .85
	if animated() {
		level = .5 - .5*math.Cos(2*math.Pi*float64(d)/float64(glowBeat))
	}
	for _, s := range u.glow {
		s.face.compose(s.wnd, s.at, byte(level*255))
	}
}

func (u *ui) dropGlow() {
	killTimer(u.main, tickGlow)
	l := u.glow
	u.glow = nil
	for _, s := range l {
		_, _, _ = procDestroyWindow.Call(s.wnd)
		s.face.free()
	}
}

func stripProc(h, m, wp, lp uintptr) uintptr {
	r, _, _ := procDefWindowProc.Call(h, m, wp, lp)
	return r
}
