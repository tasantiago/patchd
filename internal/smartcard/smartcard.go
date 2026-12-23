// Package smartcard diz se há um token ou uma leitora de cartão ligada ao computador, e se há um cartão nela
// (docs/resolver.md). Só a presença: nada do cartão é lido, e nenhum PIN é pedido.
package smartcard

import (
	"errors"
	"strings"
)

// Reader é uma leitora, ou um token (que é a leitora com o cartão dentro).
type Reader struct {
	Name string
	Card bool // há um cartão nela
}

// ErrUnsupported: este sistema não diz.
var ErrUnsupported = errors.New("este sistema não informa as leitoras")

// real: a leitora existe na mesa. O Windows Hello e o cartão virtual também se apresentam como leitoras.
func real(name string) bool {
	n := strings.ToLower(name)
	return n != "" && !strings.Contains(n, "windows hello") && !strings.Contains(n, "virtual smart card")
}
