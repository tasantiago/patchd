package diag

import (
	"bytes"
	"cmp"
	"crypto/x509"
	"crypto/x509/pkix"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/tasantiago/patchd/internal/protocol"
)

// Os certificados digitais (docs/diagnostico.md): o do computador (VPN, Wi-Fi) e o de quem está conectado
// (assinar, entrar em sistema que pede certificado). Só o nome, quem emitiu e a validade: nem chave,
// nem o número do documento que a ICP-Brasil põe no nome.

const (
	certMinLife = 60 * 24 * time.Hour  // os de vida curta se renovam sozinhos
	certOld     = 400 * 24 * time.Hour // o vencido há mais que isso ninguém sente falta
)

// certDigits: o CPF ou o CNPJ depois do nome ("FULANO DE TAL:00000000000"), ou solto no texto.
var certDigits = regexp.MustCompile(`:?\s*\d[\d./-]{9,}\d`)

func certName(n pkix.Name, dns []string) string {
	s := strings.TrimSpace(certDigits.ReplaceAllString(n.CommonName, ""))
	if s == "" && len(dns) > 0 {
		s = dns[0]
	}
	return cmp.Or(s, strings.Join(n.Organization, ", "), "sem nome")
}

// certOf lê um certificado. ok falso: não interessa (autoassinado, de autoridade, de vida curta,
// vencido há muito tempo) ou não deu para ler. person vazio: é do computador.
func certOf(der []byte, person string, now time.Time) (c protocol.DiagCert, ok bool) {
	x, err := x509.ParseCertificate(der)
	if err != nil || x.IsCA || bytes.Equal(x.RawIssuer, x.RawSubject) || x.NotAfter.Sub(x.NotBefore) < certMinLife || now.Sub(x.NotAfter) > certOld {
		return c, false
	}
	c = protocol.DiagCert{Person: person, Name: certName(x.Subject, x.DNSNames), Issuer: cmp.Or(x.Issuer.CommonName, strings.Join(x.Issuer.Organization, ", ")),
		From: x.NotBefore.UTC(), Until: x.NotAfter.UTC()}
	for _, o := range x.Issuer.Organization {
		c.ICP = c.ICP || strings.EqualFold(o, "ICP-Brasil")
	}
	return c, true
}

// tidyCerts: sem repetir, os que vencem mais tarde primeiro (o corte leva os mais velhos).
func tidyCerts(l []protocol.DiagCert) []protocol.DiagCert {
	slices.SortStableFunc(l, func(a, b protocol.DiagCert) int { return b.Until.Compare(a.Until) })
	l = slices.CompactFunc(l, func(a, b protocol.DiagCert) bool { return a == b })
	return l[:min(len(l), protocol.MaxDiagCerts)]
}
