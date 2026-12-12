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
	if c.Series[0].Last != "11" || !strings.Contains(c.Aria, "no minuto mais recente com medida: 11 de 20") {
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

// O meio do eixo das contagens é inteiro: com topo 3, o 1,5 aparecia como "2" (e com topo 1,
// o 0,5 aparecia como "1", repetido).
func TestEixoDasContagens(t *testing.T) {
	for v, want := range map[float64]float64{0: 2, 1: 2, 2: 2, 3: 4, 4: 4, 7.2: 8, 1999: 2000} {
		if got := lcCountTop(v); got != want {
			t.Errorf("topo de %v: %v, queria %v", v, got, want)
		}
	}
	now := time.Date(2026, 12, 12, 15, 30, 0, 0, time.UTC)
	c := liveMachinesChart([]store.LivePerfPoint{{At: now.Add(-time.Minute), Machines: 1}}, 3, now.Add(-time.Hour), now, time.UTC)
	if len(c.YLabels) != 3 || c.YLabels[1].Text != "2" || c.YLabels[2].Text != "4" {
		t.Errorf("rótulos: %+v", c.YLabels)
	}
	j := liveJobsChart([]store.LiveJobsHour{{Hour: now.Truncate(time.Hour), Done: 1}}, now, time.UTC)
	if j.YLabels[1].Text == j.YLabels[2].Text {
		t.Errorf("rótulo repetido: %+v", j.YLabels)
	}
}

// "Onde agir agora": as piores primeiro, empate pelo nome, no máximo 10; o disco só das
// máquinas com volume; o nome no lugar do ID; a cor pela faixa.
func TestListasOndeAgir(t *testing.T) {
	names := map[string]string{"a": "pc-a", "b": "pc-b", "c": "pc-c"}
	latest := []store.LiveLatest{
		{MachineID: "a", CPU: 50, MinDisk: 30}, {MachineID: "b", CPU: 95, MinDisk: 5}, {MachineID: "c", CPU: 50, MinDisk: -1},
		{MachineID: "sem-nome-0001", CPU: 70, MinDisk: 15},
	}
	cpu, disk := liveTops(latest, names, 10)
	if len(cpu) != 4 || cpu[0].Name != "pc-b" || cpu[0].Class != "lt-critico" || cpu[1].Class != "lt-atencao" || cpu[2].Name != "pc-a" || cpu[3].Name != "pc-c" {
		t.Errorf("CPU: %+v", cpu)
	}
	if cpu[1].Name != "sem-nome" && !strings.HasPrefix(cpu[1].Name, "sem-nome") {
		t.Errorf("sem nome: %+v", cpu[1])
	}
	if len(disk) != 3 || disk[0].Name != "pc-b" || disk[0].Class != "lt-critico" || disk[0].Pct != 95 || disk[0].Value != "5% livre" ||
		disk[1].Class != "lt-atencao" || disk[2].Class != "lt-ok" {
		t.Errorf("disco: %+v", disk)
	}
	var many []store.LiveLatest
	for i := 0; i < 25; i++ {
		many = append(many, store.LiveLatest{MachineID: strings.Repeat("x", i+1), CPU: float64(i), MinDisk: float64(i)})
	}
	if cpu, disk := liveTops(many, nil, 10); len(cpu) != liveTopN || len(disk) != liveTopN || cpu[0].Value != "24%" || disk[0].Value != "0% livre" {
		t.Errorf("limite: %d %d", len(cpu), len(disk))
	}
	if cpu, disk := liveTops(nil, nil, 10); cpu != nil || disk != nil {
		t.Errorf("vazio: %v %v", cpu, disk)
	}
}

// B9g: o "agora" segue o intervalo de check-in (o agente só manda as medidas nele): padrão de
// 1 hora, com 10% de sorteio e 5 minutos de folga; os gráficos cobrem o dobro, em horas
// inteiras, de 1 a 6.
func TestJanelaDoAgora(t *testing.T) {
	casos := []struct {
		min         int
		janela, ser time.Duration
		texto       string
	}{
		{0, 71 * time.Minute, 3 * time.Hour, "1 h 11 min"},
		{60, 71 * time.Minute, 3 * time.Hour, "1 h 11 min"},
		{5, 10*time.Minute + 30*time.Second, time.Hour, "11 min"},
		{15, 21*time.Minute + 30*time.Second, time.Hour, "22 min"},
		{240, 269 * time.Minute, 6 * time.Hour, "4 h 29 min"},
		{1440, 1589 * time.Minute, 6 * time.Hour, "26 h 29 min"},
	}
	for _, c := range casos {
		w := liveWindow(c.min)
		if w != c.janela || liveSeriesWin(w) != c.ser || liveSpan(w) != c.texto {
			t.Errorf("%d min: janela %v (%q), gráficos %v; queria %v (%q), %v", c.min, w, liveSpan(w), liveSeriesWin(w), c.janela, c.texto, c.ser)
		}
	}
	if p, step := lcPeriod(time.Unix(0, 0), time.Unix(0, 0).Add(3*time.Hour)); p != "últimas 3 h" || step != 30*time.Minute {
		t.Errorf("período de 3 h: %q %v", p, step)
	}
	if liveSpan(2*time.Hour) != "2 h" {
		t.Errorf("hora cheia: %q", liveSpan(2*time.Hour))
	}
}
