package api

import (
	"fmt"
	"math"
	"strconv"
	"time"

	"github.com/tasantiago/patchd/internal/store"
)

// Os gráficos da página Ao vivo (Fase 8, D3): linha por minuto (a última hora) e barras por hora
// (as últimas 24 h), em SVG montado no servidor, sem JavaScript. Cada gráfico tem o título no
// aria-label e os números numa tabela logo abaixo, para quem não vê o desenho.

const (
	lcW, lcH   = 600, 170
	lcL, lcR   = 44, 590
	lcT, lcB   = 12, 140
	lcAxisY    = 160
	lcMaxGap   = 2 * time.Minute // um buraco maior quebra a linha
	lcBarSlots = 24
)

type lcLabel struct {
	X, Y int
	Text string
}

type lcSeries struct {
	Name, Class, Path, Last string
}

// liveLine: um gráfico de linhas.
type liveLine struct {
	Title, Aria string
	Series      []lcSeries
	YLabels     []lcLabel
	XLabels     []lcLabel
	Grid        []int // as alturas das linhas de grade
	Empty       bool
}

type lcPoint struct {
	At time.Time
	V  float64
}

func lcX(t, from, to time.Time) int {
	if !to.After(from) {
		return lcL
	}
	f := float64(t.Sub(from)) / float64(to.Sub(from))
	f = math.Max(0, math.Min(1, f))
	return lcL + int(math.Round(f*float64(lcR-lcL)))
}

func lcY(v, top float64) int {
	if top <= 0 || math.IsNaN(v) {
		return lcB
	}
	f := math.Max(0, math.Min(1, v/top))
	return lcB - int(math.Round(f*float64(lcB-lcT)))
}

// lcPath: a linha dos pontos (em ordem); um buraco maior que lcMaxGap começa outro trecho.
func lcPath(pts []lcPoint, from, to time.Time, top float64) string {
	b := make([]byte, 0, len(pts)*12)
	var prev time.Time
	for i, p := range pts {
		cmd := byte('L')
		if i == 0 || p.At.Sub(prev) > lcMaxGap {
			cmd = 'M'
		}
		b = append(b, cmd)
		b = strconv.AppendInt(b, int64(lcX(p.At, from, to)), 10)
		b = append(b, ' ')
		b = strconv.AppendInt(b, int64(lcY(p.V, top)), 10)
		prev = p.At
	}
	return string(b)
}

// lcTimeLabels: os rótulos do eixo do tempo, a cada passo, no fuso do painel.
func lcTimeLabels(from, to time.Time, step time.Duration, layout string, loc *time.Location) []lcLabel {
	var out []lcLabel
	for t := from.Truncate(step).Add(step); !t.After(to); t = t.Add(step) {
		out = append(out, lcLabel{X: lcX(t, from, to), Y: lcAxisY, Text: t.In(loc).Format(layout)})
	}
	return out
}

// lcCountTop: o topo do eixo de uma contagem: inteiro, par e pelo menos 2, para a marca do meio
// ser um número inteiro (com topo 3, o meio 1,5 aparecia como "2", fora do lugar).
func lcCountTop(v float64) float64 {
	n := math.Max(2, math.Ceil(v))
	if int(n)%2 == 1 {
		n++
	}
	return n
}

func lcValueLabels(top float64, format func(float64) string) ([]lcLabel, []int) {
	var labels []lcLabel
	var grid []int
	for _, f := range []float64{0, 0.5, 1} {
		y := lcY(f*top, top)
		labels = append(labels, lcLabel{X: lcL - 6, Y: y + 4, Text: format(f * top)})
		grid = append(grid, y)
	}
	return labels, grid
}

// lcPeriod: o período do gráfico em palavras ("última hora", "últimas 3 h") e o passo dos
// rótulos do tempo.
func lcPeriod(from, to time.Time) (string, time.Duration) {
	h := int(to.Sub(from).Round(time.Hour) / time.Hour)
	switch {
	case h <= 1:
		return "última hora", 15 * time.Minute
	case h <= 3:
		return fmt.Sprintf("últimas %d h", h), 30 * time.Minute
	}
	return fmt.Sprintf("últimas %d h", h), time.Hour
}

// liveMachinesChart: quantas máquinas têm medida em cada minuto do período (as medidas chegam
// com os check-ins: os minutos mais recentes vão sendo preenchidos).
func liveMachinesChart(ser []store.LivePerfPoint, total int, from, to time.Time, loc *time.Location) liveLine {
	period, step := lcPeriod(from, to)
	c := liveLine{Title: "Máquinas com medida, por minuto (" + period + ")"}
	top := float64(total)
	for _, p := range ser {
		top = math.Max(top, float64(p.Machines))
	}
	top = lcCountTop(top)
	pts := make([]lcPoint, 0, len(ser))
	for _, p := range ser {
		pts = append(pts, lcPoint{p.At, float64(p.Machines)})
	}
	c.Empty = len(pts) == 0
	last := "—"
	if len(pts) > 0 {
		last = strconv.Itoa(ser[len(ser)-1].Machines)
	}
	c.Series = []lcSeries{{Name: "máquinas", Class: "s1", Path: lcPath(pts, from, to, top), Last: last}}
	c.YLabels, c.Grid = lcValueLabels(top, func(v float64) string { return strconv.Itoa(int(math.Round(v))) })
	c.XLabels = lcTimeLabels(from, to, step, "15:04", loc)
	c.Aria = c.Title + "; no minuto mais recente com medida: " + last + " de " + strconv.Itoa(total)
	return c
}

