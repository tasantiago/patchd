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
	proxy     func(*http.Request) (*url.URL, error) // só no ForComputer
}

// As etapas de uma conferência: onde ela parou (Result.Step).
const (
	StepName    = "nome"      // o nome não foi encontrado
	StepProxy   = "proxy"     // a saída para a internet não respondeu, ou pediu a conta
	StepBlocked = "saida"     // o firewall da máquina que confere não deixou sair
	StepConnect = "conexao"   // o servidor não respondeu, ou recusou
	StepSecure  = "seguranca" // a conexão segura não se formou, ou o certificado não serve
	StepAnswer  = "resposta"  // conectou, e a resposta não veio ou é um erro
)

// NewChecker confere os certificados com as CAs do sistema e as de extraCA (PEM; a da instituição).
func NewChecker(extraCA []byte) *Checker {
	roots, err := x509.SystemCertPool()
	if err != nil || roots == nil {
		roots = x509.NewCertPool()
	}
	roots.AppendCertsFromPEM(extraCA)
	return &Checker{roots: roots, timeout: checkTimeout, now: time.Now, transport: httpx.OutboundTLS(tlsConfig()), dial: httpx.DialOutbound}
}

// ForComputer confere a partir do computador de quem usa (docs/resolver.md): pelo proxy dele (proxy; nil:
// direto), e sem recusar endereço nenhum: quem digita é a própria pessoa, que já pode abri-lo no navegador.
func ForComputer(proxy func(*http.Request) (*url.URL, error)) *Checker {
	roots, err := x509.SystemCertPool()
	if err != nil || roots == nil {
		roots = x509.NewCertPool()
	}
	t := http.DefaultTransport.(*http.Transport).Clone()
	t.TLSClientConfig, t.DisableKeepAlives, t.Proxy = tlsConfig(), true, proxy
	t.OnProxyConnectResponse = func(_ context.Context, _ *url.URL, _ *http.Request, r *http.Response) error {
		if r.StatusCode != http.StatusOK {
			return proxyRefused(r.StatusCode)
		}
		return nil
	}
	return &Checker{roots: roots, timeout: checkTimeout, now: time.Now, transport: t, dial: (&net.Dialer{}).DialContext, proxy: proxy}
}

// proxyRefused: o proxy respondeu com este código no lugar de abrir o caminho.
type proxyRefused int

func (p proxyRefused) Error() string { return fmt.Sprintf("o proxy respondeu %d", int(p)) }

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

// Name confere só se o nome existe: o que atende por UDP não responde a estranhos.
func (c *Checker) Name(ctx context.Context, host string) Result {
	ctx, cancel := context.WithTimeout(ctx, c.timeout)
	defer cancel()
	if _, err := net.DefaultResolver.LookupHost(ctx, host); err != nil {
		return c.fault(err)
	}
	return Result{Up: true}
}

