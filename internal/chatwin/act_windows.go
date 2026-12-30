package chatwin

import (
	"math"
	"strings"
	"time"
	"unsafe"
)

// O que a janela faz: aparecer, minimizar, mandar a mensagem, chamar a atenção.

// slideTime: quanto leva para a janela subir; shakeTime: para tremer.
const (
	slideTime = 220 * time.Millisecond
	shakeTime = 480 * time.Millisecond
	endHide   = time.Minute // a que acabou, e que a pessoa já viu, sai sozinha
)

func (u *ui) update() {
	u.w.mu.Lock()
	views := u.w.views
	u.w.views = nil
	u.w.mu.Unlock()
	for i := range views { // cada uma: a última de uma conversa pode vir logo antes de um pedido
		u.apply(&views[i])
	}
}

func (u *ui) apply(v *View) {
	old := u.view
	if v.ID == 0 { // só o pedido: a conversa, se há uma, fica como está
		u.view.Ask, u.view.Quiet, u.view.Dark = v.Ask, v.Quiet, v.Dark
		if v.Dark != old.Dark {
			u.restyle()
		} else if u.mode == open {
			u.arrange()
		}
		u.asking(old.Ask)
		return
	}
	defer u.asking(old.Ask)
	u.view = *v
	if v.ID != old.ID { // outra conversa
		u.att, u.problem, u.confirmEnd, u.moved, u.scroll, u.unread, u.endedAt = Attention{}, "", false, false, 0, false, time.Time{}
		u.dropCards()
		setText(u.edit, "")
		if m, ok := monitorOf(screens(), whereThePersonIs()); ok {
			u.mon = m
		}
	}
	if v.Dark != old.Dark || v.ID != old.ID {
		u.restyle()
	}
	same := v.ID == old.ID && len(v.Lines) == len(old.Lines) && v.Ended == old.Ended && v.Lost == old.Lost && v.Ask == old.Ask && v.By == old.By && v.Brand == old.Brand
	if !same {
		if v.ID == old.ID && len(v.Lines) > len(old.Lines) && u.scroll > u.mon.px(60) {
			u.unread = true // está lendo o que passou: não puxa para o fim
		} else {
			u.scroll = 0
		}
		u.arrange()
		setText(u.main, "Conversa com "+v.By+", da equipe de TI")
		setText(u.list, v.transcript())
		u.announce()
	}
	switch {
	case v.ID != old.ID, v.Ended == "" && old.Ended != "" && u.mode == hidden:
		u.place()
	case v.Ended != "" && old.Ended == "":
		u.endedAt = time.Now()
		if u.att.Waiting() || u.mode == open {
			if u.mode == bubble {
				u.reopen()
			}
		} else {
			u.hide()
		}
		u.dropGlow()
	}
	setTimer(u.main, tickAttention, 1000)
	u.attention()
}

// announce diz ao leitor de tela que a lista mudou.
func (u *ui) announce() {
	const liveRegionChanged, objidClient = 0x8019, ^uintptr(3) // -4
	_, _, _ = procNotifyWinEvent.Call(liveRegionChanged, u.list, objidClient, 0)
}

// place mostra a janela no canto do monitor em que a pessoa está, por cima das outras e sem tirar o teclado de ninguém.
func (u *ui) place() {
	u.target = u.mon.Corner(winW, winH)
	u.mode = open
	u.dropDot()
	u.placing = true
	_, _, _ = procSetWindowPos.Call(u.main, hwndTopmost, uintptr(u.target.X0), uintptr(u.target.Y0), uintptr(u.target.W()), uintptr(u.target.H()), swpNoActivate)
	u.placing = false
	u.arrange()
	if animated() && !visible(u.main) {
		u.slideAt, u.shake = time.Now(), false
		u.slide()
		setTimer(u.main, tickSlide, 15)
	}
	_, _, _ = procShowWindow.Call(u.main, swShowNoActivate)
	u.shown(true)
}

func (u *ui) shown(on bool) {
	if f := u.w.host.Shown; f != nil {
		go f(on)
	}
}

