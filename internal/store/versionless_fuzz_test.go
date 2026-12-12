package store

import "testing"

// A ordem das versões nas respostas das perguntas é uma ordem (1a < 9 < 10 < 1a era um ciclo).
func FuzzOrdemDasVersoesDasRespostas(f *testing.F) {
	f.Add("1a", "9", "10")
	f.Add("1.01", "1.1", "1.1.0")
	f.Fuzz(func(t *testing.T, a, b, c string) {
		ab, ba := versionLess(a, b), versionLess(b, a)
		if ab && ba {
			t.Fatalf("%q < %q e %q < %q", a, b, b, a)
		}
		if a != b && !ab && !ba {
			t.Fatalf("%q e %q diferentes e nenhum vem antes", a, b)
		}
		if ab && versionLess(b, c) && !versionLess(a, c) {
			t.Fatalf("não transitiva: %q < %q < %q", a, b, c)
		}
	})
}
