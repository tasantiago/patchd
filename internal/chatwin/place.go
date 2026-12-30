package chatwin

import "math"

// Rect é um retângulo da área de trabalho do Windows, que junta todos os monitores: os que estão à esquerda ou acima do principal têm números negativos.
type Rect struct{ X0, Y0, X1, Y1 int }

func (r Rect) W() int { return r.X1 - r.X0 }
func (r Rect) H() int { return r.Y1 - r.Y0 }

// Monitor é uma tela ligada ao computador.
type Monitor struct {
	Handle uintptr
	Bounds Rect // a tela toda
	Work   Rect // sem a barra de tarefas
	DPI    int  // 96: sem zoom
}

func (m Monitor) scale() float64 {
	if m.DPI < 48 || m.DPI > 960 {
		return 1
	}
	return float64(m.DPI) / 96
}

// px converte a medida do desenho (a 100%) para esta tela.
func (m Monitor) px(v float64) int { return int(math.Round(v * m.scale())) }

const margin = 14 // da janela até a borda da tela

// Corner é o canto perto do relógio, para uma janela de w por h (medidas a 100%). Numa tela pequena, ela encolhe para caber.
func (m Monitor) Corner(w, h float64) Rect {
	gap := m.px(margin)
	pw, ph := min(m.px(w), max(m.Work.W()-2*gap, 1)), min(m.px(h), max(m.Work.H()-2*gap, 1))
	x, y := m.Work.X1-gap-pw, m.Work.Y1-gap-ph
	return Rect{x, y, x + pw, y + ph}
}

// Keep empurra r para dentro da área livre da tela: o monitor foi desligado, ou a resolução mudou.
func (m Monitor) Keep(r Rect) Rect {
	w, h := min(r.W(), m.Work.W()), min(r.H(), m.Work.H())
	x := min(max(r.X0, m.Work.X0), m.Work.X1-w)
	y := min(max(r.Y0, m.Work.Y0), m.Work.Y1-h)
	return Rect{x, y, x + w, y + h}
}

// Strips são as quatro faixas da moldura: em cima, à direita, embaixo e à esquerda.
func (m Monitor) Strips(depth float64) [4]Rect {
	b, d := m.Bounds, min(m.px(depth), m.Bounds.W()/4, m.Bounds.H()/4)
	return [4]Rect{{b.X0, b.Y0, b.X1, b.Y0 + d}, {b.X1 - d, b.Y0, b.X1, b.Y1}, {b.X0, b.Y1 - d, b.X1, b.Y1}, {b.X0, b.Y0, b.X0 + d, b.Y1}}
}

// others são as telas que não a here.
func others(all []Monitor, here uintptr) (l []Monitor) {
	for _, m := range all {
		if m.Handle != here {
			l = append(l, m)
		}
	}
	return l
}

// monitorOf: a tela de handle, ou a primeira.
func monitorOf(all []Monitor, handle uintptr) (Monitor, bool) {
	for _, m := range all {
		if m.Handle == handle {
			return m, true
		}
	}
	if len(all) > 0 {
		return all[0], true
	}
	return Monitor{}, false
}
