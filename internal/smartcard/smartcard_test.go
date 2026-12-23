package smartcard

import (
	"errors"
	"testing"
)

// Lê as leitoras de verdade deste computador (o do teste costuma não ter nenhuma): não pode falhar.
func TestLeitorasDeVerdade(t *testing.T) {
	l, err := Readers()
	if err != nil && !errors.Is(err, ErrUnsupported) {
		t.Fatal(err)
	}
	for _, r := range l {
		if r.Name == "" {
			t.Errorf("leitora sem nome: %+v", l)
		}
	}
}

func TestSoAsQueExistemNaMesa(t *testing.T) {
	for nome, quer := range map[string]bool{"SafeNet eToken 5110 0": true, "Gemalto USB SmartCard Reader 0": true, "Windows Hello for Business 1": false, "Microsoft Virtual Smart Card 0": false, "": false} {
		if g := real(nome); g != quer {
			t.Errorf("%q: %v", nome, g)
		}
	}
}
