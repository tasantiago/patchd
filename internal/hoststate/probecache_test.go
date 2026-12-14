package hoststate

import (
	"testing"
	"time"
)

// P6: a sonda do volume é guardada pela letra e pelo número de série: a mesma série, dentro do
// prazo, não pergunta de novo; outra série (outro disco na letra), prazo vencido ou volume sem
// série, pergunta.
func TestCacheDasSondasDosVolumes(t *testing.T) {
	var c probeCache
	t0 := time.Date(2026, 12, 14, 12, 0, 0, 0, time.UTC)
	perguntas := 0
	sonda := func(model string) func() volumeProbe {
		return func() volumeProbe { perguntas++; return volumeProbe{local: true, bus: "NVMe", model: model} }
	}
	for i := range 60 { // uma hora de sentinela
		if p := c.get("C:", 0xabc, true, t0.Add(time.Duration(i)*time.Minute), sonda("SSD A")); p.model != "SSD A" {
			t.Fatalf("minuto %d: %+v", i, p)
		}
	}
	if perguntas != 1 {
		t.Fatalf("mesma série: %d perguntas em uma hora, queria 1", perguntas)
	}
	if p := c.get("C:", 0xdef, true, t0.Add(61*time.Minute), sonda("SSD B")); p.model != "SSD B" || perguntas != 2 {
		t.Errorf("outro disco na letra: %+v, %d perguntas", p, perguntas)
	}
	if c.get("C:", 0xdef, true, t0.Add(61*time.Minute+probeTTL), sonda("SSD B")); perguntas != 3 {
		t.Errorf("prazo vencido: %d perguntas", perguntas)
	}
	c.get("D:", 0, false, t0, sonda("x"))
	c.get("D:", 0, false, t0, sonda("x"))
	if perguntas != 5 {
		t.Errorf("sem série: %d perguntas, queria sempre perguntar", perguntas)
	}
	if c.get("C:", 0xdef, true, t0, sonda("SSD B")); perguntas != 6 {
		t.Errorf("relógio que voltou: %d perguntas", perguntas)
	}
}
