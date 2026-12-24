package x11

import (
	"errors"
	"fmt"
	"image"
	"math/bits"
)

// Primary é o retângulo do monitor principal dentro da tela inteira, que junta todos eles.
func (x *Conn) Primary() (image.Rectangle, error) {
	var b body
	b.u32(x.s.root)
	g, err := x.call(opGetGeometry, 0, b)
	if err != nil {
		return image.Rectangle{}, err
	}
	all := image.Rect(0, 0, int(le.Uint16(g[16:])), int(le.Uint16(g[18:])))
	var version body
	version.u32(1, 5)
	randr, err := x.extension("RANDR", version)
	if err != nil {
		return image.Rectangle{}, err
	}
	if randr == 0 {
		return all, nil
	}
	b = nil
	b.u32(x.s.root, 1) // só os monitores ligados
	const getMonitors = 42
	m, err := x.call(randr, getMonitors, b)
	if err != nil {
		if errors.As(err, new(Error)) { // um RandR anterior ao 1.5
			return all, nil
		}
		return image.Rectangle{}, err
	}
	r := &reader{b: m[32:]}
	var first image.Rectangle
	for range le.Uint32(m[12:]) {
		r.skip(4)
		primary := r.u8() != 0
		r.skip(1)
		outputs := int(r.u16())
		px, py, w, h := int(int16(r.u16())), int(int16(r.u16())), int(r.u16()), int(r.u16()) // #nosec G115 -- posições com sinal, no protocolo
		r.skip(8 + outputs*4)
		one := image.Rect(px, py, px+w, py+h).Intersect(all)
		if r.short {
			break
		}
		if one.Empty() {
			continue
		}
		if primary {
			return one, nil
		}
		if first.Empty() {
			first = one
		}
	}
	if first.Empty() {
		return all, nil
	}
	return first, nil
}

// Capture copia o retângulo da tela, com o ponteiro do mouse desenhado.
func (x *Conn) Capture(at image.Rectangle) (*image.RGBA, error) {
	if at.Empty() || at.Dx() > 16384 || at.Dy() > 16384 {
		return nil, fmt.Errorf("tamanho de tela inválido: %dx%d", at.Dx(), at.Dy())
	}
	const zPixmap, allPlanes = 2, 0xffffffff
	var b body
	b.u32(x.s.root)
	b.i16(at.Min.X, at.Min.Y, at.Dx(), at.Dy())
	b.u32(allPlanes)
	p, err := x.call(opGetImage, zPixmap, b)
	if err != nil {
		return nil, fmt.Errorf("copiar a tela: %w", err)
	}
	img, err := x.s.toRGBA(p[32:], at.Dx(), at.Dy())
	if err != nil {
		return nil, err
	}
	return img, x.drawCursor(img, at.Min)
}

// channel é uma cor dentro do pixel: onde começa e quantos bits tem.
type channel struct{ shift, width int }

func channelOf(mask uint32) channel {
	return channel{bits.TrailingZeros32(mask), bits.OnesCount32(mask)}
}

func (c channel) of(v uint32) byte {
	n := v >> c.shift & (1<<c.width - 1)
	if c.width == 8 {
		return byte(n) // #nosec G115 -- a máscara deixou 8 bits
	}
	return byte(n * 255 / (1<<c.width - 1)) // #nosec G115 -- vai de 0 a 255
}

func (c channel) put(v byte) uint32 { return uint32(v) * (1<<c.width - 1) / 255 << c.shift }

func (s setup) stride(w int) int { return (w*s.bpp + s.scanPad - 1) / s.scanPad * s.scanPad / 8 }

func (s setup) toRGBA(p []byte, w, h int) (*image.RGBA, error) {
	stride, px := s.stride(w), s.bpp/8
	if len(p) < stride*h {
		return nil, fmt.Errorf("a cópia da tela veio com %d bytes, de %d", len(p), stride*h)
	}
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	if px == 4 && !s.msbImage && s.red == 0xff0000 && s.green == 0xff00 && s.blue == 0xff { // quase toda tela
		for y := range h {
			from, to := p[y*stride:y*stride+w*4], img.Pix[y*img.Stride:y*img.Stride+w*4]
			for i := 0; i < len(from); i += 4 {
				to[i], to[i+1], to[i+2], to[i+3] = from[i+2], from[i+1], from[i], 255
			}
		}
		return img, nil
	}
	r, g, b := channelOf(s.red), channelOf(s.green), channelOf(s.blue)
	for y := range h {
		for i := range w {
			v, at := uint32(0), p[y*stride+i*px:]
			for k := range px {
				if s.msbImage {
					v = v<<8 | uint32(at[k])
				} else {
					v |= uint32(at[k]) << (8 * k)
				}
			}
			o := y*img.Stride + i*4
			img.Pix[o], img.Pix[o+1], img.Pix[o+2], img.Pix[o+3] = r.of(v), g.of(v), b.of(v), 255
		}
	}
	return img, nil
}

// fromRGBA é o caminho de volta, para desenhar o aviso.
func (s setup) fromRGBA(img *image.RGBA) []byte {
	w, h, px := img.Rect.Dx(), img.Rect.Dy(), s.bpp/8
	stride := s.stride(w)
	out := make([]byte, stride*h)
	r, g, b := channelOf(s.red), channelOf(s.green), channelOf(s.blue)
	for y := range h {
		for i := range w {
			o := y*img.Stride + i*4
			v := r.put(img.Pix[o]) | g.put(img.Pix[o+1]) | b.put(img.Pix[o+2])
			for k := range px {
				shift := 8 * k
				if s.msbImage {
					shift = 8 * (px - 1 - k)
				}
				out[y*stride+i*px+k] = byte(v >> shift) // #nosec G115 -- um byte do pixel de cada vez
			}
		}
	}
	return out
}

// drawCursor desenha o ponteiro por cima da cópia, que vem sem ele. Um servidor sem a extensão fica sem o ponteiro.
func (x *Conn) drawCursor(img *image.RGBA, origin image.Point) error {
	var version body
	version.u32(4, 0)
	xfixes, err := x.extension("XFIXES", version)
	if err != nil || xfixes == 0 {
		return err
	}
	const getCursorImage = 4
	p, err := x.call(xfixes, getCursorImage, nil)
	if err != nil {
		if errors.As(err, new(Error)) {
			return nil
		}
		return err
	}
	at := func(i int) int { return int(int16(le.Uint16(p[i:]))) } // #nosec G115 -- posições com sinal, no protocolo
	w, h := int(le.Uint16(p[12:])), int(le.Uint16(p[14:]))
	left, top := at(8)-at(16)-origin.X, at(10)-at(18)-origin.Y
	if len(p) < 32+w*h*4 {
		return nil
	}
	for y := range h {
		for i := range w {
			px := image.Pt(left+i, top+y)
			if !px.In(img.Rect) {
				continue
			}
			c := le.Uint32(p[32+(y*w+i)*4:]) // transparência, vermelho, verde e azul, já multiplicados por ela
			keep := 255 - c>>24
			o := img.PixOffset(px.X, px.Y)
			for k, v := range [3]uint32{c >> 16 & 255, c >> 8 & 255, c & 255} {
				img.Pix[o+k] = byte(min(v+uint32(img.Pix[o+k])*keep/255, 255)) // #nosec G115 -- limitado na própria linha
			}
		}
	}
	return nil
}
