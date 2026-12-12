package vizinhos

import (
	"context"
	"net"
	"net/netip"
	"testing"
)

// As funções de verdade, na máquina do teste: as redes saem só IPv4, sem loopback nem enlace
// local, com o próprio endereço dentro da rede; a sondagem acha uma porta aberta e não acha
// uma fechada; o vigia novo vem com tudo ligado.
func TestFuncoesDoSistema(t *testing.T) {
	for _, n := range systemNets() {
		if !n.Self.Is4() || n.Self.IsLoopback() || n.Self.IsLinkLocalUnicast() || !n.Prefix.Contains(n.Self) || n.Prefix.Bits() < 8 {
			t.Errorf("rede fora do esperado: %+v", n)
		}
	}

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Skip("sem rede local para o teste:", err)
	}
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			_ = c.Close()
		}
	}()
	porta := ln.Addr().(*net.TCPAddr).Port
	lo := netip.MustParseAddr("127.0.0.1")
	if !dialTCP(context.Background(), lo, porta) {
		t.Error("porta aberta não respondeu")
	}
	_ = ln.Close()
	if dialTCP(context.Background(), lo, porta) {
		t.Error("porta fechada respondeu")
	}
	// O nome do 127.0.0.1 vem do /etc/hosts (sem rede): quando há, passa pela limpeza.
	if n := lookupName(context.Background(), lo); n != "" && cleanName(n) == "" {
		t.Errorf("nome %q não passa na conferência do protocolo", n)
	}

	w := New()
	if w.Nets == nil || w.ARP == nil || w.Dial == nil || w.Lookup == nil || w.Now == nil || w.Away != nil {
		t.Errorf("vigia novo incompleto: %+v", w)
	}
	w.Kick() // sem a goroutine: não trava
}
