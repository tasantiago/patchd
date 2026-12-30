package main

import (
	"testing"

	"github.com/tasantiago/patchd/internal/protocol"
)

// Quem recebe a conversa da TI é quem está na tela, e não a sessão que ficou desconectada.
func TestAtScreen(t *testing.T) {
	u := []protocol.LoggedUser{{Account: `EXEMPLO\ana`, Active: true}, {Account: `EXEMPLO\bia`}, {Account: `EXEMPLO\caio`}, {Account: `EXEMPLO\caio`, Active: true}}
	for conta, quer := range map[string]bool{`exemplo\ANA`: true, `EXEMPLO\bia`: false, `EXEMPLO\caio`: true, `EXEMPLO\nova`: true} {
		if atScreen(u, conta) != quer {
			t.Errorf("%s: quero %t", conta, quer)
		}
	}
}
