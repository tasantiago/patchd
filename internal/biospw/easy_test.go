package biospw

import (
	"regexp"
	"testing"
)

// A fácil é uma senha da guarda como as outras: o agente e a cópia de emergência não sabem a diferença.
func TestSenhaFacil(t *testing.T) {
	forma := regexp.MustCompile(`^([bcdfghjkmnprstv][aeu]){4}[2-9]{4}$`)
	vistas, consoantes := map[string]bool{}, map[byte]int{}
	for range 5000 {
		pw, err := GenerateEasy()
		if err != nil {
			t.Fatal(err)
		}
		if Check(pw) != nil || !forma.MatchString(pw) || !easyClean(pw) {
			t.Fatalf("senha fora da forma: %q", pw)
		}
		if vistas[pw] {
			t.Fatalf("repetida em 5000: %q", pw)
		}
		vistas[pw] = true
		consoantes[pw[0]]++
	}
	for _, c := range []byte(easyConsonants) {
		if n := consoantes[c]; n < 180 { // a parte justa seria perto de 333
			t.Errorf("%c saiu só %d vezes no começo", c, n)
		}
	}
	if easyClean("bacuteda2345") || !easyClean("bafetuka2749") {
		t.Error("o filtro de palavras")
	}
}
