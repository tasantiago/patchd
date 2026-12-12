package protocol

import (
	"encoding/binary"
	"math"
	"testing"
	"time"
)

// CleanPerf: o que fica sempre passa no CheckPerf (em ordem, sem repetição, válido, no
// limite), a conta fecha (ficou + saiu = recebido), há motivo exatamente quando algo sai, e
// limpar de novo não muda nada. Cada 17 bytes da entrada viram uma amostra: minuto (int16),
// CPU e memória (float32 cada, podem ser NaN, negativos ou enormes), um volume (0-100 ou 255).
func FuzzLimpezaDoDesempenho(f *testing.F) {
	f.Add([]byte{})
	f.Add([]byte{0, 1, 0x42, 0x20, 0, 0, 0x42, 0x20, 0, 0, 50, 0, 0, 0, 0, 0, 0, 0, 1, 0x7f, 0xc0, 0, 0, 0x42, 0x20, 0, 0, 255, 0, 0, 0, 0, 0})
	now := time.Date(2026, 12, 12, 10, 0, 0, 0, time.UTC)
	f.Fuzz(func(t *testing.T, raw []byte) {
		var in []PerfSample
		for len(raw) >= 17 {
			min := int16(binary.BigEndian.Uint16(raw))
			s := PerfSample{At: now.Add(time.Duration(min) * time.Minute),
				CPU: float64(math.Float32frombits(binary.BigEndian.Uint32(raw[2:]))),
				Mem: float64(math.Float32frombits(binary.BigEndian.Uint32(raw[6:])))}
			if raw[10] != 0 {
				s.Disks = map[string]float64{"C:": float64(raw[10])}
			}
			if raw[11] == 1 {
				s.At = time.Time{}
			}
			in = append(in, s)
			raw = raw[17:]
		}
		kept, dropped, volumes, why := CleanPerf(in, now)
		if err := CheckPerf(kept, now); err != nil {
			t.Fatalf("o que ficou não passa: %v", err)
		}
		if len(kept)+dropped != len(in) || (dropped+volumes > 0) != (why != nil) {
			t.Fatalf("conta: recebidas %d, ficaram %d, saíram %d (e %d volumes), motivo %v", len(in), len(kept), dropped, volumes, why)
		}
		again, d2, v2, _ := CleanPerf(kept, now)
		if d2 != 0 || v2 != 0 || len(again) != len(kept) {
			t.Fatalf("limpar de novo tirou %d amostras e %d volumes", d2, v2)
		}
	})
}
