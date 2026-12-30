package chatwin

import "math"

// Color é 0xRRGGBB.
type Color uint32

func (c Color) rgb() (r, g, b float64) {
	return float64(c >> 16 & 255), float64(c >> 8 & 255), float64(c & 255)
}

// Mix devolve a cor a caminho de d: 0 é c, 1 é d.
func (c Color) Mix(d Color, t float64) Color {
	r, g, b := c.rgb()
	x, y, z := d.rgb()
	f := func(p, q float64) Color { return Color(math.Round(p + (q-p)*t)) }
	return f(r, x)<<16 | f(g, y)<<8 | f(b, z)
}

// Canvas é uma imagem de 32 bits, na ordem do Windows (0xAARRGGBB), desenhada aqui mesmo: cantos redondos e sombras lisos em qualquer versão do Windows,
// sem carregar outra biblioteca. O texto é do Windows (draw_windows.go).
type Canvas struct {
	W, H int
	Pix  []uint32
}

func NewCanvas(w, h int) *Canvas {
	w, h = max(w, 1), max(h, 1)
	return &Canvas{W: w, H: h, Pix: make([]uint32, w*h)}
}

// Box é um retângulo em pixels: X0 e Y0 dentro, X1 e Y1 fora.
type Box struct{ X0, Y0, X1, Y1 float64 }

func (b Box) W() float64                    { return b.X1 - b.X0 }
func (b Box) H() float64                    { return b.Y1 - b.Y0 }
func (b Box) Inset(d float64) Box           { return Box{b.X0 + d, b.Y0 + d, b.X1 - d, b.Y1 - d} }
func (b Box) Center() (x, y float64)        { return (b.X0 + b.X1) / 2, (b.Y0 + b.Y1) / 2 }
func (b Box) Contains(x, y float64) bool    { return x >= b.X0 && x < b.X1 && y >= b.Y0 && y < b.Y1 }
func Circle(cx, cy, r float64) (Box, Radii) { return Box{cx - r, cy - r, cx + r, cy + r}, All(r) }

// Radii são os raios dos cantos: de cima à esquerda, no sentido do relógio.
type Radii [4]float64

func All(r float64) Radii { return Radii{r, r, r, r} }

// distance: do ponto até a borda do retângulo de cantos redondos; negativa: dentro.
func (b Box) distance(r Radii, x, y float64) float64 {
	cx, cy := b.Center()
	x, y = x-cx, y-cy
	i := 0
	switch {
	case x >= 0 && y < 0:
		i = 1
	case x >= 0:
		i = 2
	case y >= 0:
		i = 3
	}
	rad := min(r[i], b.W()/2, b.H()/2)
	qx, qy := math.Abs(x)-b.W()/2+rad, math.Abs(y)-b.H()/2+rad
	return min(max(qx, qy), 0) + math.Hypot(max(qx, 0), max(qy, 0)) - rad
}

func clamp01(v float64) float64 { return min(max(v, 0), 1) }

// blend põe c sobre o pixel, que é opaco.
func (c *Canvas) blend(i int, col Color, a float64) {
	if a <= 0 {
		return
	}
	if a >= 1 {
		c.Pix[i] = 0xff000000 | uint32(col)
		return
	}
	c.Pix[i] = 0xff000000 | uint32(Color(c.Pix[i]&0xffffff).Mix(col, a))
}

// each percorre os pixels que tocam a caixa.
func (c *Canvas) each(b Box, f func(i int, x, y float64)) {
	x0, y0 := max(int(math.Floor(b.X0)), 0), max(int(math.Floor(b.Y0)), 0)
	x1, y1 := min(int(math.Ceil(b.X1)), c.W), min(int(math.Ceil(b.Y1)), c.H)
	for y := y0; y < y1; y++ {
		for x := x0; x < x1; x++ {
			f(y*c.W+x, float64(x)+.5, float64(y)+.5)
		}
	}
}

// Clear pinta tudo.
func (c *Canvas) Clear(col Color) {
	v := 0xff000000 | uint32(col)
	for i := range c.Pix {
		c.Pix[i] = v
	}
}

// Fill pinta um retângulo de cantos redondos. alpha: 1 é opaco.
func (c *Canvas) Fill(b Box, r Radii, col Color, alpha float64) {
	c.each(b, func(i int, x, y float64) { c.blend(i, col, alpha*clamp01(.5-b.distance(r, x, y))) })
}

// Gradient pinta de from, em cima à esquerda, a to, embaixo à direita.
func (c *Canvas) Gradient(b Box, r Radii, from, to Color) {
	w, h := b.W(), b.H()
	c.each(b, func(i int, x, y float64) {
		c.blend(i, from.Mix(to, clamp01(((x-b.X0)*w+(y-b.Y0)*h)/(w*w+h*h))), clamp01(.5-b.distance(r, x, y)))
	})
}

