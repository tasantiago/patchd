package uptime

import (
	"errors"
	"slices"
	"syscall"
)

// O que o sistema disse da conexão, pelo número do erro: o texto do Windows vem na língua dele, e o número não é o
// que a biblioteca padrão chama de ECONNREFUSED (netFailures, um por sistema).
type failure int

const (
	otherFailure failure = iota
	refused              // ninguém atende naquela porta
	noPath               // não há caminho de rede
	cut                  // fechou no meio
	blocked              // o firewall, ou o antivírus, desta máquina
)

func failureOf(err error) failure {
	for k, codes := range netFailures {
		if slices.ContainsFunc(codes, func(c syscall.Errno) bool { return errors.Is(err, c) }) {
			return k
		}
	}
	return otherFailure
}
