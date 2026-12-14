// Package qr desenha um QR code (ISO/IEC 18004) para o painel: modo byte, correção nível M,
// versões 1 a 10 (até 213 bytes), como SVG sem estilo embutido (a CSP do painel não deixa
// style= nem script). Serve para o otpauth:// do autenticador (docs/telegram.md); nada sai do
// servidor: o QR é montado aqui, não num serviço de fora.
package qr

import (
	"fmt"
	"strings"
)

// Code: a matriz do QR. Dark(x, y): o módulo da coluna x, linha y é escuro.
type Code struct {
	Size    int
	Version int
	Mask    int
	mods    [][]bool
}

// Dark diz se o módulo é escuro (fora da matriz: claro).
func (c *Code) Dark(x, y int) bool {
	return x >= 0 && y >= 0 && x < c.Size && y < c.Size && c.mods[y][x]
}

// MaxBytes: o tamanho máximo (versão 10, nível M).
const MaxBytes = 213

// Os blocos do nível M, versões 1 a 10: palavras de correção por bloco e número de blocos.
var (
	eccPerBlock = [11]int{0, 10, 16, 26, 18, 24, 16, 18, 22, 22, 26}
	numBlocks   = [11]int{0, 1, 1, 1, 2, 2, 4, 4, 4, 5, 5}
	alignPos    = [11][]int{nil, nil, {6, 18}, {6, 22}, {6, 26}, {6, 30}, {6, 34}, {6, 22, 38}, {6, 24, 42}, {6, 26, 46}, {6, 28, 50}}
)

// rawModules: os módulos de dados (fora dos padrões fixos) da versão.
func rawModules(v int) int {
	r := (16*v+128)*v + 64
	if v >= 2 {
		n := v/7 + 2
		r -= (25*n-10)*n - 55
		if v >= 7 {
			r -= 36
		}
	}
	return r
}

func dataCodewords(v int) int { return rawModules(v)/8 - eccPerBlock[v]*numBlocks[v] }

// Encode monta o QR de data, na menor versão que cabe, com a máscara de menor penalidade.
func Encode(data []byte) (*Code, error) { return encode(data, -1) }

func encode(data []byte, mask int) (*Code, error) {
	ver := 0
	for v := 1; v <= 10; v++ {
		cc := 8
		if v >= 10 {
			cc = 16
		}
		if 4+cc+8*len(data) <= dataCodewords(v)*8 {
			ver = v
			break
		}
	}
	if ver == 0 {
		return nil, fmt.Errorf("qr: %d bytes não cabem (máximo %d)", len(data), MaxBytes)
	}
	// Os bits: modo byte (0100), o tamanho, os bytes, o terminador e o enchimento.
	var bits []bool
	put := func(v, n int) {
		for i := n - 1; i >= 0; i-- {
			bits = append(bits, v>>i&1 == 1)
		}
	}
	put(4, 4)
	if ver >= 10 {
		put(len(data), 16)
	} else {
		put(len(data), 8)
	}
	for _, b := range data {
		put(int(b), 8)
	}
	capBits := dataCodewords(ver) * 8
	put(0, min(4, capBits-len(bits)))
	put(0, (8-len(bits)%8)%8)
	for pad := 0xEC; len(bits) < capBits; pad ^= 0xEC ^ 0x11 {
		put(pad, 8)
	}
	words := make([]byte, len(bits)/8)
	for i, b := range bits {
		if b {
			words[i>>3] |= 1 << (7 - i&7)
		}
	}
	c := &Code{Size: ver*4 + 17, Version: ver}
	c.mods = make([][]bool, c.Size)
	fn := make([][]bool, c.Size)
	for i := range c.mods {
		c.mods[i], fn[i] = make([]bool, c.Size), make([]bool, c.Size)
	}
	c.drawFunctions(fn)
	c.drawCodewords(interleave(ver, words), fn)
	if mask < 0 {
		best := -1
		for m := 0; m < 8; m++ {
			c.applyMask(m, fn)
			c.drawFormat(m, fn)
			if p := c.penalty(); best < 0 || p < best {
				best, mask = p, m
			}
			c.applyMask(m, fn) // desfaz (XOR)
		}
	}
	c.Mask = mask
	c.applyMask(mask, fn)
	c.drawFormat(mask, fn)
	return c, nil
}

