package httpx

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"syscall"
	"time"
)

// ErrInternalAddress: o endereço pedido é do próprio servidor (ou só desta rede local de um salto,
// onde fica o serviço de metadados das nuvens).
var ErrInternalAddress = errors.New("endereço do próprio servidor recusado")

type directKey struct{}

// Outbound é o transporte de quem busca um endereço que veio de fora: o link do instalador digitado
// no painel, o que uma máquina pediu ao cache, o destino de um redirecionamento. Recusa o próprio
// servidor (loopback) e o link-local (169.254.0.0/16, fe80::/10), que nunca têm um instalador e onde
// moram os serviços que confiam em quem fala de dentro. A conferência é no endereço IP da conexão,
// depois do DNS: um nome que aponta para 127.0.0.1 também não passa. A rede interna continua valendo
// (a instituição pode ter o seu espelho). Pelo proxy do ambiente, quem decide é o proxy.
func Outbound() http.RoundTripper {
	t := http.DefaultTransport.(*http.Transport).Clone()
	d := &net.Dialer{Timeout: 30 * time.Second, KeepAlive: 30 * time.Second, ControlContext: refuseInternal}
	t.DialContext = d.DialContext
	return &outbound{t: t}
}

type outbound struct{ t *http.Transport }

func (o *outbound) RoundTrip(r *http.Request) (*http.Response, error) {
	if o.t.Proxy != nil {
		switch u, err := o.t.Proxy(r); {
		case err != nil:
			return nil, err
		case u != nil:
			return o.t.RoundTrip(r)
		}
	}
	return o.t.RoundTrip(r.WithContext(context.WithValue(r.Context(), directKey{}, true)))
}

// CloseIdleConnections deixa o http.Client fechar as conexões paradas.
func (o *outbound) CloseIdleConnections() { o.t.CloseIdleConnections() }

func refuseInternal(ctx context.Context, _, address string, _ syscall.RawConn) error {
	if ctx.Value(directKey{}) == nil {
		return nil // a conexão com o proxy, que pode ser local
	}
	ap, err := netip.ParseAddrPort(address)
	if err != nil {
		return fmt.Errorf("%w: %q", ErrInternalAddress, address)
	}
	switch a := ap.Addr().Unmap(); {
	case a.IsLoopback(), a.IsUnspecified(), a.IsLinkLocalUnicast(), a.IsLinkLocalMulticast(), a.IsMulticast():
		return fmt.Errorf("%w: %s", ErrInternalAddress, a)
	}
	return nil
}
