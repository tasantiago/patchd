package certs

import (
	"context"
	"errors"
	"fmt"
	"runtime"
	"slices"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"

	"github.com/tasantiago/patchd/internal/platform"
	"github.com/tasantiago/patchd/internal/protocol"
)

// maxStoreCerts: quantos certificados de um repositório são olhados.
const maxStoreCerts = 500

// Read lê o repositório Pessoal do computador e o de cada pessoa com sessão aberta. Com erro, a lista é
// o que deu para ler.
func Read(ctx context.Context, now time.Time) ([]protocol.DiagCert, error) {
	var out []protocol.DiagCert
	take := func(person string, ders [][]byte) {
		for _, d := range ders {
			if x, ok := certOf(d, person, now); ok {
				out = append(out, x)
			}
		}
	}
	ders, failed := storeCerts(windows.CERT_SYSTEM_STORE_LOCAL_MACHINE)
	take("", ders)
	// O repositório Pessoal mora no perfil da pessoa: lê-se como ela.
	err := platform.EachUserSession(ctx, protocol.MaxDiagAccounts, func(person, _ string, tok windows.Token) {
		ders, err := platform.AsUser(ctx, tok, func() ([][]byte, error) { return storeCerts(windows.CERT_SYSTEM_STORE_CURRENT_USER) })
		if err != nil {
			failed = errors.Join(failed, fmt.Errorf("de %s: %w", person, err))
		}
		take(person, ders)
	})
	return tidyCerts(out), errors.Join(failed, err)
}

// storeCerts: os certificados do repositório Pessoal ("My") do lugar dado, só para leitura.
func storeCerts(where uint32) ([][]byte, error) {
	name, err := windows.UTF16PtrFromString("My")
	if err != nil {
		return nil, err
	}
	h, err := windows.CertOpenStore(windows.CERT_STORE_PROV_SYSTEM, 0, 0, where|windows.CERT_STORE_READONLY_FLAG|windows.CERT_STORE_OPEN_EXISTING_FLAG,
		uintptr(unsafe.Pointer(name))) // #nosec G103 -- ponteiro para o nome, só durante a chamada
	runtime.KeepAlive(name)
	if errors.Is(err, windows.ERROR_FILE_NOT_FOUND) {
		return nil, nil // a pessoa nunca teve um
	}
	if err != nil {
		return nil, fmt.Errorf("abrir o repositório de certificados: %w", err)
	}
	defer func() { _ = windows.CertCloseStore(h, 0) }()
	var out [][]byte
	var cur *windows.CertContext
	for len(out) < maxStoreCerts {
		cur, err = windows.CertEnumCertificatesInStore(h, cur) // libera o anterior; no fim, devolve nil
		if cur == nil {
			if err != nil && !errors.Is(err, windows.Errno(windows.CRYPT_E_NOT_FOUND)) && !errors.Is(err, windows.ERROR_NO_MORE_FILES) {
				return out, fmt.Errorf("ler os certificados: %w", err)
			}
			return out, nil
		}
		out = append(out, slices.Clone(unsafe.Slice(cur.EncodedCert, cur.Length))) // #nosec G103 -- o conteúdo é do contexto, com o tamanho dele
	}
	_ = windows.CertFreeCertificateContext(cur)
	return out, nil
}
