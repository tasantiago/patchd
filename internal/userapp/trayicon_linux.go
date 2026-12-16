package userapp

import "math"

// shieldPixmaps: o escudo da Central desenhado em ARGB32 (o ícone da bandeja do Linux, para
// quando o tema não tem o patchd-central.svg), nos tamanhos que os painéis pedem.
func shieldPixmaps() []pixmap {
	var out []pixmap
	for _, n := range []int32{16, 22, 32, 48} {
		out = append(out, pixmap{W: n, H: n, Data: shieldARGB(int(n))})
	}
	return out
}

// shieldARGB: o escudo azul com o visto branco, n×n, com a borda suavizada por 4×4 amostras.
func shieldARGB(n int) []byte {
	data := make([]byte, 4*n*n)
	const blueR, blueG, blueB = 0x1d, 0x6f, 0xd8
	for y := range n {
		for x := range n {
			shield, check := 0, 0
			for sy := range 4 {
				for sx := range 4 {
					u := (float64(x) + (float64(sx)+0.5)/4) / float64(n)
					v := (float64(y) + (float64(sy)+0.5)/4) / float64(n)
					if inShield(u, v) {
						shield++
						if onCheck(u, v) {
							check++
						}
					}
				}
			}
			if shield == 0 {
				continue
			}
			// shield vai de 1 a 16 e check de 0 a shield: a mistura fica entre 0 e 255.
			a := byte(shield * 255 / 16) // #nosec G115 -- 0..255 por construção
			mix := func(c int) byte {
				return byte((c*(shield-check) + 255*check) / shield) // #nosec G115 -- média de valores 0..255
			}
			i := 4 * (y*n + x)
			data[i], data[i+1], data[i+2], data[i+3] = a, mix(blueR), mix(blueG), mix(blueB)
		}
	}
	return data
}

// inShield: o contorno (topo reto, lados retos até o meio, ponta arredondada embaixo).
func inShield(u, v float64) bool {
	if v < 0.06 || v > 0.95 {
		return false
	}
	half := 0.40
	if v > 0.5 {
		half = 0.40 * math.Sqrt(math.Max(0, 1-math.Pow((v-0.5)/0.45, 2)))
	}
	return math.Abs(u-0.5) <= half
}

// onCheck: o visto, dois segmentos grossos.
func onCheck(u, v float64) bool {
	return segDist(u, v, 0.30, 0.50, 0.45, 0.65) < 0.07 || segDist(u, v, 0.45, 0.65, 0.72, 0.36) < 0.07
}

func segDist(px, py, ax, ay, bx, by float64) float64 {
	dx, dy := bx-ax, by-ay
	t := math.Max(0, math.Min(1, ((px-ax)*dx+(py-ay)*dy)/(dx*dx+dy*dy)))
	return math.Hypot(px-(ax+t*dx), py-(ay+t*dy))
}
