package api

import (
	"strings"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/store"
)

func TestGraficosAoVivo(t *testing.T) {
	now := time.Date(2026, 12, 12, 15, 30, 0, 0, time.UTC)
	from := now.Add(-time.Hour)
	ser := []store.LivePerfPoint{
		{At: now.Add(-50 * time.Minute), Machines: 10, CPU: 20, Mem: 40},
		{At: now.Add(-49 * time.Minute), Machines: 12, CPU: 30, Mem: 50},
		{At: now.Add(-10 * time.Minute), Machines: 11, CPU: 250, Mem: -5}, // buraco de 39 min; fora de 0 a 100
	}
	c := liveMachinesChart(ser, 20, from, now, time.UTC)
	if p := c.Series[0].Path; strings.Count(p, "M") != 2 || strings.Count(p, "L") != 1 {
		t.Errorf("o buraco não quebrou a linha: %s", p)
	}
	if c.Series[0].Last != "11" || !strings.Contains(c.Aria, "agora: 11 de 20") {
		t.Errorf("último: %+v", c)
	}
	p := livePerfChart(ser, from, now, time.UTC)
	for _, s := range p.Series {
		for _, n := range strings.FieldsFunc(s.Path, func(r rune) bool { return r == 'M' || r == 'L' || r == ' ' }) {
			if len(n) > 3 || strings.HasPrefix(n, "-") {
				t.Errorf("ponto fora do desenho em %s: %s", s.Name, s.Path)
			}
		}
	}
	if e := liveMachinesChart(nil, 5, from, now, time.UTC); !e.Empty || e.Series[0].Last != "—" {
		t.Errorf("sem amostra: %+v", e)
	}
	// Barras: 24 horas, concluídos embaixo e falhas em cima, na mesma coluna.
	j := liveJobsChart([]store.LiveJobsHour{{Hour: now.Truncate(time.Hour), Done: 6, Failed: 2}, {Hour: now.Add(-30 * time.Hour).Truncate(time.Hour), Done: 99}}, now, time.UTC)
	if len(j.Bars) != 24 || j.Empty || len(j.Rows) != 1 || j.Rows[0].Done != 6 {
		t.Fatalf("barras: %+v", j)
	}
	last := j.Bars[23]
	if last.DoneY+last.DoneH != lcB || last.FailY+last.FailH != last.DoneY || last.DoneH <= last.FailH {
		t.Errorf("empilhamento: %+v", last)
	}
	if !strings.Contains(j.Aria, "6 concluídos e 2 com falha") {
		t.Errorf("aria: %s", j.Aria)
	}
	if e := liveJobsChart(nil, now, time.UTC); !e.Empty || len(e.Bars) != 24 {
		t.Errorf("sem jobs: %+v", e)
	}
}