// slide move a janela um pouco: subindo para o lugar, ou tremendo.
func (u *ui) slide() {
	t := u.target
	d := float64(time.Since(u.slideAt))
	total := float64(slideTime)
	if u.shake {
		total = float64(shakeTime)
	}
	p := d / total
	switch {
	case p >= 1:
		killTimer(u.main, tickSlide)
	case u.shake:
		off := int(math.Sin(p*math.Pi*6) * (1 - p) * float64(u.mon.px(11)))
		t.X0, t.X1 = t.X0+off, t.X1+off
	default:
		off := int((1 - p) * (1 - p) * (1 - p) * float64(u.mon.px(70)))
		t.Y0, t.Y1 = t.Y0+off, t.Y1+off
	}
	_, _, _ = procSetWindowPos.Call(u.main, 0, uintptr(t.X0), uintptr(t.Y0), 0, 0, swpNoSize|swpNoZOrder|swpNoActivate)
}

func (u *ui) tick(id uintptr) {
	switch id {
	case tickAttention:
		u.attention()
	case tickSlide:
		u.slide()
	case tickEnd:
		killTimer(u.main, tickEnd)
		u.confirmEnd = false
		invalidate(u.byID(idEnd))
	case tickGlow:
		u.pulse()
	}
}

func (u *ui) attention() {
	if u.mode == hidden {
		killTimer(u.main, tickAttention)
		return
	}
	if u.view.Quiet {
		return // fica para quando a apresentação terminar
	}
	last, _ := u.view.lastIT()
	now := time.Now()
	level := u.att.Step(Now{At: now, Last: last, Nudges: u.view.Nudges, Idle: time.Duration(idleMillis()) * time.Millisecond})
	if u.view.Ended != "" {
		if !u.att.Waiting() && now.Sub(u.endedAt) > endHide {
			u.hide()
		}
		return // quem já saiu não é chamado
	}
	switch level {
	case Soft:
		ring()
		flash(u.main)
		if u.mode == bubble {
			u.showDot()
		}
	case Strong:
		if u.mode == bubble {
			u.reopen()
		}
		ring()
		flash(u.main)
		u.showCards()
		u.showGlow()
		if animated() && time.Since(u.slideAt) > time.Second { // já estava à mostra, e não foi percebida
			u.slideAt, u.shake = time.Now(), true
			setTimer(u.main, tickSlide, 15)
		}
		const systemAlert = 0x0002
		_, _, _ = procNotifyWinEvent.Call(systemAlert, u.main, 0, 0)
	}
}

// asking: um pedido para ver a tela, ou para rodar comandos, começou ou acabou. A pergunta é do Windows, e aparece num monitor só: os cartões e a moldura
// dizem que ela está lá, haja ou não uma conversa.
func (u *ui) asking(old Ask) {
	a := u.view.Ask
	if a == old || a.None() && old.None() {
		return
	}
	u.dropCards()
	if a.None() {
		u.dropGlow()
		if u.mode != hidden && u.att.Cards() {
			u.showCards()
		}
		return
	}
	if u.view.Quiet {
		return
	}
	ring()
	u.showCards()
	u.showGlow()
}

// touch: a pessoa percebeu. Os cartões e a moldura somem, e o técnico fica sabendo.
func (u *ui) touch() {
	first := u.att.touched.IsZero() || u.att.Waiting()
	u.att.Touch(time.Now())
	if u.view.Ask.None() { // o do pedido fica até a resposta
		u.dropCards()
		u.dropGlow()
	}
	if first && u.view.Ended == "" && u.w.host.Seen != nil {
		go u.w.host.Seen()
	}
}

// hovered: o mouse parou em cima da janela. Só vale se foi a pessoa que o trouxe: a janela pode ter aparecido embaixo dele.
func (u *ui) hovered() {
	if idleMillis() < 2000 {
		u.touch()
	}
}

// reveal: a pessoa pediu a conversa (o cartão, a bolinha, o ícone perto do relógio).
func (u *ui) reveal() {
	if u.view.ID == 0 {
		return
	}
	if u.mode != open {
		u.reopen()
	}
	_, _, _ = procSetForegroundWindow.Call(u.main)
	if u.view.Ended == "" {
		_, _, _ = procSetFocus.Call(u.edit)
	}
	u.touch()
}

func (u *ui) reopen() {
	u.mode = open
	u.dropDot()
	if !u.moved {
		u.place()
		return
	}
	_, _, _ = procShowWindow.Call(u.main, swShowNoActivate)
	u.shown(true)
}

// minimize troca a janela pela bolinha; a que acabou fecha.
func (u *ui) minimize() {
	u.touch()
	if u.view.Ended != "" {
		u.hide()
		return
	}
	u.shrink()
}

func (u *ui) shrink() {
	if u.mode != open {
		return
	}
	u.mode = bubble
	_, _, _ = procShowWindow.Call(u.main, swHide)
	u.showDot()
	u.shown(false)
}

