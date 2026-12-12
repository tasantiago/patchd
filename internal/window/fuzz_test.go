package window

import (
	"testing"
	"time"
)

// Para qualquer janela válida, em fusos com e sem horário de verão (inclusive o de 30 minutos
// de Lord Howe e o de Chatham), e qualquer instante: Next devolve uma janela não vazia, que
// termina depois de agora com pelo menos minLeft pela frente, começa num dia da janela (no
// fuso dela) com a duração dela, e não mais de 8 dias à frente.
func FuzzNext(f *testing.F) {
	f.Add(uint8(0x1f), uint16(22*60), uint16(8*60), int64(1_800_000_000), uint16(30), uint8(0))
	f.Add(uint8(0x40), uint16(0), uint16(60), int64(1_729_400_000), uint16(0), uint8(1))
	f.Add(uint8(0x7f), uint16(23*60+59), uint16(24*60), int64(-1), uint16(24*60), uint8(3))
	var zonas []*time.Location
	for _, z := range []string{"America/Manaus", "America/Sao_Paulo", "America/New_York", "Australia/Lord_Howe", "Pacific/Chatham", "Europe/London"} {
		loc, err := time.LoadLocation(z)
		if err != nil {
			f.Skipf("sem a base de fusos: %v", err)
		}
		zonas = append(zonas, loc)
	}
	f.Fuzz(func(t *testing.T, days uint8, start, dur uint16, unix int64, left uint16, zona uint8) {
		w := Window{Days: Days(days) & AllDays, Start: time.Duration(start%(24*60)) * time.Minute,
			Duration: time.Duration(dur) * time.Minute, Location: zonas[int(zona)%len(zonas)]}
		if w.Validate() != nil {
			return
		}
		now := time.Unix(unix%(4_000_000_000), 0)
		minLeft := time.Duration(left) * time.Minute % (w.Duration + time.Minute)
		s, e := w.Next(now, minLeft)
		switch {
		case s.IsZero() || e.IsZero():
			t.Fatalf("%v, agora %v, %v pela frente: nenhuma janela", w, now, minLeft)
		case !e.After(now) || e.Sub(now) < minLeft:
			t.Fatalf("%v, agora %v: janela %v-%v não tem %v pela frente", w, now, s, e, minLeft)
		case e.Sub(s) != w.Duration:
			t.Fatalf("%v: janela %v-%v com outra duração", w, s, e)
		case !w.Days.Has(s.In(w.Location).Weekday()) && !w.Days.Has(s.In(w.Location).Add(-time.Hour).Weekday()):
			t.Fatalf("%v: começa %v, fora dos dias", w, s.In(w.Location))
		case s.Sub(now) > 8*24*time.Hour:
			t.Fatalf("%v, agora %v: próxima só em %v", w, now, s)
		}
	})
}
