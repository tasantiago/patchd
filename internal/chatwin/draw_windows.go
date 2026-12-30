package chatwin

import (
	"unsafe"

	"golang.org/x/sys/windows"
)

// surface é um Canvas que o Windows também enxerga: as formas são desenhadas aqui, e o texto, por ele.
type surface struct {
	*Canvas
	dc, bmp, old uintptr
}

func newSurface(w, h int) *surface {
	w, h = max(w, 1), max(h, 1)
	bi := bitmapInfo{Width: int32(w), Height: -int32(h), Planes: 1, BitCount: 32} // #nosec G115 -- tamanho de janela
	bi.Size = 40
	dc, _, _ := procCreateCompatibleDC.Call(0)
	var bits unsafe.Pointer
	bmp, _, _ := procCreateDIBSection.Call(dc, uintptr(unsafe.Pointer(&bi)), 0, uintptr(unsafe.Pointer(&bits)), 0, 0)
	s := &surface{dc: dc, bmp: bmp}
	if bmp == 0 || bits == nil { // sem memória de vídeo: desenha no vazio, e a janela fica como estava
		s.Canvas = NewCanvas(w, h)
		return s
	}
	s.old, _, _ = procSelectObject.Call(dc, bmp)
	s.Canvas = &Canvas{W: w, H: h, Pix: unsafe.Slice((*uint32)(bits), w*h)}
	_, _, _ = procSetBkMode.Call(dc, 1)
	return s
}

func (s *surface) free() {
	if s == nil {
		return
	}
	if s.old != 0 {
		_, _, _ = procSelectObject.Call(s.dc, s.old)
	}
	if s.bmp != 0 {
		_, _, _ = procDeleteObject.Call(s.bmp)
	}
	_, _, _ = procDeleteDC.Call(s.dc)
}

// reuse devolve s, se já tem o tamanho, ou outra no lugar.
func (s *surface) reuse(w, h int) *surface {
	if s != nil && s.W == max(w, 1) && s.H == max(h, 1) {
		return s
	}
	s.free()
	return newSurface(w, h)
}

func (s *surface) show(dc uintptr) {
	const srcCopy = 0x00CC0020
	_, _, _ = procBitBlt.Call(dc, 0, 0, uintptr(s.W), uintptr(s.H), s.dc, 0, 0, srcCopy)
}

// text escreve em b, com as opções dt; devolve a altura usada.
func (s *surface) text(font uintptr, b Rect, str string, col Color, dt uintptr) int {
	if str == "" {
		return 0
	}
	u, err := windows.UTF16FromString(str)
	if err != nil {
		return 0
	}
	r := rect{int32(b.X0), int32(b.Y0), int32(b.X1), int32(b.Y1)} // #nosec G115 -- posições na janela
	old, _, _ := procSelectObject.Call(s.dc, font)
	_, _, _ = procSetTextColor.Call(s.dc, col.ref())
	h, _, _ := procDrawText.Call(s.dc, uintptr(unsafe.Pointer(&u[0])), uintptr(len(u)-1), uintptr(unsafe.Pointer(&r)), dt|dtNoPrefix)
	_, _, _ = procSelectObject.Call(s.dc, old)
	_, _, _ = procGdiFlush.Call()
	return int(int32(h)) // #nosec G115 -- um INT no uintptr
}

// measure: a largura e a altura do texto quebrado em até w pixels.
func (s *surface) measure(font uintptr, str string, w int, dt uintptr) (int, int) {
	u, err := windows.UTF16FromString(str)
	if err != nil || str == "" {
		return 0, 0
	}
	r := rect{Right: int32(w)} // #nosec G115 -- largura na janela
	old, _, _ := procSelectObject.Call(s.dc, font)
	_, _, _ = procDrawText.Call(s.dc, uintptr(unsafe.Pointer(&u[0])), uintptr(len(u)-1), uintptr(unsafe.Pointer(&r)), dt|dtNoPrefix|dtCalcRect)
	_, _, _ = procSelectObject.Call(s.dc, old)
	return int(r.Right), int(r.Bottom)
}

// compose põe s numa janela solta, no lugar at e com a opacidade alpha.
func (s *surface) compose(h uintptr, at Rect, alpha byte) {
	const ulwAlpha = 2
	pos, sz, from := point{int32(at.X0), int32(at.Y0)}, size{int32(s.W), int32(s.H)}, point{} // #nosec G115 -- posições na tela
	blend := [4]byte{0, 0, alpha, 1}
	_, _, _ = procUpdateLayeredWindow.Call(h, 0, uintptr(unsafe.Pointer(&pos)), uintptr(unsafe.Pointer(&sz)), s.dc, uintptr(unsafe.Pointer(&from)), 0,
		uintptr(unsafe.Pointer(&blend)), ulwAlpha)
}

// fonts são as letras de uma tela, no zoom dela.
type fonts struct {
	body, bold, small, title, chip, avatar, big uintptr
	line                                        int // a altura de uma linha de body
}

func newFonts(scale float64) *fonts {
	mk := func(px float64, weight int32) uintptr {
		lf := logFont{Height: -int32(px*scale + .5), Weight: weight, CharSet: 1, Quality: 5}
		copy(lf.FaceName[:], windows.StringToUTF16("Segoe UI"))
		f, _, _ := procCreateFontIndirect.Call(uintptr(unsafe.Pointer(&lf)))
		return f
	}
	f := &fonts{body: mk(14.5, 400), bold: mk(14.5, 600), small: mk(12, 400), title: mk(17, 600), chip: mk(13, 600), avatar: mk(16, 600), big: mk(20, 600)}
	s := newSurface(8, 8)
	defer s.free()
	_, f.line = s.measure(f.body, "Áj", 1000, dtSingleLine)
	return f
}

func (f *fonts) free() {
	for _, h := range []uintptr{f.body, f.bold, f.small, f.title, f.chip, f.avatar, f.big} {
		_, _, _ = procDeleteObject.Call(h)
	}
}

// tools são as letras de cada zoom e o pincel de cada cor de fundo, feitos uma vez e usados até o programa acabar. Refeitos a cada conversa, o campo de
// escrever segurava um deles, e a conta de objetos do Windows só subia.
type tools struct {
	fonts map[float64]*fonts
	brush map[Color]uintptr
}

func (u *ui) fontsFor(m Monitor) *fonts {
	f := u.tools.fonts[m.scale()]
	if f == nil {
		f = newFonts(m.scale())
		u.tools.fonts[m.scale()] = f
	}
	return f
}

func (u *ui) brushFor(c Color) uintptr {
	b := u.tools.brush[c]
	if b == 0 {
		b, _, _ = procCreateSolidBrush.Call(c.ref())
		u.tools.brush[c] = b
	}
	return b
}

func (t tools) free() {
	for _, f := range t.fonts {
		f.free()
	}
	for _, b := range t.brush {
		_, _, _ = procDeleteObject.Call(b)
	}
}

// avatar é o círculo com as letras do técnico.
func (s *surface) avatar(f *fonts, cx, cy, r float64, letters string, bg, fg Color) {
	b, rad := Circle(cx, cy, r)
	s.Fill(b, rad, bg, 1)
	s.text(f.avatar, Rect{int(cx - r), int(cy - r), int(cx + r), int(cy + r)}, letters, fg, dtCenter|dtVCenter|dtSingleLine)
}
