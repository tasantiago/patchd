package protocol

import (
	"math"
	"testing"
	"time"
)

func TestCleanPerfFicaComAsBoas(t *testing.T) {
	now := time.Date(2026, 12, 12, 10, 0, 0, 0, time.UTC)
	at := func(m int) time.Time { return now.Add(time.Duration(m) * time.Minute) }
	in := []PerfSample{
		{At: at(-3), CPU: 3},
		{At: at(-5), CPU: 1},
		{At: at(-4), CPU: math.NaN()},
		{At: at(-5), CPU: 99},
		{At: time.Time{}, CPU: 5},
		{At: at(-2), CPU: 4, Disks: map[string]float64{"C:": 150}},
		{At: at(-1).In(time.FixedZone("x", -4*3600)), CPU: 6},
		{At: at(-1), CPU: 77},
		{At: now.Add(48 * time.Hour), CPU: 8},
	}
	kept, dropped, why := CleanPerf(in, now)
	var cpus []float64
	for _, s := range kept {
		cpus = append(cpus, s.CPU)
	}
	if len(cpus) != 3 || cpus[0] != 1 || cpus[1] != 3 || cpus[2] != 6 {
		t.Fatalf("ficaram %v, queria [1 3 6]", cpus)
	}
	if dropped != 6 || why == nil {
		t.Fatalf("saíram %d (%v), queria 6 com motivo", dropped, why)
	}
	if err := CheckPerf(kept, now); err != nil {
		t.Fatalf("o que fica tem de passar na conferência: %v", err)
	}
}

func TestCleanPerfLimiteFicaComAsMaisNovas(t *testing.T) {
	now := time.Date(2026, 12, 12, 10, 0, 0, 0, time.UTC)
	in := make([]PerfSample, 0, MaxPerfSamples+10)
	for i := 1; i <= MaxPerfSamples+10; i++ { // da mais nova para a mais velha: ordenar é do servidor
		in = append(in, PerfSample{At: now.Add(-time.Duration(i) * time.Minute), CPU: float64(i % 100)})
	}
	kept, dropped, _ := CleanPerf(in, now)
	if len(kept) != MaxPerfSamples || dropped != 10 {
		t.Fatalf("ficaram %d, saíram %d", len(kept), dropped)
	}
	if !kept[len(kept)-1].At.Equal(now.Add(-time.Minute)) {
		t.Fatalf("a última não é a mais nova: %v", kept[len(kept)-1].At)
	}
	if err := CheckPerf(kept, now); err != nil {
		t.Fatal(err)
	}
	if k, d, w := CleanPerf(nil, now); len(k) != 0 || d != 0 || w != nil {
		t.Fatalf("lote vazio: %v %d %v", k, d, w)
	}
}

// Só o excesso (todas válidas) também tem motivo: o servidor registra why.Error() sempre que
// alguma amostra sai, e um motivo nil derrubava o check-in com pânico.
func TestCleanPerfExcessoTemMotivo(t *testing.T) {
	now := time.Date(2026, 12, 12, 10, 0, 0, 0, time.UTC)
	in := make([]PerfSample, MaxPerfSamples+1)
	for i := range in {
		in[i] = PerfSample{At: now.Add(-time.Duration(len(in)-i) * time.Minute), CPU: 1}
	}
	if _, dropped, why := CleanPerf(in, now); dropped != 1 || why == nil {
		t.Fatalf("saíram %d com motivo %v", dropped, why)
	}
}
