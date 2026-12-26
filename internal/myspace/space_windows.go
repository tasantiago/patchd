package myspace

import (
	"fmt"
	"io/fs"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	shell32          = windows.NewLazySystemDLL("shell32.dll")
	procQueryRecycle = shell32.NewProc("SHQueryRecycleBinW")
	procEmptyRecycle = shell32.NewProc("SHEmptyRecycleBinW")
)

func diskSpace(dir string) (free, total uint64, err error) {
	p, err := windows.UTF16PtrFromString(dir)
	if err != nil {
		return 0, 0, err
	}
	var all uint64
	err = windows.GetDiskFreeSpaceEx(p, &free, &total, &all)
	return free, total, err
}

// recycleInfo é o SHQUERYRBINFO. No Windows de 32 bits, a estrutura do sistema é compactada: por isso o
// tamanho vai em bytes, lido campo a campo.
const (
	recycleSize64 = 24
	recycleSize32 = 20
)

// trashSize: a Lixeira da pessoa, em todos os discos.
func trashSize() (int64, error) {
	var buf [recycleSize64]byte
	size, at := uint32(recycleSize64), 8
	if unsafe.Sizeof(uintptr(0)) == 4 {
		size, at = recycleSize32, 4
	}
	*(*uint32)(unsafe.Pointer(&buf[0])) = size
	if r, _, _ := procQueryRecycle.Call(0, uintptr(unsafe.Pointer(&buf[0]))); r != 0 {
		return 0, fmt.Errorf("a Lixeira não respondeu (0x%x)", uint32(r)) // #nosec G115 -- HRESULT de 32 bits
	}
	var n int64
	for i := range 8 {
		n |= int64(buf[at+i]) << (8 * i)
	}
	return n, nil
}

const (
	noConfirmation = 1
	noProgress     = 2
	noSound        = 4
	alreadyEmpty   = 0x8000FFFF // E_UNEXPECTED: a Lixeira já estava vazia
)

func emptyTrash() error {
	r, _, _ := procEmptyRecycle.Call(0, 0, noConfirmation|noProgress|noSound)
	if hr := uint32(r); hr != 0 && hr != alreadyEmpty { // #nosec G115 -- HRESULT de 32 bits
		return fmt.Errorf("a Lixeira não esvaziou (0x%x)", hr)
	}
	return nil
}

// RemoteOnly: o arquivo do OneDrive que só baixa ao abrir.
func RemoteOnly(i fs.FileInfo) bool {
	const offline, recallOpen, recallData = 0x1000, 0x40000, 0x400000
	d, ok := i.Sys().(*syscall.Win32FileAttributeData)
	return ok && d.FileAttributes&(offline|recallOpen|recallData) != 0
}
