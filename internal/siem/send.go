package siem

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"io"
	"net"
	"net/url"
	"os"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/tasantiago/patchd/internal/httpx"
)

// Os parâmetros (Configuração › Parâmetros › SIEM).
const (
	AddrKey   = "PATCHD_SIEM_ADDR"
	FormatKey = "PATCHD_SIEM_FORMAT"
)

// Config é para onde e como os eventos vão. Vazia: desligado.
type Config struct {
	Scheme, Addr string // tls, tcp ou udp; servidor:porta
	Format       string
}

func (c Config) On() bool { return c.Addr != "" }

// String é o destino como a TI o escreveu.
func (c Config) String() string { return c.Scheme + "://" + c.Addr }

var ports = map[string]string{"tls": "6514", "tcp": "514", "udp": "514"}

// ParseAddr lê "tls://siem.exemplo.local:6514". Sem a porta, a de costume; sem o começo, tls.
func ParseAddr(v string) (Config, error) {
	bad := errors.New("use tls://servidor:6514, tcp://servidor:514 ou udp://servidor:514")
	v = strings.TrimSpace(v)
	if v == "" {
		return Config{}, nil
	}
	if !strings.Contains(v, "://") {
		v = "tls://" + v
	}
	u, err := url.Parse(v)
	if err != nil || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || strings.Trim(u.Path, "/") != "" {
		return Config{}, bad
	}
	c := Config{Scheme: strings.ToLower(u.Scheme)}
	port := ports[c.Scheme]
	if port == "" {
		return Config{}, bad
	}
	if p := u.Port(); p != "" {
		if n, err := strconv.Atoi(p); err != nil || n < 1 || n > 65535 {
			return Config{}, bad
		}
		port = p
	}
	if strings.ContainsFunc(u.Hostname(), func(r rune) bool { return r <= ' ' || r > '~' }) {
		return Config{}, bad
	}
	c.Addr = net.JoinHostPort(u.Hostname(), port)
	return c, nil
}

const (
	dialTimeout  = 10 * time.Second
	writeTimeout = 15 * time.Second
	// maxDatagram: o que cabe num datagrama sem depender de sorte na rede.
	maxDatagram = 8 << 10
)

// settle: quanto se espera, depois de escrever, para ver se o outro lado derrubou a conexão. O syslog não confirma nada.
var settle = 50 * time.Millisecond

// conn é a conexão com o SIEM.
type conn struct {
	cfg  Config
	c    net.Conn
	dial func(ctx context.Context, network, addr string) (net.Conn, error)
	ca   []byte // PEM: a CA da instituição, além das do sistema
}

func (s *conn) close() {
	if s.c != nil {
		_ = s.c.Close()
		s.c = nil
	}
}

func (s *conn) open(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, dialTimeout)
	defer cancel()
	network := "tcp"
	if s.cfg.Scheme == "udp" {
		network = "udp"
	}
	dial := s.dial
	if dial == nil {
		dial = httpx.DialOutbound
	}
	c, err := dial(ctx, network, s.cfg.Addr)
	if err != nil {
		return err
	}
	if s.cfg.Scheme == "tls" {
		roots, err := x509.SystemCertPool()
		if err != nil || roots == nil {
			roots = x509.NewCertPool()
		}
		roots.AppendCertsFromPEM(s.ca)
		host, _, _ := net.SplitHostPort(s.cfg.Addr)
		t := tls.Client(c, &tls.Config{RootCAs: roots, ServerName: host, MinVersion: tls.VersionTLS12})
		if err := t.HandshakeContext(ctx); err != nil {
			_ = c.Close()
			return err
		}
		c = t
	}
	s.c = c
	return nil
}

// alive: o outro lado não fechou. Ele não tem nada a dizer: o que vier é jogado fora.
func (s *conn) alive(wait time.Duration) bool {
	if s.cfg.Scheme == "udp" {
		return true
	}
	_ = s.c.SetReadDeadline(time.Now().Add(wait))
	_, err := s.c.Read(make([]byte, 512))
	return err == nil || errors.Is(err, os.ErrDeadlineExceeded)
}

// send manda as linhas, abrindo a conexão se for preciso. O erro é de todas: quem chama as manda de novo.
func (s *conn) send(ctx context.Context, lines [][]byte) (err error) {
	defer func() {
		if err != nil {
			s.close()
		}
	}()
	if s.c != nil && !s.alive(time.Millisecond) {
		s.close()
	}
	if s.c == nil {
		if err := s.open(ctx); err != nil {
			return err
		}
	}
	_ = s.c.SetWriteDeadline(time.Now().Add(writeTimeout))
	if s.cfg.Scheme == "udp" {
		for _, l := range lines {
			if _, err := s.c.Write(bytes.ToValidUTF8(l[:min(len(l), maxDatagram)], nil)); err != nil {
				return err
			}
		}
		return nil
	}
	var b bytes.Buffer
	for _, l := range lines {
		if s.cfg.Scheme == "tls" { // RFC 5425: o tamanho vai na frente
			fmt.Fprintf(&b, "%d ", len(l))
			b.Write(l)
			continue
		}
		b.Write(l)
		b.WriteByte('\n')
	}
	if _, err := s.c.Write(b.Bytes()); err != nil {
		return err
	}
	if !s.alive(settle) {
		return errors.New("o SIEM fechou a conexão")
	}
	return nil
}

// Explain diz o erro para a TI, sem os termos da biblioteca.
func Explain(err error) string {
	var name *net.DNSError
	var host x509.HostnameError
	var ca x509.UnknownAuthorityError
	var expired x509.CertificateInvalidError
	switch s := err.Error(); {
	case errors.As(err, &name):
		return "o nome do servidor não foi encontrado"
	case errors.As(err, &ca):
		return "o certificado do SIEM não é de uma CA conhecida: use um da CA interna, a mesma do patchd"
	case errors.As(err, &host):
		return "o certificado do SIEM é de outro nome"
	case errors.As(err, &expired):
		return "o certificado do SIEM venceu, ou não serve para isto"
	case errors.Is(err, context.DeadlineExceeded), errors.Is(err, os.ErrDeadlineExceeded), strings.Contains(s, "i/o timeout"):
		return "o SIEM não respondeu a tempo: confira o endereço e o firewall"
	case strings.Contains(s, "connection refused"), strings.Contains(s, "actively refused"):
		return "o SIEM recusou a conexão: confira a porta"
	case strings.Contains(s, "first record does not look like a TLS handshake"):
		return "o SIEM não fala TLS nesta porta: use tcp://, ou ligue o TLS nele"
	case errors.Is(err, syscall.EPIPE), errors.Is(err, syscall.ECONNRESET), errors.Is(err, io.EOF):
		return "o SIEM fechou a conexão"
	default:
		return s
	}
}
