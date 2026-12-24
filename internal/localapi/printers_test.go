package localapi

import (
	"context"
	"errors"
	"testing"

	"github.com/tasantiago/patchd/internal/agent"
	"github.com/tasantiago/patchd/internal/protocol"
)

type backendImpressoras struct {
	*backend
	err error
}

func (b *backendImpressoras) SelfServicePrinters(context.Context, protocol.SelfServiceUser) (protocol.SelfServicePrinters, error) {
	return protocol.SelfServicePrinters{Printers: []protocol.SelfServicePrinter{{ID: 1, Path: `\\srv\a`}, {ID: 2, Path: `\\.\pipe\x`}, {Path: `\\srv\b`},
		{ID: 7, Name: "Copa", Path: "ipp://192.0.2.10/ipp/print"}, {ID: 8, Path: "ipp://192.0.2.10/ipp/print?x=1"}}}, b.err
}

func TestServeImpressoras(t *testing.T) {
	ctx, id := context.Background(), Identity{Account: `EXEMPLO\ana`, SID: "S-1-5-21-1-2-3-1001"}
	s, _, _ := servidor(&backend{})
	if r := s.Serve(ctx, id, Request{Op: OpPrinters}); r.Code != CodeOff {
		t.Errorf("%+v", r)
	}
	b := &backendImpressoras{backend: &backend{}}
	s, _, _ = servidor(b)
	for sistema, quer := range map[string]int64{"windows": 1, "linux": 7} {
		s.OS = sistema
		if r := s.Serve(ctx, id, Request{Op: OpPrinters}); !r.OK || len(r.Printers) != 1 || r.Printers[0].ID != quer {
			t.Errorf("%s: só passa o que ele usa: %+v", sistema, r)
		}
	}
	if s.OS = "darwin"; len(s.Serve(ctx, id, Request{Op: OpPrinters}).Printers) != 0 {
		t.Error("no Mac, nenhuma")
	}
	b.err = &agent.RejectedError{Status: 404}
	if r := s.Serve(ctx, id, Request{Op: OpPrinters}); r.Code != CodeOff {
		t.Errorf("servidor anterior: %+v", r)
	}
}

// No Linux, quem põe a impressora é o agente. A pessoa só diz o número: o endereço sai da lista da TI.
func TestServeAdicionarImpressora(t *testing.T) {
	ctx, id := context.Background(), Identity{Account: `EXEMPLO\ana`, SID: "S-1-5-21-1-2-3-1001"}
	b := &backendImpressoras{backend: &backend{}}
	s, _, _ := servidor(b)
	s.OS = "linux"
	if r := s.Serve(ctx, id, Request{Op: OpPrinterAdd, ID: 7}); r.Code != CodeOff {
		t.Errorf("sem quem adicione: %+v", r)
	}
	var veio []string
	var falha error
	s.AddPrinter = func(_ context.Context, p protocol.SelfServicePrinter) error {
		veio = append(veio, p.Name+" "+p.Path)
		return falha
	}
	if r := s.Serve(ctx, id, Request{Op: OpPrinterAdd, ID: 7}); !r.OK || len(veio) != 1 || veio[0] != "Copa ipp://192.0.2.10/ipp/print" {
		t.Errorf("%+v %q", r, veio)
	}
	for _, fora := range []int64{0, 1, 2, 8, 99, -7} { // a do Windows, as inválidas e a que não existe
		if r := s.Serve(ctx, id, Request{Op: OpPrinterAdd, ID: fora}); r.Code != CodeInvalid || len(veio) != 1 {
			t.Errorf("%d: %+v", fora, r)
		}
	}
	falha = errors.New("a impressora não respondeu")
	if r := s.Serve(ctx, id, Request{Op: OpPrinterAdd, ID: 7}); r.Code != CodePrinter || r.Error != falha.Error() {
		t.Errorf("%+v", r)
	}
	b.err = &agent.TransientError{Code: "x"}
	if r := s.Serve(ctx, id, Request{Op: OpPrinterAdd, ID: 7}); r.OK || r.Code == CodePrinter || len(veio) != 2 {
		t.Errorf("sem o servidor: %+v", r)
	}
	for range printerAddLimit {
		s.Serve(ctx, id, Request{Op: OpPrinterAdd, ID: 7})
	}
	if r := s.Serve(ctx, id, Request{Op: OpPrinterAdd, ID: 7}); r.Code != CodeLimit {
		t.Errorf("sem limite: %+v", r)
	}
}
