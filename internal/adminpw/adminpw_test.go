package adminpw

import (
	"errors"
	"strings"
	"testing"

	"github.com/tasantiago/patchd/internal/machinebox"
)

func TestSorteio(t *testing.T) {
	vistos, senhas := map[rune]int{}, map[string]bool{}
	for range 3000 {
		pw := Generate()
		if err := Check(pw); err != nil {
			t.Fatalf("%q: %v", pw, err)
		}
		senhas[pw] = true
		for _, r := range pw {
			vistos[r]++
		}
	}
	if len(senhas) != 3000 || len(vistos) != len(symbols)+1 {
		t.Errorf("%d senhas distintas, %d símbolos", len(senhas), len(vistos))
	}
	for r, n := range vistos { // 48000 letras entre 54 símbolos: 889 em média
		if r != '-' && (n < 700 || n > 1150) || strings.ContainsRune("0Oo1lIiL", r) {
			t.Errorf("%q: %d vezes", r, n)
		}
	}
}

func TestFormato(t *testing.T) {
	for _, ruim := range []string{"", "abCD-2efg-HJ3k-mnp", "abCD-2efg-HJ3k-mnpqr", "abCD2-efg-HJ3k-mnpq", "abcd-2efg-hj3k-mnpq", "ABCD-2EFG-HJ3K-MNPQ",
		"abCD-efgh-HJkk-mnpq", "abCD-2efg-HJ3k-mnp0", "abCD-2efg-HJ3k-mnp-", "abCD-2efg-HJ3k-mn\x00q", "Senha-Dela-1234-abc"} {
		if Check(ruim) == nil {
			t.Errorf("%q aceita", ruim)
		}
	}
}

func TestGuarda(t *testing.T) {
	priv, _ := machinebox.Generate()
	pub, _ := machinebox.Public(priv)
	pw := Generate()
	env, err := Seal(pub, "note-1", pw)
	if err != nil {
		t.Fatal(err)
	}
	if got, err := Open(priv, "note-1", env); err != nil || got != pw {
		t.Errorf("%q %v", got, err)
	}
	if _, err := Open(priv, "note-2", env); !errors.Is(err, ErrOtherMachine) {
		t.Errorf("envelope de outro computador: %v", err)
	}
	if _, err := Seal(pub, "note-1", "senha escolhida"); err == nil {
		t.Error("guardou uma senha que não é daqui")
	}
	// O envelope da BIOS não abre aqui, nem o que vai ao computador.
	for _, p := range []string{"bios-guarda", PurposeMachine} {
		x, _ := machinebox.Seal(pub, p, []byte("note-1\n"+pw))
		if _, err := Open(priv, "note-1", x); err == nil {
			t.Errorf("abriu um envelope de %s", p)
		}
	}
}
