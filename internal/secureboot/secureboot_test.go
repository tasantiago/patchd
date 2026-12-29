package secureboot

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/binary"
	"math/big"
	"slices"
	"testing"
	"time"
)

func certificado(t testing.TB, nome string) []byte {
	t.Helper()
	k, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	c := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: nome}, NotBefore: time.Unix(0, 0), NotAfter: time.Unix(1<<31, 0)}
	b, err := x509.CreateCertificate(rand.Reader, c, c, k.Public(), k)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// lista monta uma EFI_SIGNATURE_LIST: o tipo, os tamanhos, um cabeçalho e as entradas (todas do mesmo tamanho).
func lista(tipo []byte, cabecalho int, entradas ...[]byte) []byte {
	each := ownerSize + len(entradas[0])
	b := append([]byte{}, tipo...)
	b = binary.LittleEndian.AppendUint32(b, uint32(listHeader+cabecalho+each*len(entradas)))
	b = binary.LittleEndian.AppendUint32(b, uint32(cabecalho))
	b = binary.LittleEndian.AppendUint32(b, uint32(each))
	b = append(b, make([]byte, cabecalho)...)
	for _, e := range entradas {
		b = append(append(b, make([]byte, ownerSize)...), e...)
	}
	return b
}

func TestDB(t *testing.T) {
	velho, novo, win := certificado(t, "Microsoft Corporation UEFI CA 2011"), certificado(t, "Microsoft UEFI CA 2023"), certificado(t, "Microsoft Windows Production PCA 2011")
	sha := make([]byte, 16) // outro tipo: um hash
	db := slices.Concat(lista(certX509, 0, win), lista(sha, 0, make([]byte, 32), make([]byte, 32)), lista(certX509, 8, velho))
	if n := Names(db); !slices.Equal(n, []string{"Microsoft Windows Production PCA 2011", "Microsoft Corporation UEFI CA 2011"}) || FromDB(n) != Old {
		t.Errorf("%q", n)
	}
	if n := Names(append(db, lista(certX509, 0, novo)...)); FromDB(n) != New {
		t.Errorf("%q", n)
	}
	if n := Names(lista(certX509, 0, []byte("não é um certificado"))); len(n) != 0 || FromDB(n) != "" {
		t.Errorf("%q", n)
	}
	if FromDB([]string{"Chave da casa"}) != "" {
		t.Error("uma placa com chaves próprias não é julgada")
	}
	// Cortada em qualquer ponto, não passa do que leu.
	for i := range len(db) {
		if n := Names(db[:i]); len(n) > 2 {
			t.Fatalf("%d: %q", i, n)
		}
	}
}

func TestFromWindows(t *testing.T) {
	for v, quer := range map[string]string{"Updated": New, "InProgress": Moving, " notstarted ": Old, "": "", "Outro": ""} {
		if g := FromWindows(v); g != quer || !Valid(g) {
			t.Errorf("%q: %q, quero %q", v, g, quer)
		}
	}
	if Valid("2024") {
		t.Error("aceitou um valor desconhecido")
	}
}

func FuzzNames(f *testing.F) {
	f.Add(lista(certX509, 0, certificado(f, "a")))
	f.Add([]byte{})
	f.Add(make([]byte, 64))
	f.Fuzz(func(_ *testing.T, b []byte) { Names(b) })
}