// Stroke desenha a borda, para dentro.
func (c *Canvas) Stroke(b Box, r Radii, width float64, col Color, alpha float64) {
	c.each(b, func(i int, x, y float64) {
		d := b.distance(r, x, y)
		c.blend(i, col, alpha*clamp01(.5-d)*clamp01(d+width+.5))
	})
}

// Line desenha um traço de pontas redondas.
func (c *Canvas) Line(x0, y0, x1, y1, width float64, col Color) {
	r := width / 2
	b := Box{min(x0, x1) - r - 1, min(y0, y1) - r - 1, max(x0, x1) + r + 1, max(y0, y1) + r + 1}
	dx, dy := x1-x0, y1-y0
	n := dx*dx + dy*dy
	c.each(b, func(i int, x, y float64) {
		t := 0.
		if n > 0 {
			t = clamp01(((x-x0)*dx + (y-y0)*dy) / n)
		}
		c.blend(i, col, clamp01(.5+r-math.Hypot(x-x0-t*dx, y-y0-t*dy)))
	})
}

// Poly pinta um polígono; pts são x e y alternados.
func (c *Canvas) Poly(col Color, pts ...float64) {
	b := Box{math.Inf(1), math.Inf(1), math.Inf(-1), math.Inf(-1)}
	for i := 0; i+1 < len(pts); i += 2 {
		b = Box{min(b.X0, pts[i]), min(b.Y0, pts[i+1]), max(b.X1, pts[i]), max(b.Y1, pts[i+1])}
	}
	in := func(x, y float64) (odd bool) {
		for i, j := 0, len(pts)-2; i+1 < len(pts); i, j = i+2, i {
			xi, yi, xj, yj := pts[i], pts[i+1], pts[j], pts[j+1]
			if (yi > y) != (yj > y) && x < (xj-xi)*(y-yi)/(yj-yi)+xi {
				odd = !odd
			}
		}
		return odd
	}
	const n = 5
	c.each(b, func(i int, x, y float64) {
		hit := 0
		for sy := range n {
			for sx := range n {
				if in(x-.5+(float64(sx)+.5)/n, y-.5+(float64(sy)+.5)/n) {
					hit++
				}
			}
		}
		c.blend(i, col, float64(hit)/(n*n))
	})
}

// Copy traz para este canvas o pedaço de src que começa em x e y.
func (c *Canvas) Copy(src *Canvas, x, y int) {
	for row := range c.H {
		sy := y + row
		if sy < 0 || sy >= src.H {
			continue
		}
		for col := range c.W {
			if sx := x + col; sx >= 0 && sx < src.W {
				c.Pix[row*c.W+col] = src.Pix[sy*src.W+sx]
			}
		}
	}
}

// Cutout é o último passo de uma janela solta (cartão, bolinha): o que está fora de b fica transparente, com uma sombra macia de blur pixels. Depois dele, a
// imagem está pronta para o Windows compor (cor multiplicada pela opacidade), e não se desenha mais nela.
func (c *Canvas) Cutout(b Box, r Radii, blur, strength float64) {
	c.each(Box{0, 0, float64(c.W), float64(c.H)}, func(i int, x, y float64) {
		in := clamp01(.5 - b.distance(r, x, y))
		shadow := 0.
		if blur > 0 {
			t := clamp01(1 - max(b.distance(r, x, y-blur*.25), 0)/blur)
			shadow = strength * t * t * (3 - 2*t) * (1 - in)
		}
		c.Pix[i] = premultiply(Color(c.Pix[i]&0xffffff), in, shadow)
	})
}

// premultiply: a cor com a opacidade in, sobre um preto de opacidade under.
func premultiply(col Color, in, under float64) uint32 {
	r, g, b := col.rgb()
	f := func(v float64) uint32 { return uint32(math.Round(clamp01(v/255) * 255)) }
	return f((in+under)*255)<<24 | f(r*in)<<16 | f(g*in)<<8 | f(b*in)
}

// Glow é a faixa da moldura: cheia na borda da tela e some para dentro. edge: 0 em cima, 1 à direita, 2 embaixo, 3 à esquerda.
func (c *Canvas) Glow(edge int, col Color) {
	depth := float64(c.H)
	if edge == 1 || edge == 3 {
		depth = float64(c.W)
	}
	c.each(Box{0, 0, float64(c.W), float64(c.H)}, func(i int, x, y float64) {
		d := [4]float64{y, float64(c.W) - x, float64(c.H) - y, x}[edge&3]
		t := clamp01(1 - d/depth)
		c.Pix[i] = premultiply(col, t*t, 0)
	})
}
