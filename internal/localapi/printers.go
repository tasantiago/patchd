package localapi

import (
	"context"
	"errors"
	"net/http"

	"github.com/tasantiago/patchd/internal/agent"
	"github.com/tasantiago/patchd/internal/protocol"
)

// printers lê as impressoras. Só passa adiante o que é \\servidor\fila: a Central manda o Windows
// conectar no caminho que vier daqui.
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
		if p.ID > 0 && protocol.ValidPrinterPath(p.Path) {
			out.Printers = append(out.Printers, p)
		}
	}
	return out
}
