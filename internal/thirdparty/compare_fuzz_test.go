package thirdparty

import "testing"

// CompareVersions é uma ordem (antissimétrica e transitiva) para quaisquer versões.
func FuzzCompareVersions(f *testing.F) {
	f.Add("1.9", "1.10", "1.5-1")
	f.Add("0A", " 1", "018700000000000000000")
	f.Add("2022-12-02", "", "140.0esr")
	f.Fuzz(func(t *testing.T, a, b, c string) {
		ab, ba := CompareVersions(a, b), CompareVersions(b, a)
		if (ab > 0) != (ba < 0) || (ab == 0) != (ba == 0) {
			t.Fatalf("não antissimétrica: %q %q (%d, %d)", a, b, ab, ba)
		}
		if ab <= 0 && CompareVersions(b, c) <= 0 && CompareVersions(a, c) > 0 {
			t.Fatalf("não transitiva: %q ≤ %q ≤ %q, mas %q > %q", a, b, c, a, c)
		}
	})
}
