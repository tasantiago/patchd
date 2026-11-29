package hoststate

import (
	"context"
	"errors"
	"unsafe"

	"github.com/tasantiago/patchd/internal/protocol"
	"golang.org/x/sys/windows"
)

// windowsRunningServices lista os serviços em execução numa chamada só ao Gerenciador de
// Serviços, pedindo apenas o direito de enumerar. Abrir cada serviço (o svc/mgr pede
// SERVICE_ALL_ACCESS) falha nos serviços com autoproteção, como os dos antivírus (o Trend
// Micro recusa até ao SYSTEM), e a recusa de um derrubava a coleta inteira: o critério do
// antivírus no Shield ficava "sem coleta recente de serviços".
// maxServiceBuffer: o teto da resposta (milhares de serviços cabem em poucas centenas de KB).
const maxServiceBuffer = 16 << 20

func windowsRunningServices(ctx context.Context) (*protocol.RunningServices, error) {
	h, err := windows.OpenSCManager(nil, nil, windows.SC_MANAGER_ENUMERATE_SERVICE)
	if err != nil {
		return nil, err
	}
	defer windows.CloseServiceHandle(h)
	var buf []byte
	var size, needed, returned uint32 // size: o tamanho de buf
	for {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		var p *byte
		if size > 0 {
			p = &buf[0]
		}
		err = windows.EnumServicesStatusEx(h, windows.SC_ENUM_PROCESS_INFO, windows.SERVICE_WIN32, windows.SERVICE_ACTIVE,
			p, size, &needed, &returned, nil, nil)
		if err == nil {
			break
		}
		if !errors.Is(err, windows.ERROR_MORE_DATA) || needed <= size || needed > maxServiceBuffer {
			return nil, err
		}
		size = needed + 4096 // folga: um serviço pode iniciar entre as duas chamadas
		buf = make([]byte, size)
	}
	names := []string{}
	if returned > 0 {
		list := unsafe.Slice((*windows.ENUM_SERVICE_STATUS_PROCESS)(unsafe.Pointer(&buf[0])), int(returned))
		for _, s := range list {
			if s.ServiceStatusProcess.CurrentState == windows.SERVICE_RUNNING {
				names = append(names, windows.UTF16PtrToString(s.ServiceName))
			}
		}
	}
	return serviceSnapshot("windows", names)
}
