package winget

import "testing"

// A ordem das versões do índice do winget (a "mais nova" é a que o servidor baixa) é uma ordem.
func FuzzOrdemDasVersoesDoWinget(f *testing.F) {
	f.Add("1.9", "1.10", "1.5-beta")
	f.Add("v2", "018700000000000000000", "1.0")
	f.Add("9", "10", "500000000000000000000") // ciclo antigo: 9 < 10 (número), 10 < 5000… e 5000… < 9 (texto, o número estourava)
	f.Fuzz(func(t *testing.T, a, b, c string) {
		ab, ba := compareVersion(a, b), compareVersion(b, a)
		if (ab > 0) != (ba < 0) || (ab == 0) != (ba == 0) {
			t.Fatalf("não antissimétrica: %q %q (%d, %d)", a, b, ab, ba)
		}
		if ab <= 0 && compareVersion(b, c) <= 0 && compareVersion(a, c) > 0 {
			t.Fatalf("não transitiva: %q ≤ %q ≤ %q, mas %q > %q", a, b, c, a, c)
		}
	})
}
