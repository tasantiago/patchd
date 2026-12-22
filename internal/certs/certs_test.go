package certs

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"math/big"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/protocol"
)

// certificado emite um de teste, por uma autoridade de mentira.
func certificado(t *testing.T, de, ate time.Time, org, nome string, muda func(*x509.Certificate)) []byte {
	t.Helper()
	chave, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	ac := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "AC Exemplo v5", Organization: []string{org}}, NotBefore: de, NotAfter: ate, IsCA: true, BasicConstraintsValid: true}
	x := &x509.Certificate{SerialNumber: big.NewInt(time.Now().UnixNano()), Subject: pkix.Name{CommonName: nome}, NotBefore: de, NotAfter: ate, BasicConstraintsValid: true}
	if muda != nil {
		muda(x)
	}
	pai := ac
	if x.Subject.CommonName == ac.Subject.CommonName {
		pai = x // autoassinado
	}
	der, err := x509.CreateCertificate(rand.Reader, x, pai, chave.Public(), chave)
	if err != nil {
		t.Fatal(err)
	}
	return der
}

// O nome sai sem o documento; o que não explica chamado (autoassinado, autoridade, vida curta, muito
// velho) não sai da máquina.
func TestLeCertificado(t *testing.T) {
	agora := time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC)
	ano, mes := 365*24*time.Hour, 30*24*time.Hour
	der := certificado(t, agora.Add(-ano), agora.Add(-mes), "ICP-Brasil", "FULANO DE TAL:00000000191", nil)
	c, ok := certOf(der, `EXEMPLO\fulano`, agora)
	if !ok || c.Name != "FULANO DE TAL" || !c.ICP || c.Issuer != "AC Exemplo v5" || c.Person != `EXEMPLO\fulano` || !c.Until.Equal(agora.Add(-mes)) {
		t.Errorf("%t %+v", ok, c)
	}
	for nome, quer := range map[string]string{"EMPRESA EXEMPLO LTDA:00000000000191": "EMPRESA EXEMPLO LTDA", "Fulano 000.000.001-91": "Fulano", "pc-900001.exemplo.local": "pc-900001.exemplo.local", "Turma 2026": "Turma 2026"} {
		if c, ok := certOf(certificado(t, agora, agora.Add(ano), "Exemplo", nome, nil), "", agora); !ok || c.Name != quer || c.ICP {
			t.Errorf("%s: %t %+v", nome, ok, c)
		}
	}
	semNome := certificado(t, agora, agora.Add(ano), "Exemplo", "", func(x *x509.Certificate) { x.DNSNames = []string{"pc-900001.exemplo.local"} })
	if c, ok := certOf(semNome, "", agora); !ok || c.Name != "pc-900001.exemplo.local" {
		t.Errorf("o da máquina, sem nome: %t %+v", ok, c)
	}
	for nome, der := range map[string][]byte{
		"autoassinado": certificado(t, agora, agora.Add(ano), "Exemplo", "AC Exemplo v5", func(x *x509.Certificate) { x.Subject.Organization = []string{"Exemplo"} }),
		"autoridade":   certificado(t, agora, agora.Add(ano), "Exemplo", "Outra AC", func(x *x509.Certificate) { x.IsCA = true }),
		"vida curta":   certificado(t, agora.Add(-48*time.Hour), agora.Add(-24*time.Hour), "Exemplo", "pc", nil),
		"muito velho":  certificado(t, agora.Add(-3*ano), agora.Add(-2*ano), "ICP-Brasil", "FULANO", nil),
		"estragado":    der[:len(der)/2],
		"vazio":        nil,
	} {
		if c, ok := certOf(der, "", agora); ok {
			t.Errorf("%s: %+v", nome, c)
		}
	}
}

func TestArrumaCertificados(t *testing.T) {
	agora := time.Now()
	var l []protocol.DiagCert
	for i := range protocol.MaxDiagCerts + 5 {
		c := protocol.DiagCert{Name: "x", Until: agora.Add(time.Duration(i) * time.Hour)}
		l = append(l, c, c)
	}
	l = tidyCerts(l)
	if len(l) != protocol.MaxDiagCerts || !l[0].Until.After(l[1].Until) || !l[0].Until.Equal(agora.Add(time.Duration(protocol.MaxDiagCerts+4)*time.Hour)) {
		t.Errorf("%d %+v", len(l), l[0])
	}
}
