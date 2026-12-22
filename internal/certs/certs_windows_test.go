package certs

import (
	"os"
	"testing"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"

	"github.com/tasantiago/patchd/internal/platform"
	"github.com/tasantiago/patchd/internal/protocol"
)

// Lê de verdade os repositórios do computador e de quem roda o teste, com o token dele (o caminho que o
// agente usa com o de cada sessão).
func TestCertificadosDeVerdade(t *testing.T) {
	if _, err := storeCerts(windows.CERT_SYSTEM_STORE_LOCAL_MACHINE); err != nil {
		t.Errorf("do computador: %v", err)
	}
	var tok windows.Token
	if err := windows.OpenProcessToken(windows.CurrentProcess(), windows.TOKEN_DUPLICATE|windows.TOKEN_QUERY|windows.TOKEN_IMPERSONATE, &tok); err != nil {
		t.Fatal(err)
	}
	defer tok.Close()
	minhas := func() ([][]byte, error) { // como o agente lê as de cada sessão
		return platform.AsUser(t.Context(), tok, func() ([][]byte, error) { return storeCerts(windows.CERT_SYSTEM_STORE_CURRENT_USER) })
	}
	antes, err := minhas()
	if err != nil {
		t.Fatalf("de quem roda o teste: %v", err)
	}
	if err := platform.EachUserSession(t.Context(), protocol.MaxDiagAccounts, func(string, string, windows.Token) {}); err != nil {
		t.Errorf("sessões: %v", err)
	}
	if os.Getenv("PATCHD_TEST_CORRECOES") == "" {
		t.Skip("PATCHD_TEST_CORRECOES não definido: instala um certificado de teste (só no CI)")
	}
	agora := time.Now()
	der := certificado(t, agora.AddDate(-1, 0, 0), agora.Add(-24*time.Hour), "ICP-Brasil", "PESSOA DE TESTE:00000000191", nil)
	name, _ := windows.UTF16PtrFromString("My")
	h, err := windows.CertOpenStore(windows.CERT_STORE_PROV_SYSTEM, 0, 0, windows.CERT_SYSTEM_STORE_CURRENT_USER, uintptr(unsafe.Pointer(name)))
	if err != nil {
		t.Fatal(err)
	}
	defer windows.CertCloseStore(h, 0)
	c, err := windows.CertCreateCertificateContext(windows.X509_ASN_ENCODING, &der[0], uint32(len(der)))
	if err != nil {
		t.Fatal(err)
	}
	var posto *windows.CertContext
	if err := windows.CertAddCertificateContextToStore(h, c, windows.CERT_STORE_ADD_ALWAYS, &posto); err != nil {
		t.Fatal(err)
	}
	defer windows.CertDeleteCertificateFromStore(posto) // também libera o contexto
	depois, err := minhas()
	if err != nil || len(depois) != len(antes)+1 {
		t.Fatalf("%d, antes %d: %v", len(depois), len(antes), err)
	}
	var achou protocol.DiagCert
	for _, d := range depois {
		if x, ok := certOf(d, `EXEMPLO\teste`, agora); ok && x.ICP {
			achou = x
		}
	}
	if achou.Name != "PESSOA DE TESTE" || !achou.Until.Before(agora) {
		t.Errorf("%+v", achou)
	}
}
