//go:build linux || darwin

package main

import (
	"os"
	"path/filepath"
	"testing"
)

// O arquivo esvaziado conta como sumido: é o que sobra de uma cópia interrompida, ou de um antivírus que limpa em vez de apagar.
func TestProgramaNoLugar(t *testing.T) {
	d := t.TempDir()
	poe := func(nome, texto string) string {
		p := filepath.Join(d, nome)
		if err := os.WriteFile(p, []byte(texto), 0o600); err != nil {
			t.Fatal(err)
		}
		return p
	}
	for p, quer := range map[string]bool{poe("inteiro", "x"): true, poe("vazio", ""): false, filepath.Join(d, "nenhum"): false, d: false} {
		if ok, err := programInPlace(p); ok != quer || err != nil {
			t.Errorf("%s: %v %v", p, ok, err)
		}
	}
	a, b := poe("a", "um"), poe("b", "dois")
	for _, c := range []struct {
		quer         map[string]string
		algum, todos bool
	}{
		{map[string]string{a: "um", b: "dois"}, true, true},
		{map[string]string{a: "um", b: "mudou"}, true, false},
		{map[string]string{a: "um", filepath.Join(d, "nenhum"): ""}, true, false},
		{map[string]string{filepath.Join(d, "nenhum"): ""}, false, false},
	} {
		if algum, todos, err := sameFiles(c.quer); algum != c.algum || todos != c.todos || err != nil {
			t.Errorf("%v: %v %v %v", c.quer, algum, todos, err)
		}
	}
}
