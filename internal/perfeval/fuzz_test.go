package perfeval

import (
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/protocol"
)

// Para qualquer sequência de amostras (em ordem, com buracos): por medida, as mudanças
// alternam, começando por "abriu"; e cada mudança vem depois de Minutes amostras seguidas do
// lado certo do limite (além dele para abrir, aquém para fechar), sem buraco maior que MaxGap
// entre elas. Cada 3 bytes: o salto em minutos (0 a 15), a CPU e o disco livre (0 a 255, em %).
func FuzzStep(f *testing.F) {
	f.Add(uint8(3), []byte{1, 95, 50, 1, 96, 50, 1, 97, 5, 1, 10, 5, 1, 10, 5, 1, 10, 5})
	f.Add(uint8(2), []byte{1, 95, 1, 9, 95, 1, 1, 95, 1, 1, 0, 90})
	f.Fuzz(func(t *testing.T, mins uint8, raw []byte) {
		p := protocol.MonitorPolicy{CPUPct: 90, MemPct: 90, DiskFreePct: 10, Minutes: int(mins%10) + protocol.MinPolicyMins}
		st := State{}
		at := time.Date(2026, 12, 12, 8, 0, 0, 0, time.UTC)
		type obs struct {
			at     time.Time
			breach bool
		}
		hist := map[Key][]obs{}
		open := map[Key]bool{}
		for len(raw) >= 3 {
			at = at.Add(time.Duration(raw[0]%16) * time.Minute)
			if raw[0]%16 == 0 {
				at = at.Add(time.Second) // a mesma hora não vem duas vezes (CleanPerf)
			}
			s := protocol.PerfSample{At: at, CPU: float64(raw[1]), Mem: 1, Disks: map[string]float64{"C:": float64(raw[2])}}
			raw = raw[3:]
			for _, k := range []Key{{Metric: MetricCPU}, {Metric: MetricMem}, {Metric: MetricDisk, Target: "C:"}} {
				v := map[string]float64{MetricCPU: s.CPU, MetricMem: s.Mem, MetricDisk: s.Disks["C:"]}[k.Metric]
				hist[k] = append(hist[k], obs{at, Breach(p, k, v)})
			}
			for _, c := range st.Step(p, s) {
				if c.Opened == open[c.Key] {
					t.Fatalf("%v: mudança repetida (aberto=%v)", c.Key, c.Opened)
				}
				open[c.Key] = c.Opened
				h := hist[c.Key]
				if len(h) < p.Minutes {
					t.Fatalf("%v mudou com %d amostras (mínimo %d)", c.Key, len(h), p.Minutes)
				}
				tail := h[len(h)-p.Minutes:]
				for i, o := range tail {
					if o.breach != c.Opened {
						t.Fatalf("%v: mudou para aberto=%v com uma amostra do outro lado entre as %d últimas", c.Key, c.Opened, p.Minutes)
					}
					if i > 0 && o.at.Sub(tail[i-1].at) > MaxGap {
						t.Fatalf("%v: mudou atravessando um buraco de %v", c.Key, o.at.Sub(tail[i-1].at))
					}
				}
			}
		}
	})
}
