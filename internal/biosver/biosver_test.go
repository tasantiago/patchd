package biosver

import (
	"testing"
	"time"
)

func dia(y, m, d int) time.Time { return time.Date(y, time.Month(m), d, 0, 0, 0, 0, time.UTC) }

func TestDataDaBIOS(t *testing.T) {
	for s, quer := range map[string]time.Time{
		"20250801000000.000000+000": dia(2025, 8, 1), "20250801": dia(2025, 8, 1), "08/01/2025": dia(2025, 8, 1), "2025-08-01": dia(2025, 8, 1), "2025-08-01T00:00:00Z": dia(2025, 8, 1),
		"08/01/25": dia(2025, 8, 1), "": {}, "ontem": {}, "19800101000000.000000+000": {}, "99/99/2025": {}, "1": {}, "        ": {},
	} {
		if g := New("x", s).Date; !g.Equal(quer) {
			t.Errorf("%q: %v, quero %v", s, g, quer)
		}
	}
}

func TestQualEAMaisNova(t *testing.T) {
	for _, c := range []struct {
		a, b   Version
		quer   int
		semRes bool
	}{
		{New("R07 Ver. 02.09.00", "20210310"), New("R07 Ver. 02.19.00", "20250801"), -1, false},
		{New("R07 Ver. 02.19.00", ""), New("R07 Ver. 02.09.00", ""), 1, false},
		{New("1.9.0", ""), New("1.21.0", ""), -1, false},
		{New("A09", ""), New("A12", ""), -1, false},
		{New("M1UKT70A", ""), New("M1UKT72A", ""), -1, false},
		{New("M1UKT70A", ""), New("M1UKT70B", ""), -1, false},
		{New("1.21", ""), New("1.21.1", ""), -1, false},
		{New("1.021.0", ""), New("1.21.0", ""), 0, false},
		{New("1.21.0", "20250801"), New("1.21.0", "20240101"), 0, false}, // a mesma, com a data mexida: é a mesma
		// A data decide quando o jeito de numerar mudou.
		{New("A30", "20190101"), New("1.2.0", "20220101"), -1, false},
		// Sem data, famílias diferentes não têm ordem: dizer uma seria chute.
		{New("R07 Ver. 02.19.00", ""), New("T37 Ver. 01.18.00", ""), 0, true},
		{New("A30", ""), New("1.2.0", ""), 0, true},
		{New("", ""), New("1.2.0", ""), 0, true},
		{New("", "20250101"), New("", "20240101"), 1, false},
	} {
		n, ok := Compare(c.a, c.b)
		if ok == c.semRes || n != c.quer {
			t.Errorf("%q e %q: %d %v", c.a.Text, c.b.Text, n, ok)
		}
		if m, ok2 := Compare(c.b, c.a); ok2 != ok || m != -n {
			t.Errorf("%q e %q: a volta não bate: %d %v", c.a.Text, c.b.Text, m, ok2)
		}
	}
}

func TestMesmoModelo(t *testing.T) {
	for _, c := range [][3]string{
		{"HP", "HP ProDesk 600 G5", "HP ProDesk 600 G5"}, {"Hewlett-Packard", "HP ProDesk 600 G5 ", "HP ProDesk 600 G5"}, {"Dell Inc.", "OptiPlex 7090", "Dell OptiPlex 7090"},
		{"LENOVO", "10T8S0AB00", "Lenovo 10T8"}, {"LENOVO", "10T8000MBP", "Lenovo 10T8"}, {"LENOVO", "ThinkPad T14", "Lenovo ThinkPad T14"}, {"", "Modelo X", "Modelo X"},
	} {
		if key, name, ok := Model(c[0], c[1]); !ok || name != c[2] || key == "" {
			t.Errorf("%v: %q %q %v", c, key, name, ok)
		}
	}
	for _, m := range []string{"", "  ", "System Product Name", "To Be Filled By O.E.M.", "Default string"} {
		if _, _, ok := Model("ASUS", m); ok {
			t.Errorf("%q não é um modelo", m)
		}
	}
	a, _, _ := Model("HP", "HP ProDesk 600 G5")
	b, _, _ := Model("Hewlett-Packard", "HP PRODESK 600 G5")
	if a != b {
		t.Errorf("o mesmo modelo, em duas chaves: %q e %q", a, b)
	}
}

func FuzzCompare(f *testing.F) {
	f.Add("R07 Ver. 02.09.00", "A12", "20250801", "08/01/2025")
	f.Add("ÿ", "\x00", "2025-", "123456789")
	f.Fuzz(func(t *testing.T, a, b, da, db string) {
		x, y := New(a, da), New(b, db)
		n, ok := Compare(x, y)
		if m, ok2 := Compare(y, x); ok != ok2 || (n > 0) != (m < 0) || (n == 0) != (m == 0) {
			t.Errorf("%+v e %+v: %d %v, %d %v", x, y, n, ok, m, ok2)
		}
		Model(a, b)
	})
}