func (u *ui) hide() {
	u.mode = hidden
	killTimer(u.main, tickAttention)
	u.dropCards()
	u.dropGlow()
	u.dropDot()
	_, _, _ = procShowWindow.Call(u.main, swHide)
	u.shown(false)
}

// bring traz a conversa para o monitor m: a pessoa clicou no cartão de lá.
func (u *ui) bring(m Monitor) {
	other := m.DPI != u.mon.DPI
	u.mon, u.moved = m, false
	if other {
		u.restyle()
	}
	_, _, _ = procShowWindow.Call(u.main, swHide)
	u.place()
	u.reveal()
}

func (u *ui) dpiChanged(lp uintptr) {
	r := *(**rect)(unsafe.Pointer(&lp))
	at := r.goRect()
	here, _, _ := procMonitorFromWindow.Call(u.main, 2)
	if m, ok := monitorOf(screens(), here); ok {
		u.mon = m
	}
	want := Rect{at.X0, at.Y0, at.X0 + u.mon.px(winW), at.Y0 + u.mon.px(winH)}
	_, _, _ = procSetWindowPos.Call(u.main, 0, uintptr(want.X0), uintptr(want.Y0), uintptr(want.W()), uintptr(want.H()), swpNoZOrder|swpNoActivate)
	u.restyle()
}

// screensChanged: um monitor foi ligado ou desligado, a barra de tarefas mudou, ou o tema.
func (u *ui) screensChanged() {
	if u.mode == hidden || u.main == 0 {
		return
	}
	here, _, _ := procMonitorFromWindow.Call(u.main, 2)
	all := screens()
	m, ok := monitorOf(all, here)
	if !ok {
		return
	}
	u.mon = m
	want := m.Corner(winW, winH)
	if u.moved {
		at := windowRect(u.main)
		want = m.Keep(Rect{at.X0, at.Y0, at.X0 + want.W(), at.Y0 + want.H()})
	}
	u.target = want
	_, _, _ = procSetWindowPos.Call(u.main, 0, uintptr(want.X0), uintptr(want.Y0), uintptr(want.W()), uintptr(want.H()), swpNoZOrder|swpNoActivate)
	u.restyle()
	u.dropGlow()
	if len(u.cards) > 0 {
		u.dropCards()
		u.showCards()
	}
	if u.mode == bubble {
		u.showDot()
	}
}

// --- Escrever ---------------------------------------------------------------------------------

func (u *ui) command(id, code int) {
	switch {
	case id == idEdit && code == enChange:
		n, _, _ := procSendMessage.Call(u.edit, emGetLineCount, 0, 0)
		if l := min(max(int(n), 1), 4); l != u.lines {
			u.lines = l
			u.arrange()
		}
		if u.problem != "" {
			u.problem = ""
			u.arrange()
		}
		if windowText(u.edit) != "" {
			u.touch()
		}
	case code != 0: // só o clique
	case id == idMin:
		u.minimize()
	case id == idSend:
		u.touch()
		u.say(windowText(u.edit))
		_, _, _ = procSetFocus.Call(u.edit)
	case id == idEnd:
		u.touch()
		if !u.confirmEnd {
			u.confirmEnd = true
			setTimer(u.main, tickEnd, 5000)
			invalidate(u.byID(idEnd))
			return
		}
		u.confirmEnd = false
		u.deliver("", u.w.host.End)
	case id >= idChip && id < idChip+len(quick):
		u.touch()
		u.say(quick[id-idChip])
		_, _, _ = procSetFocus.Call(u.edit)
	}
}

func (u *ui) say(text string) {
	text = strings.TrimSpace(strings.ReplaceAll(text, "\r\n", "\n"))
	if text == "" || u.busy || u.view.Ended != "" {
		return
	}
	if strings.TrimSpace(strings.ReplaceAll(windowText(u.edit), "\r\n", "\n")) == text {
		setText(u.edit, "")
	}
	u.scroll, u.unread = 0, false
	u.deliver(text, func() string { return u.w.host.Say(text) })
}

// deliver leva um pedido à Central sem parar a janela.
func (u *ui) deliver(text string, f func() string) {
	if f == nil || u.busy {
		return
	}
	u.busy, u.problem = true, ""
	u.arrange()
	w := u.w
	go func() {
		problem := f()
		w.mu.Lock()
		w.outcome = &sent{text, problem}
		w.mu.Unlock()
		w.post(wmProblem)
	}()
}