func (c *Checker) port(ctx context.Context, addr string) Result {
	conn, err := c.dial(ctx, "tcp", addr)
	if err != nil {
		return c.fault(err)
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
		return Result{Up: true, Note: onlyWithCertificate, AsksCert: true}
	}
	if err != nil {
		return c.fault(err)
	}
	defer resp.Body.Close()
	_, readErr := io.Copy(io.Discard, io.LimitReader(resp.Body, maxBody))
	var r Result
	if resp.TLS != nil {
		r = c.cert(resp.TLS, resp.Request.URL.Hostname())
	}
	if r.Answered = true; r.CertBad != "" {
		return r
	}
	r.Code = resp.StatusCode
	switch code := resp.StatusCode; {
	case code >= 500:
		r.Reason, r.Note, r.Step = fmt.Sprintf("respondeu com o erro %d", code), "", StepAnswer
	case refusedWithout(ctx, readErr):
		r.Up, r.Note, r.AsksCert = true, onlyWithCertificate, true
	case readErr != nil:
		f := c.fault(readErr)
		r.Reason, r.Note, r.Step = f.Reason, "", f.Step
	case code == http.StatusProxyAuthRequired && c.proxy != nil:
		r.Reason, r.Note, r.Step = "o proxy pede a conta", "", StepProxy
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

// cert olha o certificado como o navegador olharia. CertBad: o navegador mostra um erro no lugar da página.
func (c *Checker) cert(cs *tls.ConnectionState, host string) Result {
	if len(cs.PeerCertificates) == 0 {
		return Result{}
	}
	leaf, now := cs.PeerCertificates[0], c.now()
	until := leaf.NotAfter
	bad := func(what, reason string) Result {
		return Result{CertUntil: until, Step: StepSecure, CertBad: what, Reason: reason}
	}
	switch {
	case now.After(leaf.NotAfter):
		return bad(CertExpired, "o certificado venceu em "+leaf.NotAfter.Format("02/01/2006")+": o navegador mostra um erro no lugar da página")
	case now.Before(leaf.NotBefore):
		return bad(CertFuture, "o certificado só vale a partir de "+leaf.NotBefore.Format("02/01/2006"))
	case leaf.VerifyHostname(host) != nil:
		return bad(CertName, "o certificado é de outro nome: o navegador mostra um erro no lugar da página")
	}
	inter := x509.NewCertPool()
	for _, x := range cs.PeerCertificates[1:] {
		inter.AddCert(x)
	}
	if _, err := leaf.Verify(x509.VerifyOptions{Roots: c.roots, Intermediates: inter, CurrentTime: now}); err != nil {
		return Result{CertUntil: until, UnknownCA: true, Note: "este servidor não conhece a CA do certificado; confira se os computadores conhecem"}
	}
	return Result{CertUntil: until}
}

// fault traduz a falha para quem atende, e diz em que etapa foi.
func (c *Checker) fault(err error) Result {
	var dns *net.DNSError
	var ne net.Error
	var record tls.RecordHeaderError
	var op *net.OpError
	var denied proxyRefused
	text, kind := strings.ToLower(err.Error()), failureOf(err)
	switch {
	case errors.As(err, &denied):
		return Result{Step: StepProxy, Code: int(denied), Reason: denied.Error()}
	case errors.As(err, &op) && op.Op == "proxyconnect":
		return Result{Step: StepProxy, Reason: "o proxy não respondeu"}
	case errors.Is(err, httpx.ErrInternalAddress):
		return Result{Step: StepConnect, Reason: "o nome aponta para o próprio servidor do patchd: não é conferido"}
	case errors.As(err, &dns) && dns.IsNotFound:
		return Result{Step: StepName, Reason: "o DNS não conhece o nome " + texto.Clip(dns.Name, 100)}
	case errors.As(err, &dns):
		return Result{Step: StepName, Reason: "o DNS não respondeu"}
	case errors.Is(err, context.DeadlineExceeded), errors.As(err, &ne) && ne.Timeout():
		return Result{Step: StepConnect, Reason: fmt.Sprintf("não respondeu em %d segundos", int(c.timeout/time.Second))}
	case kind == refused:
		return Result{Step: StepConnect, Reason: "recusou a conexão: o serviço parece parado", Answered: true}
	case kind == noPath:
		return Result{Step: StepConnect, Reason: "não há caminho de rede até ele"}
	case kind == blocked:
		return Result{Step: StepBlocked, Reason: "o firewall desta máquina não deixou a conexão sair"}
	case errors.As(err, &record), strings.Contains(text, "server gave http response to https client"):
		return Result{Step: StepSecure, Reason: "não fala HTTPS nesta porta", Answered: true}
	case strings.Contains(text, "tls: "):
		return Result{Step: StepSecure, Reason: "não aceitou a conexão segura (TLS)", Answered: true}
	case errors.Is(err, io.EOF), errors.Is(err, io.ErrUnexpectedEOF), kind == cut:
		return Result{Step: StepAnswer, Reason: "fechou a conexão sem responder", Answered: true}
	}
	var ue *url.Error
	if errors.As(err, &ue) { // sem o endereço, que já está na tela
		err = ue.Err
	}
	return Result{Step: StepConnect, Reason: "não respondeu: " + texto.Clip(strings.Join(strings.Fields(err.Error()), " "), 120)}
}
