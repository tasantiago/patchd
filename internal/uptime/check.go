package uptime

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/tasantiago/patchd/internal/httpx"
	"github.com/tasantiago/patchd/internal/texto"
)

const (
	checkTimeout = 10 * time.Second
	maxBody      = 64 << 10
	maxHops      = 5
)

// Checker confere endereços. O zero não serve: use NewChecker.
type Checker struct {
	roots     *x509.CertPool
	transport http.RoundTripper
	dial      func(ctx context.Context, network, addr string) (net.Conn, error)
	timeout   time.Duration
	now       func() time.Time
}

// NewChecker confere os certificados com as CAs do sistema e as de extraCA (PEM; a da instituição).
func NewChecker(extraCA []byte) *Checker {
	roots, err := x509.SystemCertPool()
	if err != nil || roots == nil {
		roots = x509.NewCertPool()
	}
	roots.AppendCertsFromPEM(extraCA)
	return &Checker{roots: roots, timeout: checkTimeout, now: time.Now, transport: httpx.OutboundTLS(tlsConfig()), dial: httpx.DialOutbound}
}

// tlsConfig aceita o que um navegador ainda aceita, para o sistema velho não parecer fora do ar. O
// certificado é conferido depois, em cert: uma CA que este servidor não conhece não quer dizer que o sistema
// caiu, porque os computadores podem conhecê-la. Nenhum segredo vai no pedido.
func tlsConfig() *tls.Config {
	var suites []uint16
	for _, l := range [][]*tls.CipherSuite{tls.CipherSuites(), tls.InsecureCipherSuites()} {
		for _, s := range l {
			suites = append(suites, s.ID)
		}
	}
	return &tls.Config{InsecureSkipVerify: true, MinVersion: tls.VersionTLS10, CipherSuites: suites, // #nosec G402 -- explicado acima
		GetClientCertificate: func(info *tls.CertificateRequestInfo) (*tls.Certificate, error) {
			if asked, ok := info.Context().Value(askedKey{}).(*atomic.Bool); ok {
				asked.Store(true)
			}
			return new(tls.Certificate), nil // nenhum
		}}
}

// Check confere o endereço agora.
func (c *Checker) Check(ctx context.Context, a Address) Result {
	ctx, cancel := context.WithTimeout(ctx, c.timeout)
	defer cancel()
	start := time.Now()
	var r Result
	if a.URL == nil {
		r = c.port(ctx, a.Host)
	} else {
		r = c.page(ctx, a.URL)
	}
	r.Took = time.Since(start)
	return r
}

func (c *Checker) port(ctx context.Context, addr string) Result {
	conn, err := c.dial(ctx, "tcp", addr)
	if err != nil {
		return Result{Reason: c.why(err)}
	}
	_ = conn.Close()
	return Result{Up: true}
}

func (c *Checker) page(ctx context.Context, u *url.URL) Result {
	ctx = context.WithValue(ctx, askedKey{}, new(atomic.Bool))
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return Result{Reason: "endereço inválido"}
	}
	req.Header.Set("User-Agent", "patchd (confere se o sistema está no ar)")
	client := &http.Client{Transport: c.transport, CheckRedirect: func(next *http.Request, via []*http.Request) error {
		// Só dentro do mesmo servidor (http para https, / para /login). Quem manda para o login único de outro
		// endereço já respondeu: está no ar.
		if len(via) > maxHops || !strings.EqualFold(next.URL.Hostname(), via[0].URL.Hostname()) {
			return http.ErrUseLastResponse
		}
		return nil
	}}
	resp, err := client.Do(req) // #nosec G107 G704 -- o endereço é do administrador, e o transporte recusa o próprio servidor
	if refusedWithout(ctx, err) {
		return Result{Up: true, Note: onlyWithCertificate}
	}
	if err != nil {
		return Result{Reason: c.why(err)}
	}
	defer resp.Body.Close()
	_, readErr := io.Copy(io.Discard, io.LimitReader(resp.Body, maxBody))
	var r Result
	if resp.TLS != nil {
		var bad string
		if r.CertUntil, bad, r.Note = c.cert(resp.TLS, resp.Request.URL.Hostname()); bad != "" {
			r.Reason = bad
			return r
		}
	}
	switch code := resp.StatusCode; {
	case code >= 500:
		r.Reason, r.Note = fmt.Sprintf("respondeu com o erro %d", code), ""
	case refusedWithout(ctx, readErr):
		r.Up, r.Note = true, onlyWithCertificate
	case readErr != nil:
		r.Reason, r.Note = c.why(readErr), ""
	case code == http.StatusNotFound || code == http.StatusGone:
		r.Up, r.Note = true, fmt.Sprintf("respondeu %d (página não encontrada): confira o endereço cadastrado", code)
	default: // 401 e 403 são a tela de login de muita gente
		r.Up = true
	}
	return r
}