func (c *Code) set(fn [][]bool, x, y int, dark bool) {
	c.mods[y][x] = dark
	fn[y][x] = true
}

func (c *Code) drawFunctions(fn [][]bool) {
	n := c.Size
	for i := range n { // as linhas de tempo
		c.set(fn, 6, i, i%2 == 0)
		c.set(fn, i, 6, i%2 == 0)
	}
	for _, p := range [][2]int{{3, 3}, {n - 4, 3}, {3, n - 4}} { // os localizadores, com a borda clara
		for dy := -4; dy <= 4; dy++ {
			for dx := -4; dx <= 4; dx++ {
				x, y := p[0]+dx, p[1]+dy
				if x >= 0 && y >= 0 && x < n && y < n {
					d := max(abs(dx), abs(dy))
					c.set(fn, x, y, d != 2 && d != 4)
				}
			}
		}
	}
	al := alignPos[c.Version]
	for i, ay := range al {
		for j, ax := range al {
			if i == 0 && j == 0 || i == 0 && j == len(al)-1 || i == len(al)-1 && j == 0 {
				continue
			}
			for dy := -2; dy <= 2; dy++ {
				for dx := -2; dx <= 2; dx++ {
					c.set(fn, ax+dx, ay+dy, max(abs(dx), abs(dy)) != 1)
				}
			}
		}
	}
	c.drawFormat(0, fn) // reserva as posições; a máscara certa entra depois
	if c.Version >= 7 {
		rem := c.Version
		for range 12 {
			rem = rem<<1 ^ (rem>>11)*0x1F25
		}
		v := c.Version<<12 | rem
		for i := range 18 {
			d := v>>i&1 == 1
			a, b := n-11+i%3, i/3
			c.set(fn, a, b, d)
			c.set(fn, b, a, d)
		}
	}
}

// drawFormat: o nível (M = 00) e a máscara, com o BCH, nas duas cópias.
func (c *Code) drawFormat(mask int, fn [][]bool) {
	data := 0<<3 | mask
	rem := data
	for range 10 {
		rem = rem<<1 ^ (rem>>9)*0x537
	}
	bits := (data<<10 | rem) ^ 0x5412
	bit := func(i int) bool { return bits>>i&1 == 1 }
	n := c.Size
	for i := 0; i <= 5; i++ {
		c.set(fn, 8, i, bit(i))
	}
	c.set(fn, 8, 7, bit(6))
	c.set(fn, 8, 8, bit(7))
	c.set(fn, 7, 8, bit(8))
	for i := 9; i < 15; i++ {
		c.set(fn, 14-i, 8, bit(i))
	}
	for i := range 8 {
		c.set(fn, n-1-i, 8, bit(i))
	}
	for i := 8; i < 15; i++ {
		c.set(fn, 8, n-15+i, bit(i))
	}
	c.set(fn, 8, n-8, true) // o módulo escuro fixo
}

func (c *Code) drawCodewords(data []byte, fn [][]bool) {
	n, i := c.Size, 0
	for right := n - 1; right >= 1; right -= 2 {
		if right == 6 {
			right = 5
		}
		for vert := range n {
			for j := range 2 {
				x := right - j
				y := vert
				if (right+1)&2 == 0 {
					y = n - 1 - vert
				}
				if !fn[y][x] && i < len(data)*8 {
					c.mods[y][x] = data[i>>3]>>(7-i&7)&1 == 1
					i++
				}
			}
		}
	}
}

func (c *Code) applyMask(m int, fn [][]bool) {
	for y := range c.Size {
		for x := range c.Size {
			var inv bool
			switch m {
			case 0:
				inv = (x+y)%2 == 0
			case 1:
				inv = y%2 == 0
			case 2:
				inv = x%3 == 0
			case 3:
				inv = (x+y)%3 == 0
			case 4:
				inv = (x/3+y/2)%2 == 0
			case 5:
				inv = x*y%2+x*y%3 == 0
			case 6:
				inv = (x*y%2+x*y%3)%2 == 0
			case 7:
				inv = ((x+y)%2+x*y%3)%2 == 0
			}
			if inv && !fn[y][x] {
				c.mods[y][x] = !c.mods[y][x]
			}
		}
	}
}

