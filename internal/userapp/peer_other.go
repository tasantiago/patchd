//go:build !linux

package userapp

import "net"

// ownPeer: no Windows, um usuário comum não lê a linha de comando dos processos de outro. No Mac, o
// endereço só passa pelo /usr/bin/open, que termina em instantes: o navegador o recebe por evento.
func ownPeer(net.Conn) bool { return true }
