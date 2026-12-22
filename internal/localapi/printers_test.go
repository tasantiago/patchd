package localapi

import (
	"context"
	"testing"

	"github.com/tasantiago/patchd/internal/agent"
	"github.com/tasantiago/patchd/internal/protocol"
)

type backendImpressoras struct {
	*backend
	err error
}

func (b *backendImpressoras) SelfServicePrinters(context.Context, protocol.SelfServiceUser) (protocol.SelfServicePrinters, error) {
	return protocol.SelfServicePrinters{Printers: []protocol.SelfServicePrinter{{ID: 1, Path: `\\srv\a`}, {ID: 2, Path: `\\.\pipe\x`}, {Path: `\\srv\b`}}}, b.err
}

func TestServeImpressoras(t *testing.T) {
	ctx, id := context.Background(), Identity{Account: `EXEMPLO\ana`, SID: "S-1-5-21-1-2-3-1001"}
	s, _, _ := servidor(&backend{})
	if r := s.Serve(ctx, id, Request{Op: OpPrinters}); r.Code != CodeOff {
		t.Errorf("%+v", r)
	}
	b := &backendImpressoras{backend: &backend{}}
	s, _, _ = servidor(b)
	if r := s.Serve(ctx, id, Request{Op: OpPrinters}); !r.OK || len(r.Printers) != 1 || r.Printers[0].ID != 1 {
		t.Errorf("só passa o que é fila de servidor: %+v", r)
	}
	b.err = &agent.RejectedError{Status: 404}
	if r := s.Serve(ctx, id, Request{Op: OpPrinters}); r.Code != CodeOff {
		t.Errorf("servidor anterior: %+v", r)
	}
}
