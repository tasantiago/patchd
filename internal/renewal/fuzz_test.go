package renewal

import (
	"strings"
	"testing"
	"time"
)

// O nome do processador e o do disco vêm do computador: qualquer texto dá uma resposta coerente.
func FuzzNomes(f *testing.F) {
	for _, s := range []string{"Intel(R) Core(TM) i5-8500 CPU @ 3.00GHz", "i7-99999", "Pentium G9", "Intel N1", "AMD Ryzen 0 0000", "Apple M9", "ST1000", "\x00\xff"} {
		f.Add(s)
	}
	agora := time.Date(2026, 12, 25, 0, 0, 0, 0, time.UTC)
	f.Fuzz(func(t *testing.T, s string) {
		c := ParseCPU(s)
		if c.Year != 0 && (c.Year < 2005 || c.Year > 2030) || c.Win11 && !c.Known {
			t.Errorf("%q: %+v", s, c)
		}
		if k := DiskKind(s, ""); k != "" && k != "HDD" && k != "SSD" {
			t.Errorf("%q: %q", s, k)
		}
		r := Judge(Facts{Windows: true, OSName: s, CPU: s, Memory: 8 << 30}, agora)
		if r.Verdict == Replace && len(r.Reasons) == 0 || len(r.Parts) > 0 && r.Verdict != Upgrade || strings.Contains(strings.Join(r.Reasons, ""), "%!") {
			t.Errorf("%q: %+v", s, r)
		}
	})
}
