package localapi

import (
	"cmp"
	"context"
	"errors"
	"net/http"
	"runtime"
	"slices"
	"time"

	"github.com/tasantiago/patchd/internal/agent"
	"github.com/tasantiago/patchd/internal/protocol"
)

// printers lê as impressoras. Só passa adiante o que este sistema usa: no Windows, a Central manda conectar no caminho que vier daqui.
func (s *Server) printers(ctx context.Context, id Identity, u protocol.SelfServiceUser) Response {
	backend, ok := s.Backend.(PrintersBackend)
	if !ok {
		return fail(CodeOff, "Impressoras indisponíveis neste agente.")
	}
	if wait, ok := s.allow("i:"+id.Account, QueryLimit, QueryWindow); !ok {
		return limited(wait)
	}
	l, err := backend.SelfServicePrinters(ctx, u)
	var re *agent.RejectedError
	if errors.As(err, &re) && re.Status == http.StatusNotFound {
		return fail(CodeOff, "O servidor ainda não tem impressoras.")
	}
	if err != nil {
		return s.backendError("impressoras", err)
	}
	out := Response{OK: true, Account: id.Account}
	for _, p := range l.Printers {
		if p.ID > 0 && protocol.PrinterFits(cmp.Or(s.OS, runtime.GOOS), p.Path) {
			out.Printers = append(out.Printers, p)
		}
	}
	return out
}

// printerAddTime: a impressora desligada só se percebe pelo silêncio. Cabe no backendTimeout, com a leitura da lista.
const printerAddTime = 45 * time.Second

// printerAdd põe uma impressora no computador, porque no Linux isso pede administrador. A pessoa só diz qual: o endereço sai da lista da TI, lida
// de novo.
func (s *Server) printerAdd(ctx context.Context, id Identity, u protocol.SelfServiceUser, printer int64) Response {
	if s.AddPrinter == nil {
		return fail(CodeOff, "neste computador, quem adiciona impressora é a TI")
	}
	if wait, ok := s.allow("ia:"+id.Account, printerAddLimit, QueryWindow); !ok {
		return limited(wait)
	}
	list := s.printers(ctx, id, u)
	if !list.OK {
		return list
	}
	i := slices.IndexFunc(list.Printers, func(p protocol.SelfServicePrinter) bool { return p.ID == printer })
	if i < 0 {
		return fail(CodeInvalid, "esta impressora não está mais na lista")
	}
	p := list.Printers[i]
	ctx, cancel := context.WithTimeout(ctx, printerAddTime)
	defer cancel()
	if err := s.AddPrinter(ctx, p); err != nil {
		s.Logger.Warn("impressora não adicionada", "account", id.Account, "impressora", p.Name, "endereco", p.Path, "error", err)
		return fail(CodePrinter, err.Error())
	}
	s.Logger.Info("impressora adicionada", "account", id.Account, "impressora", p.Name, "endereco", p.Path)
	return Response{OK: true, Account: id.Account}
}

const printerAddLimit = 20