// livePerfChart: CPU e memória médias do parque, a cada minuto do período.
func livePerfChart(ser []store.LivePerfPoint, from, to time.Time, loc *time.Location) liveLine {
	period, step := lcPeriod(from, to)
	c := liveLine{Title: "CPU e memória médias do parque, por minuto (" + period + ")"}
	cpu := make([]lcPoint, 0, len(ser))
	mem := make([]lcPoint, 0, len(ser))
	for _, p := range ser {
		cpu = append(cpu, lcPoint{p.At, p.CPU})
		mem = append(mem, lcPoint{p.At, p.Mem})
	}
	c.Empty = len(ser) == 0
	lastCPU, lastMem := "—", "—"
	if len(ser) > 0 {
		lastCPU, lastMem = pctLabel(ser[len(ser)-1].CPU), pctLabel(ser[len(ser)-1].Mem)
	}
	c.Series = []lcSeries{{Name: "CPU", Class: "s1", Path: lcPath(cpu, from, to, 100), Last: lastCPU},
		{Name: "memória", Class: "s2", Path: lcPath(mem, from, to, 100), Last: lastMem}}
	c.YLabels, c.Grid = lcValueLabels(100, pctLabel)
	c.XLabels = lcTimeLabels(from, to, step, "15:04", loc)
	c.Aria = c.Title + "; no minuto mais recente com medida: CPU " + lastCPU + ", memória " + lastMem
	return c
}

// liveBar: uma hora no gráfico de barras.
type liveBar struct {
	X, W, DoneY, DoneH, FailY, FailH int
	Title                            string
}

// liveBars: o gráfico de barras dos jobs por hora.
type liveBars struct {
	Title, Aria string
	Bars        []liveBar
	XLabels     []lcLabel
	YLabels     []lcLabel
	Grid        []int
	Rows        []liveJobsRow // a tabela com os números
	Empty       bool
}

type liveJobsRow struct {
	Hour         string
	Done, Failed int
}

// liveJobsChart: os jobs terminados em cada uma das últimas 24 horas (concluídos embaixo, com
// falha em cima).
func liveJobsChart(hours []store.LiveJobsHour, now time.Time, loc *time.Location) liveBars {
	c := liveBars{Title: "Jobs terminados por hora (últimas 24 h)"}
	end := now.UTC().Truncate(time.Hour)
	start := end.Add(-(lcBarSlots - 1) * time.Hour)
	by := map[time.Time]store.LiveJobsHour{}
	top, done, failed := 1, 0, 0
	for _, h := range hours {
		if h.Hour.Before(start) || h.Hour.After(end) {
			continue
		}
		by[h.Hour] = h
		top = max(top, h.Done+h.Failed)
		done, failed = done+h.Done, failed+h.Failed
	}
	ftop := lcCountTop(float64(top))
	slot := float64(lcR-lcL) / lcBarSlots
	for i := 0; i < lcBarSlots; i++ {
		t := start.Add(time.Duration(i) * time.Hour)
		h := by[t]
		x := lcL + int(math.Round(float64(i)*slot)) + 1
		dh := lcB - lcY(float64(h.Done), ftop)
		fh := lcB - lcY(float64(h.Done+h.Failed), ftop) - dh
		label := t.In(loc).Format("15h")
		c.Bars = append(c.Bars, liveBar{X: x, W: max(int(slot)-2, 1), DoneY: lcB - dh, DoneH: dh, FailY: lcB - dh - fh, FailH: fh,
			Title: label + ": " + strconv.Itoa(h.Done) + " concluídos, " + strconv.Itoa(h.Failed) + " com falha"})
		if h.Done+h.Failed > 0 {
			c.Rows = append(c.Rows, liveJobsRow{Hour: label, Done: h.Done, Failed: h.Failed})
		}
		if i%6 == 0 {
			c.XLabels = append(c.XLabels, lcLabel{X: x + int(slot/2), Y: lcAxisY, Text: label})
		}
	}
	c.YLabels, c.Grid = lcValueLabels(ftop, func(v float64) string { return strconv.Itoa(int(math.Round(v))) })
	c.Empty = done+failed == 0
	c.Aria = c.Title + ": " + strconv.Itoa(done) + " concluídos e " + strconv.Itoa(failed) + " com falha"
	return c
}
