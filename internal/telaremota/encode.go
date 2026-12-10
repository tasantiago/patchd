// Package telaremota é o lado do agente da Tela remota (docs/tela-remota.md): a sessão que
// manda os quadros ao servidor e aplica os cliques e as teclas, o auxiliar que captura a tela
// na sessão do usuário (e conversa com o agente por stdin e stdout) e a codificação dos
// quadros. As partes do Windows (captura, injeção, a pergunta na tela, o processo na sessão do
// usuário) ficam nos arquivos _windows; aqui, o que roda e se testa em qualquer sistema.
package telaremota

import (
	"bytes"
	"hash/maphash"
	"image"
	"image/jpeg"
)

// MaxWidth: a maior largura do quadro (a opção "a da tela" vai até aqui).
const MaxWidth = 1920

// Quality: a qualidade do JPEG (texto legível, quadro de 60 a 150 KB a 1280 de largura).
const Quality = 60

// Encoder transforma a captura em JPEG, reduzida à largura pedida, e diz se mudou desde a
// última.
type Encoder struct {
	seed    maphash.Seed
	last    uint64
	lastW   int
	hasLast bool
}

// NewEncoder cria o codificador.
func NewEncoder() *Encoder { return &Encoder{seed: maphash.MakeSeed()} }

// Encoded: um quadro pronto.
type Encoded struct {
	JPEG             []byte
	W, H             int // o quadro
	ScreenW, ScreenH int // a tela de verdade
}

// Encode devolve o quadro e changed=false quando a tela é a mesma da última vez (com a mesma
// largura pedida): nesse caso, sem JPEG.
func (e *Encoder) Encode(img *image.RGBA, maxW int) (Encoded, bool, error) {
	b := img.Bounds()
	sw, sh := b.Dx(), b.Dy()
	out := Encoded{ScreenW: sw, ScreenH: sh}
	h := maphash.Bytes(e.seed, img.Pix)
	if e.hasLast && h == e.last && e.lastW == maxW {
		return out, false, nil
	}
	w := sw
	if maxW <= 0 || maxW > MaxWidth {
		maxW = MaxWidth
	}
	if w > maxW {
		w = maxW
	}
	src := img
	if w != sw {
		src = Scale(img, w)
	}
	var buf bytes.Buffer
	buf.Grow(w * src.Bounds().Dy() / 4)
	if err := jpeg.Encode(&buf, src, &jpeg.Options{Quality: Quality}); err != nil {
		return out, false, err
	}
	e.last, e.lastW, e.hasLast = h, maxW, true
	out.JPEG, out.W, out.H = buf.Bytes(), src.Bounds().Dx(), src.Bounds().Dy()
	return out, true, nil
}

// Reset faz o próximo quadro sair mesmo igual (um visualizador novo, por exemplo).
func (e *Encoder) Reset() { e.hasLast = false }

// Scale reduz a imagem à largura w (a altura na mesma proporção), pela média de cada bloco:
// o texto fica legível, sem o serrilhado de pegar um pixel só.
func Scale(src *image.RGBA, w int) *image.RGBA {
	b := src.Bounds()
	sw, sh := b.Dx(), b.Dy()
	if w <= 0 || w >= sw {
		return src
	}
	h := max(sh*w/sw, 1)
	dst := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		y0, y1 := y*sh/h, max((y+1)*sh/h, y*sh/h+1)
		for x := range w {
			x0, x1 := x*sw/w, max((x+1)*sw/w, x*sw/w+1)
			var r, g, bl, n uint32
			for yy := y0; yy < y1; yy++ {
				row := src.Pix[(yy)*src.Stride+(x0)*4 : (yy)*src.Stride+(x1)*4]
				for i := 0; i+3 < len(row); i += 4 {
					r += uint32(row[i])
					g += uint32(row[i+1])
					bl += uint32(row[i+2])
					n++
				}
			}
			o := y*dst.Stride + x*4
			dst.Pix[o], dst.Pix[o+1], dst.Pix[o+2], dst.Pix[o+3] = uint8(r/n), uint8(g/n), uint8(bl/n), 255 // #nosec G115 -- média de bytes cabe em um byte
		}
	}
	return dst
}

// FromBGRA monta a imagem a partir dos pixels que o Windows entrega (azul, verde, vermelho,
// sem alfa útil), de cima para baixo, stride = w*4.
func FromBGRA(pix []byte, w, h int) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	n := min(len(pix), len(img.Pix))
	for i := 0; i+3 < n; i += 4 {
		img.Pix[i], img.Pix[i+1], img.Pix[i+2], img.Pix[i+3] = pix[i+2], pix[i+1], pix[i], 255
	}
	return img
}
