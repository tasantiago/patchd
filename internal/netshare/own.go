package netshare

import (
	"errors"

	"github.com/tasantiago/patchd/internal/protocol"
)

// Own é uma pasta de rede da própria pessoa, vista pela Central, na conta dela (docs/resolver.md).
type Own struct {
	protocol.DiagShare
	// Off: a letra não está ligada nesta sessão, embora a pasta seja dela (o X vermelho do Windows).
	Off bool
}

// ErrReconnect: este sistema não religa uma pasta por aqui.
var ErrReconnect = errors.New("este sistema não religa a pasta por aqui")
