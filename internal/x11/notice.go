package x11

import (
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"time"
)

// O aviso no alto da tela, enquanto a sessão durar: quem vê, até quando, e o botão que encerra. É uma janela que o gerenciador de janelas não
// administra: fica por cima, sem tirar o foco do que a pessoa faz.

const (
	eventButtonPress   = 4
	eventExpose        = 12
	eventVisibility    = 15
	eventDestroyNotify = 17

	wantButtonPress = 1 << 2
	wantExposure    = 1 << 15
	wantVisibility  = 1 << 16
	wantStructure   = 1 << 17
)

var (
	noticeBack   = color.RGBA{0xff, 0xf8, 0xdc, 0xff}
	noticeInk    = color.RGBA{0x1b, 0x22, 0x30, 0xff}
	noticeButton = color.RGBA{0xae, 0x28, 0x3d, 0xff}
	noticePaper  = color.RGBA{0xff, 0xff, 0xff, 0xff}
)

// raiseEvery: outra janela que também queira ficar por cima não vira uma briga sem fim.
const raiseEvery = 700 * time.Millisecond

// Notice abre o aviso e o mantém na tela. A conexão passa a ser só dele: feche-a para tirá-lo. closed é chamado uma vez, quando a pessoa clica
// no botão, ou quando a janela acaba de outro jeito.
func (x *Conn) Notice(text, button string, closed func()) error {
	screen, err := x.Primary()
	if err != nil {
		return err
	}
	img, press, err := x.drawNotice(text, button, max(1, min(screen.Dy()/540, 4)), screen.Dx())
	if err != nil {
		return err
	}
	w, h := img.Rect.Dx(), img.Rect.Dy()
	window, gc := x.newID(), x.newID()
	const inputOutput, backPixel, unmanaged, events = 1, 1 << 1, 1 << 9, 1 << 11
	var b body
	b.u32(window, x.s.root)
	b.i16(screen.Min.X+(screen.Dx()-w)/2, x.below(screen), w, h, 0)
	b.u16(inputOutput)
	b.u32(0, backPixel|unmanaged|events, x.s.white, 1, wantButtonPress|wantExposure|wantVisibility|wantStructure)
	if err := x.send(opCreateWindow, 0, b); err != nil {
		return err
	}
	b = nil
	b.u32(gc, window, 0)
	if err := x.send(opCreateGC, 0, b); err != nil {
		return err
	}
	b = nil
	b.u32(window)
	if err := x.send(opMapWindow, 0, b); err != nil {
		return err
	}
	if err := x.paint(window, gc, img); err != nil {
		return err
	}
	if err := x.sync(); err != nil {
		return fmt.Errorf("abrir o aviso: %w", err)
	}
	go func() {
		defer closed()
		var raised time.Time
		for {
			_ = x.c.SetReadDeadline(time.Time{})
			p, err := x.packet()
			if err != nil {
				return
			}
			switch p[0] & 0x7f {
			case eventButtonPress:
				if at := image.Pt(int(int16(le.Uint16(p[24:]))), int(int16(le.Uint16(p[26:])))); p[1] == ButtonLeft && at.In(press) { // #nosec G115 -- posições com sinal, no protocolo
					return
				}
			case eventDestroyNotify:
				return
			case eventExpose:
				if x.paint(window, gc, img) != nil {
					return
				}
			case eventVisibility: // 0: nada por cima
				if p[8] == 0 {
					continue
				}
				if wait := raiseEvery - time.Since(raised); wait > 0 {
					time.Sleep(wait)
				}
				raised = time.Now()
				const stackMode, above = 1 << 6, 0
				var b body
				b.u32(window)
				b.u16(stackMode, 0)
				b.u32(above)
				if x.send(opConfigureWindow, 0, b) != nil {
					return
				}
			}
		}
	}()
	return nil
}

// below: abaixo da barra do sistema, se ela fica no alto (a do GNOME recebe os cliques de tudo o que está por cima dela).
func (x *Conn) below(screen image.Rectangle) int {
	const name = "_NET_WORKAREA"
	var b body
	b.u16(uint16(len(name)), 0) // #nosec G115 -- nome fixo
	b.pad([]byte(name))
	a, err := x.call(opInternAtom, 1, b)
	if err != nil {
		return screen.Min.Y
	}
	b = nil
	b.u32(x.s.root, le.Uint32(a[8:]), 0, 0, 4)
	p, err := x.call(opGetProperty, 0, b)
	if err != nil || p[1] != 32 || len(p) < 32+16 {
		return screen.Min.Y
	}
	if y := int(le.Uint32(p[36:])); y > screen.Min.Y && y < screen.Min.Y+screen.Dy()/4 {
		return y
	}
	return screen.Min.Y
}

// paint põe a imagem na janela, em faixas que cabem num pedido.
func (x *Conn) paint(window, gc uint32, img *image.RGBA) error {
	const zPixmap = 2
	p, stride := x.s.fromRGBA(img), x.s.stride(img.Rect.Dx())
	rows := max(1, (maxBody-20)/stride)
	for y := 0; y < img.Rect.Dy(); y += rows {
		n := min(rows, img.Rect.Dy()-y)
		var b body
		b.u32(window, gc)
		b.i16(img.Rect.Dx(), n, 0, y)
		b.u8(0, x.s.depth, 0, 0)
		b.pad(p[y*stride : (y+n)*stride])
		if err := x.send(opPutImage, zPixmap, b); err != nil {
			return err
		}
	}
	return nil
}

