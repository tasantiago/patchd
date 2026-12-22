package meeting

import (
	"testing"
	"time"
)

func TestUsoDoMicrofone(t *testing.T) {
	ft := func(tm time.Time) uint64 { return uint64(tm.UnixNano()/100) + 116444736000000000 }
	agora := time.Date(2026, 12, 22, 15, 0, 0, 0, time.UTC)
	boot := agora.Add(-6 * time.Hour)
	for _, c := range []struct {
		nome        string
		start, stop uint64
		boot        time.Time
		quer        bool
	}{
		{"em uso há 20 min", ft(agora.Add(-20 * time.Minute)), 0, boot, true},
		{"já terminou", ft(agora.Add(-20 * time.Minute)), ft(agora.Add(-time.Minute)), boot, false},
		{"nunca usou", 0, 0, boot, false},
		{"ficou aberto de antes de desligar", ft(agora.Add(-7 * time.Hour)), 0, boot, false},
		{"o dia inteiro não é reunião", ft(agora.Add(-13 * time.Hour)), 0, agora.Add(-48 * time.Hour), false},
		{"no futuro", ft(agora.Add(time.Hour)), 0, boot, false},
		{"valor absurdo", 1 << 63, 0, boot, false},
	} {
		if g := active(c.start, c.stop, c.boot, agora); g != c.quer {
			t.Errorf("%s: %v", c.nome, g)
		}
	}
	if g := fileTime(ft(agora)); !g.Equal(agora) {
		t.Errorf("fileTime: %v", g)
	}
}

func TestContaDePessoa(t *testing.T) {
	for sid, quer := range map[string]bool{
		"S-1-5-21-1-2-3-1104": true, "S-1-12-1-1-2-3-4": true,
		"S-1-5-21-1-2-3-1104_Classes": false, "S-1-5-18": false, ".DEFAULT": false, "": false,
	} {
		if userSID(sid) != quer {
			t.Errorf("%q", sid)
		}
	}
	for s, quer := range map[uint32]bool{0: false, 1: false, 2: true, 3: true, 4: true, 5: false, 6: false, 7: false} {
		if presenting(s) != quer {
			t.Errorf("estado %d", s)
		}
	}
}