// askedKey marca, no contexto do pedido, que o servidor pediu o certificado digital de quem entra.
type askedKey struct{}

const onlyWithCertificate = "só abre com o certificado digital de quem entra: o resto não é conferido"

// refusedWithout: o servidor respondeu, pediu o certificado digital da pessoa e desligou por falta dele.
func refusedWithout(ctx context.Context, err error) bool {
	asked, ok := ctx.Value(askedKey{}).(*atomic.Bool)
	return err != nil && ok && asked.Load() && strings.Contains(err.Error(), "tls: ")
}

// cert olha o certificado como o navegador olharia. bad: o navegador mostra um erro no lugar da página.
func (c *Checker) cert(cs *tls.ConnectionState, host string) (until time.Time, bad, note string) {
	if len(cs.PeerCertificates) == 0 {
		return time.Time{}, "", ""
	}
	leaf, now := cs.PeerCertificates[0], c.now()
	until = leaf.NotAfter
	switch {
	case now.After(leaf.NotAfter):
		return until, "o certificado venceu em " + leaf.NotAfter.Format("02/01/2006") + ": o navegador mostra um erro no lugar da página", ""
	case now.Before(leaf.NotBefore):
		return until, "o certificado só vale a partir de " + leaf.NotBefore.Format("02/01/2006"), ""
	case leaf.VerifyHostname(host) != nil:
		return until, "o certificado é de outro nome: o navegador mostra um erro no lugar da página", ""
	}
	inter := x509.NewCertPool()
	for _, x := range cs.PeerCertificates[1:] {
		inter.AddCert(x)
	}
	if _, err := leaf.Verify(x509.VerifyOptions{Roots: c.roots, Intermediates: inter, CurrentTime: now}); err != nil {
		return until, "", "este servidor não conhece a CA do certificado; confira se os computadores conhecem"
	}
	return until, "", ""
}

// why traduz a falha para quem atende.
func (c *Checker) why(err error) string {
	var dns *net.DNSError
	var ne net.Error
	var record tls.RecordHeaderError
	text := strings.ToLower(err.Error())
	switch {
	case errors.Is(err, httpx.ErrInternalAddress):
		return "o nome aponta para o próprio servidor do patchd: não é conferido"
	case errors.As(err, &dns) && dns.IsNotFound:
		return "o DNS não conhece o nome " + texto.Clip(dns.Name, 100)
	case errors.As(err, &dns):
		return "o DNS não respondeu"
	case errors.Is(err, context.DeadlineExceeded), errors.As(err, &ne) && ne.Timeout():
		return fmt.Sprintf("não respondeu em %d segundos", int(c.timeout/time.Second))
	case errors.Is(err, syscall.ECONNREFUSED), strings.Contains(text, "refused"):
		return "recusou a conexão: o serviço parece parado"
	case errors.Is(err, syscall.EHOSTUNREACH), errors.Is(err, syscall.ENETUNREACH), strings.Contains(text, "unreachable"):
		return "não há caminho de rede até ele"
	case errors.As(err, &record), strings.Contains(text, "server gave http response to https client"):
		return "não fala HTTPS nesta porta"
	case strings.Contains(text, "tls: "):
		return "não aceitou a conexão segura (TLS)"
	case errors.Is(err, io.EOF), errors.Is(err, io.ErrUnexpectedEOF), errors.Is(err, syscall.ECONNRESET), strings.Contains(text, "forcibly closed"), strings.Contains(text, "aborted"):
		return "fechou a conexão sem responder"
	}
	var ue *url.Error
	if errors.As(err, &ue) { // sem o endereço, que já está na tela
		err = ue.Err
	}
	return "não respondeu: " + texto.Clip(strings.Join(strings.Fields(err.Error()), " "), 120)
}
