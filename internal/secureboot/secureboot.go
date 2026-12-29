// Package secureboot lê em que certificados o Secure Boot do computador confia (docs/bios-certificados.md). Os da Microsoft, de 2011, venceram em 2026; os de 2023 tomam o
// lugar. Tudo aqui é leitura.
package secureboot

import (
	"bytes"
	"crypto/x509"
	"encoding/binary"
	"strings"
)

// A situação dos certificados.
const (
	New    = "2023"      // os novos já estão na placa
	Moving = "andamento" // o Windows começou a troca, e falta terminar (em geral, reiniciar)
	Old    = "2011"      // só os que venceram
)

// Valid: um valor que o protocolo aceita; vazio, não se sabe.
func Valid(s string) bool { return s == "" || s == New || s == Moving || s == Old }

// FromWindows traduz o UEFICA2023Status, que o próprio Windows mantém no Registro.
func FromWindows(status string) string {
	switch strings.ToLower(strings.TrimSpace(status)) {
	case "updated":
		return New
	case "inprogress":
		return Moving
	case "notstarted":
		return Old
	}
	return ""
}

// O tipo EFI_CERT_X509_GUID, como a placa o grava: a5c059a1-94e4-4aa7-87b5-ab155c2bf072.
var certX509 = []byte{0xa1, 0x59, 0xc0, 0xa5, 0xe4, 0x94, 0xa7, 0x4a, 0x87, 0xb5, 0xab, 0x15, 0x5c, 0x2b, 0xf0, 0x72}

const (
	listHeader = 16 + 4 + 4 + 4 // o tipo e os três tamanhos de uma EFI_SIGNATURE_LIST
	ownerSize  = 16             // quem pôs a assinatura
)

// Names lê a variável "db" (sem os 4 bytes de atributos do Linux) e devolve o nome de cada certificado. Uma lista malformada encerra a leitura no que já foi lido.
func Names(db []byte) (names []string) {
	for len(db) >= listHeader {
		size, header, each := binary.LittleEndian.Uint32(db[16:]), binary.LittleEndian.Uint32(db[20:]), binary.LittleEndian.Uint32(db[24:])
		if uint64(size) > uint64(len(db)) || uint64(listHeader)+uint64(header) > uint64(size) {
			return names
		}
		if bytes.Equal(db[:16], certX509) && each > ownerSize {
			for entry := db[listHeader+header : size]; uint64(len(entry)) >= uint64(each); entry = entry[each:] {
				if c, err := x509.ParseCertificate(entry[ownerSize:each]); err == nil {
					names = append(names, c.Subject.CommonName)
				}
			}
		}
		db = db[size:]
	}
	return names
}

// FromDB resume a "db" para o Linux: quem assina a partida das distribuições é o "Microsoft UEFI CA". Sem nenhum dos dois, a placa usa chaves próprias, e não se julga.
func FromDB(names []string) string {
	old := false
	for _, n := range names {
		switch n = strings.ToLower(n); {
		case n == "microsoft uefi ca 2023":
			return New
		case n == "microsoft corporation uefi ca 2011":
			old = true
		}
	}
	if old {
		return Old
	}
	return ""
}
