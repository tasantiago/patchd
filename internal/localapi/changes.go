package localapi

import (
	"context"
	"errors"
	"net/http"

	"github.com/tasantiago/patchd/internal/agent"
	"github.com/tasantiago/patchd/internal/protocol"
)

// ChangesBackend é o caminho do "O que mudou neste computador".
type ChangesBackend interface {
	SelfServiceChanges(ctx context.Context, u protocol.SelfServiceUser) (protocol.SelfServiceChanges, error)
}

func (s *Server) changes(ctx context.Context, id Identity, u protocol.SelfServiceUser) Response {
	backend, ok := s.Backend.(ChangesBackend)
	if !ok {
		return fail(CodeOff, "As mudanças não estão disponíveis neste agente.")
	}
	if wait, ok := s.allow("q:"+id.Account, QueryLimit, QueryWindow); !ok {
		return limited(wait)
	}
	l, err := backend.SelfServiceChanges(ctx, u)
	var re *agent.RejectedError
	if errors.As(err, &re) && re.Status == http.StatusNotFound {
		return fail(CodeOff, "O servidor não mostra as mudanças.")
	}
	if err != nil {
		return s.backendError("mudanças", err)
	}
	return Response{OK: true, Account: id.Account, Changes: &l}
}
