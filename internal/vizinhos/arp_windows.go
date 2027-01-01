package vizinhos

import (
	"context"
	"errors"
	"os/exec"
	"path/filepath"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

// readARP: a tabela ARP pela biblioteca do Windows, sem abrir programa. Se ela recusar, o "arp -a" de antes.
func readARP(ctx context.Context) ([]Entry, error) {
	if l, err := ipNetTable(); err == nil {
		return l, nil
	}
	return arpExe(ctx)
}

func ipNetTable() ([]Entry, error) {
	if err := procIPNetTable.Find(); err != nil {
		return nil, err
	}
	size := uint32(32 << 10)
	for range 5 { // a tabela pode crescer entre a pergunta e a leitura
		buf := make([]uint32, size/4+1)
		size = uint32(len(buf) * 4)                                                                         // #nosec G115 -- poucos MB
		r, _, _ := procIPNetTable.Call(uintptr(unsafe.Pointer(&buf[0])), uintptr(unsafe.Pointer(&size)), 0) // #nosec G103 -- GetIpNetTable
		switch err := windows.Errno(r); {
		case r == 0:
			return parseIPNet(unsafe.Slice((*byte)(unsafe.Pointer(&buf[0])), len(buf)*4)), nil // #nosec G103 -- a própria buf
		case err == windows.ERROR_NO_DATA:
			return nil, nil
		case err != windows.ERROR_INSUFFICIENT_BUFFER || size > 16<<20:
			return nil, err
		}
	}
	return nil, errors.New("a tabela ARP não para de crescer")
}

// arpExe: o "arp -a" do próprio Windows. A pasta do sistema vem do Windows
// (GetSystemDirectory), não de variável de ambiente; sem shell, argumento fixo.
func arpExe(ctx context.Context) ([]Entry, error) {
	sys, err := windows.GetSystemDirectory()
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, filepath.Join(sys, "arp.exe"), "-a").Output() // #nosec G204 G702 -- executável do sistema, pasta vinda do Windows, argumento fixo
	if err != nil {
		return nil, err
	}
	return ParseArpA(string(out)), nil
}
