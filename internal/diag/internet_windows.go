package diag

import (
	"context"
	"syscall"
	"time"
	"unsafe"

	ole "github.com/go-ole/go-ole"
	"github.com/go-ole/go-ole/oleutil"
	"golang.org/x/sys/windows"

	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/wincom"
)

// O Windows confere sozinho se a rede leva à internet, a cada mudança dela (é o ícone da rede, no canto da tela). Aqui só
// se pergunta o que ele achou: nada é enviado para fora.
const (
	networkList   = "{DCB00C01-570F-4A9B-8D69-199FDBA5723B}" // NetworkListManager
	connectedOnly = 1                                        // NLM_ENUM_NETWORK_CONNECTED
	webHijack     = 1                                        // NLM_INTERNET_CONNECTIVITY_WEBHIJACK
	internetLimit = 5 * time.Second
)

var propertyBag = ole.NewGUID("{55272A00-42CB-11CE-8135-00AA004BB851}") // IPropertyBag

func winInternet(ctx context.Context) string {
	ctx, cancel := context.WithTimeout(ctx, internetLimit)
	defer cancel()
	out := make(chan string, 1) // no fim do prazo, a chamada termina sozinha
	err := wincom.Do(ctx, func() error {
		m, err := wincom.CreateDispatch(networkList)
		if err != nil {
			return err
		}
		defer m.Release()
		on, err := wincom.GetBool(m, "IsConnectedToInternet")
		if err != nil {
			return err
		}
		switch {
		case portalAhead(m):
			out <- protocol.DiagInternetPortal
		case on:
			out <- protocol.DiagInternetOK
		default:
			out <- protocol.DiagInternetNone
		}
		return nil
	})
	if err != nil {
		return ""
	}
	return <-out
}

// portalAhead: uma das redes em uso desvia as páginas para a dela.
func portalAhead(m *ole.IDispatch) (found bool) {
	nets, err := wincom.CallObject(m, "GetNetworks", connectedOnly)
	if err != nil {
		return false
	}
	defer nets.Release()
	_ = oleutil.ForEach(nets, func(v *ole.VARIANT) error {
		defer func() { _ = v.Clear() }()
		if n := v.ToIDispatch(); n != nil {
			found = found || property(n, "NA_InternetConnectivityV4")&webHijack != 0 || property(n, "NA_InternetConnectivityV6")&webHijack != 0
		}
		return nil
	})
	return found
}

// property lê um número que a rede só conta pelo IPropertyBag, que não tem os métodos pelo nome: o Read é o quarto.
func property(n *ole.IDispatch, name string) int64 {
	bag, err := n.QueryInterface(propertyBag)
	if err != nil {
		return 0
	}
	defer bag.Release()
	what, err := windows.UTF16PtrFromString(name)
	if err != nil {
		return 0
	}
	methods := (*[5]uintptr)(unsafe.Pointer(bag.RawVTable)) // #nosec G103 -- a tabela de métodos do objeto
	var v ole.VARIANT
	_ = ole.VariantInit(&v)
	if hr, _, _ := syscall.SyscallN(methods[3], uintptr(unsafe.Pointer(bag)), uintptr(unsafe.Pointer(what)), uintptr(unsafe.Pointer(&v)), 0); hr != 0 { // #nosec G103 -- a API pede os endereços
		return 0
	}
	defer func() { _ = v.Clear() }()
	return v.Val
}
