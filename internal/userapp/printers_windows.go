package userapp

import (
	"errors"
	"fmt"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

// As impressoras pelo spooler do Windows (winspool.drv), na conta de quem abriu a Central.

var (
	winspool               = windows.NewLazySystemDLL("winspool.drv")
	procAddPrinterConn2    = winspool.NewProc("AddPrinterConnection2W")
	procEnumPrinters       = winspool.NewProc("EnumPrintersW")
	procGetDefaultPrinter  = winspool.NewProc("GetDefaultPrinterW")
	procSetDefaultPrinter  = winspool.NewProc("SetDefaultPrinterW")
	errPointAndPrintPolicy = syscall.Errno(0x11b) // a conexão que o servidor recusa sem a autenticação nova
)

const (
	printerEnumLocal       = 2
	printerEnumConnections = 4
	printerConnNoUI        = 0x40
)

type printerConnInfo1 struct {
	Flags  uint32
	Driver *uint16
}

type printerInfo4 struct {
	Name, Server *uint16
	Attributes   uint32
}

type winPrinters struct{}

// SystemPrinters: as impressoras do Windows.
func SystemPrinters() Printers { return winPrinters{} }

// PrintersByAgent: no Windows, a própria Central adiciona, na conta da pessoa.
const PrintersByAgent = false

// Add conecta sem abrir janela: se o driver precisar de administrador, volta o erro em vez de uma
// pergunta que a pessoa não pode responder.
func (winPrinters) Add(path string) error {
	p, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return ErrPrinterServer
	}
	info := printerConnInfo1{Flags: printerConnNoUI}
	r, _, e := procAddPrinterConn2.Call(0, uintptr(unsafe.Pointer(p)), 1, uintptr(unsafe.Pointer(&info)))
	if r != 0 || errors.Is(e, windows.ERROR_PRINTER_ALREADY_EXISTS) {
		return nil
	}
	return printerError(e)
}

func printerError(e error) error {
	var no syscall.Errno
	if !errors.As(e, &no) {
		return e
	}
	switch no {
	case windows.ERROR_PRINTER_DRIVER_DOWNLOAD_NEEDED, windows.ERROR_PRINTER_DRIVER_BLOCKED, windows.ERROR_PRINTER_DRIVER_WARNED,
		windows.ERROR_UNKNOWN_PRINTER_DRIVER, windows.ERROR_ELEVATION_REQUIRED, errPointAndPrintPolicy:
		return ErrPrinterDriver
	case windows.ERROR_ACCESS_DENIED, windows.ERROR_LOGON_FAILURE:
		return ErrPrinterAccess
	case windows.ERROR_INVALID_PRINTER_NAME, windows.ERROR_PRINTER_NOT_FOUND, windows.ERROR_BAD_NETPATH, windows.ERROR_BAD_NET_NAME, windows.RPC_S_SERVER_UNAVAILABLE:
		return ErrPrinterServer
	}
	return fmt.Errorf("o Windows respondeu “%v” (erro %d)", no, uint32(no))
}

func (winPrinters) SetDefault(path string) error {
	p, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return ErrPrinterServer
	}
	if r, _, e := procSetDefaultPrinter.Call(uintptr(unsafe.Pointer(p))); r == 0 {
		return printerError(e)
	}
	return nil
}

func (winPrinters) Installed() ([]string, string, error) {
	standard := ""
	buf, n := make([]uint16, 512), uint32(512)
	if r, _, _ := procGetDefaultPrinter.Call(uintptr(unsafe.Pointer(&buf[0])), uintptr(unsafe.Pointer(&n))); r != 0 {
		standard = windows.UTF16ToString(buf)
	}
	const flags, level = printerEnumLocal | printerEnumConnections, 4
	var need, count uint32
	r, _, e := procEnumPrinters.Call(flags, 0, level, 0, 0, uintptr(unsafe.Pointer(&need)), uintptr(unsafe.Pointer(&count)))
	if need == 0 { // nenhuma, ou o spooler parado
		if r != 0 {
			return nil, standard, nil
		}
		return nil, standard, e
	}
	for range 3 { // uma impressora nova entre as duas chamadas pede mais espaço
		size := unsafe.Sizeof(printerInfo4{})
		mem := make([]printerInfo4, uintptr(need)/size+1) // alinhado como a estrutura; os nomes vêm no fim dele
		r, _, e = procEnumPrinters.Call(flags, 0, level, uintptr(unsafe.Pointer(&mem[0])), uintptr(len(mem))*size, uintptr(unsafe.Pointer(&need)), uintptr(unsafe.Pointer(&count)))
		if r == 0 {
			if errors.Is(e, windows.ERROR_INSUFFICIENT_BUFFER) {
				continue
			}
			return nil, standard, e
		}
		names := make([]string, 0, count)
		for _, p := range mem[:min(int(count), len(mem))] {
			names = append(names, windows.UTF16PtrToString(p.Name))
		}
		return names, standard, nil
	}
	return nil, standard, e
}
