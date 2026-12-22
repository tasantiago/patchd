// Package certs lê os certificados digitais instalados num computador, para o diagnóstico
// (docs/diagnostico.md) e para a pergunta ao parque (docs/investigar.md): o do computador (VPN,
// Wi-Fi) e o de quem está com a sessão aberta (assinar, entrar em sistema que pede certificado). Só o
// nome, quem emitiu e a validade: nem chave, nem o número do documento que a ICP-Brasil põe no nome.
package certs

import (
	"bytes"
	"cmp"
	"crypto/x509"
	"crypto/x509/pkix"
	"errors"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/tasantiago/patchd/internal/protocol"
)

// ErrUnsupported: este sistema não tem um repositório de certificados que o agente leia.
var ErrUnsupported = errors.New("só o Windows tem um repositório de certificados que o agente lê")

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

// routine: emissores de certificados que o próprio Windows, o Microsoft 365 e a gerência criam e
// renovam: vencidos, não explicam chamado nenhum.
var routine = []string{"ms-organization", "communications server", "token signing public key", "microsoft intune", "sms issuing", "tokenbinding"}

// Current: um por pessoa e nome, o que vence mais tarde (o velho fica no computador depois da
// renovação), sem os de rotina, na ordem em que vieram.
func Current(l []protocol.DiagCert) []protocol.DiagCert {
	at := map[string]int{}
	var out []protocol.DiagCert
	for _, x := range l {
		if slices.ContainsFunc(routine, func(n string) bool { return strings.Contains(strings.ToLower(x.Issuer), n) }) {
			continue
		}
		k := strings.ToLower(x.Person + "|" + x.Name)
		if i, ok := at[k]; !ok {
			at[k] = len(out)
			out = append(out, x)
		} else if x.Until.After(out[i].Until) {
			out[i] = x
		}
	}
	return out
}