// sentBack: a resposta da Central. O que não foi volta para o campo, se ele ainda está vazio.
func (u *ui) sentBack() {
	u.w.mu.Lock()
	o := u.w.outcome
	u.w.outcome = nil
	u.w.mu.Unlock()
	if o == nil {
		return
	}
	u.busy = false
	if o.problem != "" && o.text != "" && windowText(u.edit) == "" {
		setText(u.edit, strings.ReplaceAll(o.text, "\n", "\r\n"))
		n := len(o.text) + 1
		_, _, _ = procSendMessage.Call(u.edit, emSetSel, uintptr(n), uintptr(n))
	}
	u.problem = o.problem // depois do texto: a mudança do campo a apagaria
	u.arrange()
}

// key trata as teclas da janela; true: já tratada.
func (u *ui) key(m *message) bool {
	b := u.buttons[m.Wnd]
	if m.Message != wmKeyDown || b == nil && m.Wnd != u.list && m.Wnd != u.main {
		return false
	}
	u.touch()
	switch m.WParam {
	case vkEscape:
		u.minimize()
		return true
	case vkReturn:
		if b != nil && b.id == idEdit {
			if shiftDown() {
				return false
			}
			u.command(idSend, 0)
			return true
		}
		if b != nil {
			_, _, _ = procSendMessage.Call(m.Wnd, bmClick, 0, 0)
			return true
		}
	case vkTab:
		prev := uintptr(0)
		if shiftDown() {
			prev = 1
		}
		if next, _, _ := procGetNextDlgTabItem.Call(u.main, m.Wnd, prev); next != 0 {
			_, _, _ = procSetFocus.Call(next)
			u.repaint()
		}
		return true
	case vkUp, vkDown, vkPrior, vkNext, vkHome, vkEnd:
		if m.Wnd == u.list || b != nil && b.id == idEdit && (m.WParam == vkPrior || m.WParam == vkNext) {
			_, page := clientSize(u.list)
			step := map[uintptr]int{vkUp: u.mon.px(40), vkDown: -u.mon.px(40), vkPrior: page - u.mon.px(30), vkNext: u.mon.px(30) - page, vkHome: u.height, vkEnd: -u.height}[m.WParam]
			u.scrollBy(step)
			return true
		}
	}
	return false
}

// childProc é dos botões e do campo: o mouse por cima, a borda acesa e o texto de exemplo.
func childProc(h, m, wp, lp uintptr) uintptr {
	u := theUI
	var b *button
	if u != nil {
		b = u.buttons[h]
	}
	if b == nil {
		r, _, _ := procDefWindowProc.Call(h, m, wp, lp)
		return r
	}
	switch m {
	case wmMouseMove:
		if !b.hover {
			b.hover = true
			tm := trackMouse{Flags: 2, Wnd: h}
			tm.Size = uint32(unsafe.Sizeof(tm))
			_, _, _ = procTrackMouseEvent.Call(uintptr(unsafe.Pointer(&tm)))
			invalidate(h)
		}
	case wmMouseLeave:
		b.hover = false
		invalidate(h)
	case wmEraseBkgnd:
		if b.id != idEdit {
			return 1
		}
	case wmChar:
		if b.id == idEdit && (wp == vkReturn && !shiftDown() || wp == vkTab || wp == vkEscape) {
			return 0
		}
	case wmMouseWheel:
		if b.id == idEdit && u.lines < 4 {
			u.scrollBy(hi(wp) * u.mon.px(60) / 120)
			return 0
		}
	case wmDestroy:
		b.face.free()
		b.face = nil
	}
	r, _, _ := procCallWindowProc.Call(b.old, h, m, wp, lp)
	if b.id == idEdit {
		switch m {
		case wmPaint:
			if windowText(h) == "" {
				u.placeholder(h)
			}
		case wmSetFocus, wmKillFocus:
			u.repaint()
		}
	}
	return r
}

func (u *ui) placeholder(h uintptr) {
	dc, _, _ := procGetDC.Call(h)
	if dc == 0 {
		return
	}
	defer procReleaseDC.Call(h, dc)
	w, ht := clientSize(h)
	s := &surface{Canvas: &Canvas{W: w, H: ht}, dc: dc}
	_, _, _ = procSetBkMode.Call(dc, 1)
	s.text(u.fonts.body, Rect{u.mon.px(1), 0, w, ht}, "Escreva a sua resposta", u.theme.Muted, dtSingleLine|dtEndEllipsis)
}