// drawNotice desenha o aviso inteiro, e diz onde ficou o botão. O texto que não cabe na tela é cortado.
func (x *Conn) drawNotice(text, button string, scale, maxW int) (*image.RGBA, image.Rectangle, error) {
	font := x.newID()
	name := []byte("fixed") // toda instalação tem: vem dentro do servidor
	var b body
	b.u32(font)
	b.u16(uint16(len(name)), 0) // #nosec G115 -- nome fixo
	b.pad(name)
	if err := x.send(opOpenFont, 0, b); err != nil {
		return nil, image.Rectangle{}, err
	}
	label, err := x.letters(font, button, scale)
	if err != nil {
		return nil, image.Rectangle{}, err
	}
	gap := 6 * scale
	words, err := x.letters(font, text, scale)
	if err != nil {
		return nil, image.Rectangle{}, err
	}
	h := label.Rect.Dy() + 2*gap
	side := label.Rect.Dx() + 4*gap
	textW := min(words.Rect.Dx(), max(maxW-side-3*gap, 0))
	img := image.NewRGBA(image.Rect(0, 0, textW+side+3*gap, h))
	draw.Draw(img, img.Rect, image.NewUniform(noticeInk), image.Point{}, draw.Src) // a borda
	draw.Draw(img, img.Rect.Inset(max(1, scale/2)), image.NewUniform(noticeBack), image.Point{}, draw.Src)
	draw.DrawMask(img, image.Rect(2*gap, gap, 2*gap+textW, h-gap), image.NewUniform(noticeInk), image.Point{}, words, image.Point{}, draw.Over)
	press := image.Rect(img.Rect.Max.X-side, gap/2, img.Rect.Max.X-gap/2, h-gap/2)
	draw.Draw(img, press, image.NewUniform(noticeButton), image.Point{}, draw.Src)
	draw.DrawMask(img, label.Rect.Add(image.Pt(press.Min.X+(press.Dx()-label.Rect.Dx())/2, gap)), image.NewUniform(noticePaper), image.Point{}, label, image.Point{}, draw.Over)
	return img, press, nil
}

// letters pede ao servidor o desenho do texto, um bit por ponto, e o aumenta scale vezes.
func (x *Conn) letters(font uint32, text string, scale int) (*image.Alpha, error) {
	chars := make([]byte, 0, 255)
	for _, r := range text {
		if r < ' ' || r > 0xff || r >= 0x7f && r < 0xa0 { // a fonte vai até o Latin-1: basta para o português
			r = '?'
		}
		if len(chars) < cap(chars) {
			chars = append(chars, byte(r)) // #nosec G115 -- até 0xff
		}
	}
	var b body
	b.u32(font)
	for _, c := range chars {
		b.u8(0, c)
	}
	b.pad(nil)
	e, err := x.call(opQueryTextExtents, byte(len(chars)%2), b)
	if err != nil {
		return nil, fmt.Errorf("medir o texto do aviso: %w", err)
	}
	ascent, descent, w := int(int16(le.Uint16(e[8:]))), int(int16(le.Uint16(e[10:]))), int(int32(le.Uint32(e[16:]))) // #nosec G115 -- medidas com sinal, no protocolo
	h := ascent + descent
	if w < 1 || h < 1 || w > 8192 || h > 256 {
		return nil, fmt.Errorf("texto do aviso com %dx%d pontos", w, h)
	}
	pixmap, gc := x.newID(), x.newID()
	const foreground, background, withFont = 1 << 2, 1 << 3, 1 << 14
	b = nil
	b.u32(pixmap, x.s.root)
	b.i16(w, h)
	if err := x.send(opCreatePixmap, 1, b); err != nil {
		return nil, err
	}
	b = nil
	b.u32(gc, pixmap, foreground|background|withFont, 1, 0, font)
	if err := x.send(opCreateGC, 0, b); err != nil {
		return nil, err
	}
	b = nil
	b.u32(pixmap, gc)
	b.i16(0, ascent)
	b.pad(chars)
	if err := x.send(opImageText8, byte(len(chars)), b); err != nil { // #nosec G115 -- até 255 letras; escreve o fundo também
		return nil, err
	}
	const zPixmap = 2
	b = nil
	b.u32(pixmap)
	b.i16(0, 0, w, h)
	b.u32(1)
	p, err := x.call(opGetImage, zPixmap, b)
	if err != nil {
		return nil, fmt.Errorf("desenhar o texto do aviso: %w", err)
	}
	one := x.s
	one.bpp, one.scanPad = 1, max(x.s.formats[1][1], 8)
	stride := one.stride(w)
	if p = p[32:]; len(p) < stride*h {
		return nil, fmt.Errorf("o desenho do texto veio com %d bytes, de %d", len(p), stride*h)
	}
	out := image.NewAlpha(image.Rect(0, 0, w*scale, h*scale))
	for y := range out.Rect.Dy() {
		for i := range out.Rect.Dx() {
			px := i / scale
			bit := px % 8
			if x.s.msbBit {
				bit = 7 - bit
			}
			if p[y/scale*stride+px/8]>>bit&1 != 0 {
				out.Pix[y*out.Stride+i] = 255
			}
		}
	}
	return out, nil
}