// penalty: as quatro regras da norma (sequências, blocos 2x2, padrão do localizador, equilíbrio).
func (c *Code) penalty() int {
	n, p := c.Size, 0
	at := func(x, y int, col bool) bool {
		if col {
			return c.mods[x][y]
		}
		return c.mods[y][x]
	}
	finder := []bool{true, false, true, true, true, false, true}
	for _, col := range []bool{false, true} {
		for y := range n {
			run := 1
			for x := 1; x <= n; x++ {
				if x < n && at(x, y, col) == at(x-1, y, col) {
					run++
					continue
				}
				if run >= 5 {
					p += 3 + run - 5
				}
				run = 1
			}
			for x := 0; x+7 <= n; x++ {
				match := true
				for k, f := range finder {
					if at(x+k, y, col) != f {
						match = false
						break
					}
				}
				if !match {
					continue
				}
				light := func(from, to int) bool {
					for k := from; k < to; k++ {
						if k >= 0 && k < n && at(k, y, col) {
							return false
						}
					}
					return true
				}
				if light(x-4, x) || light(x+7, x+11) {
					p += 40
				}
			}
		}
	}
	dark := 0
	for y := range n {
		for x := range n {
			if c.mods[y][x] {
				dark++
			}
			if x+1 < n && y+1 < n && c.mods[y][x] == c.mods[y][x+1] && c.mods[y][x] == c.mods[y+1][x] && c.mods[y][x] == c.mods[y+1][x+1] {
				p += 3
			}
		}
	}
	total := n * n
	k := (abs(dark*20-total*10)+total-1)/total - 1
	return p + k*10
}

// interleave divide os dados em blocos, calcula a correção de cada um e intercala.
func interleave(v int, data []byte) []byte {
	nb, ecc := numBlocks[v], eccPerBlock[v]
	raw := rawModules(v) / 8
	short := nb - raw%nb
	shortLen := raw/nb - ecc
	div := rsDivisor(ecc)
	var blocks, eccs [][]byte
	k := 0
	for i := range nb {
		l := shortLen
		if i >= short {
			l++
		}
		b := data[k : k+l]
		k += l
		blocks = append(blocks, b)
		eccs = append(eccs, rsRemainder(b, div))
	}
	out := make([]byte, 0, raw)
	for i := 0; i <= shortLen; i++ {
		for _, b := range blocks {
			if i < len(b) {
				out = append(out, b[i])
			}
		}
	}
	for i := range ecc {
		for _, e := range eccs {
			out = append(out, e[i])
		}
	}
	return out
}

func gfMul(x, y byte) byte {
	var z int
	for i := 7; i >= 0; i-- {
		z = z<<1 ^ (z>>7)*0x11D
		z ^= int(y>>i&1) * int(x)
	}
	return byte(z)
}

func rsDivisor(degree int) []byte {
	r := make([]byte, degree)
	r[degree-1] = 1
	root := byte(1)
	for range degree {
		for j := range r {
			r[j] = gfMul(r[j], root)
			if j+1 < len(r) {
				r[j] ^= r[j+1]
			}
		}
		root = gfMul(root, 2)
	}
	return r
}

func rsRemainder(data, div []byte) []byte {
	r := make([]byte, len(div))
	for _, b := range data {
		f := b ^ r[0]
		copy(r, r[1:])
		r[len(r)-1] = 0
		for i, d := range div {
			r[i] ^= gfMul(d, f)
		}
	}
	return r
}

func abs(x int) int {
	if x < 0 {
		return -x
	}
	return x
}

// SVG desenha o código com a margem de 4 módulos, um caminho só (os escuros), escalável.
// title vai para o <title> (leitores de tela); o chamador escapa se vier de fora.
func (c *Code) SVG(title string) string {
	n := c.Size + 8
	var b strings.Builder
	fmt.Fprintf(&b, `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 %d %d" shape-rendering="crispEdges" role="img" class="qr">`, n, n)
	if title != "" {
		b.WriteString("<title>" + title + "</title>")
	}
	fmt.Fprintf(&b, `<rect width="%d" height="%d" fill="#fff"/><path fill="#000" d="`, n, n)
	for y := range c.Size {
		for x := 0; x < c.Size; x++ {
			if !c.mods[y][x] {
				continue
			}
			run := 1
			for x+run < c.Size && c.mods[y][x+run] {
				run++
			}
			fmt.Fprintf(&b, "M%d %dh%dv1h-%dz", x+4, y+4, run, run)
			x += run - 1
		}
	}
	b.WriteString(`"/></svg>`)
	return b.String()
}
