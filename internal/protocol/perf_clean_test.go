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
	kept, dropped, volumes, why := CleanPerf(in, now)
	var cpus []float64
	for _, s := range kept {
		cpus = append(cpus, s.CPU)
	}
	// A de -2 min fica, sem o volume com 150% livre.
	if len(cpus) != 4 || cpus[0] != 1 || cpus[1] != 3 || cpus[2] != 4 || cpus[3] != 6 || kept[2].Disks != nil {
		t.Fatalf("ficaram %v (volumes da de -2 min: %v), queria [1 3 4 6] sem volume", cpus, kept[2].Disks)
	}
	if dropped != 5 || volumes != 1 || why == nil {
		t.Fatalf("saíram %d e %d volume(s) (%v), queria 5 e 1 com motivo", dropped, volumes, why)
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
	kept, dropped, _, _ := CleanPerf(in, now)
	if len(kept) != MaxPerfSamples || dropped != 10 {
		t.Fatalf("ficaram %d, saíram %d", len(kept), dropped)
	}
	if !kept[len(kept)-1].At.Equal(now.Add(-time.Minute)) {
		t.Fatalf("a última não é a mais nova: %v", kept[len(kept)-1].At)
	}
	if err := CheckPerf(kept, now); err != nil {
		t.Fatal(err)
	}
	if k, d, v, w := CleanPerf(nil, now); len(k) != 0 || d != 0 || v != 0 || w != nil {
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
	if _, dropped, _, why := CleanPerf(in, now); dropped != 1 || why == nil {
		t.Fatalf("saíram %d com motivo %v", dropped, why)
	}
}

// Um volume ruim sai sozinho (B9d): a amostra, a CPU, a memória e os outros volumes ficam; o
// mapa do chamador não muda; volumes além do limite: ficam os primeiros pelo nome.
func TestCleanPerfVolumeRuimSaiSozinho(t *testing.T) {
	now := time.Date(2026, 12, 12, 10, 0, 0, 0, time.UTC)
	disks := map[string]float64{"C:": 40, "/mnt/rede": 100.5, "": 10, "D:": math.NaN()}
	kept, dropped, volumes, why := CleanPerf([]PerfSample{{At: now.Add(-time.Minute), CPU: 12, Mem: 34, Disks: disks}}, now)
	if len(kept) != 1 || dropped != 0 || volumes != 3 || why == nil {
		t.Fatalf("ficaram %d, saíram %d e %d volume(s), motivo %v", len(kept), dropped, volumes, why)
	}
	if k := kept[0]; k.CPU != 12 || k.Mem != 34 || len(k.Disks) != 1 || k.Disks["C:"] != 40 {
		t.Fatalf("amostra: %+v", k)
	}
	if len(disks) != 4 {
		t.Fatal("o mapa do chamador mudou")
	}
	muitos := map[string]float64{}
	for i := range MaxPerfDisks + 2 {
		muitos[string(rune('A'+i))+":"] = 50
	}
	kept, _, volumes, _ = CleanPerf([]PerfSample{{At: now.Add(-time.Minute), CPU: 1, Disks: muitos}}, now)
	if len(kept) != 1 || len(kept[0].Disks) != MaxPerfDisks || volumes != 2 || kept[0].Disks["A:"] != 50 {
		t.Fatalf("volumes demais: %d ficaram, %d saíram", len(kept[0].Disks), volumes)
	}
	if err := CheckPerf(kept, now); err != nil {
		t.Fatal(err)
	}
}
