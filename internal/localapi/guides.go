package localapi

import (
	"context"
	"errors"
	"net/http"

	"github.com/tasantiago/patchd/internal/agent"
	"github.com/tasantiago/patchd/internal/protocol"
)

// guides lê os guias "Como fazer" (OpGuides) ou manda o voto da pessoa (OpGuideVote).
func (s *Server) guides(ctx context.Context, id Identity, u protocol.SelfServiceUser, req Request) Response {
	backend, ok := s.Backend.(GuidesBackend)
	if !ok {
		return fail(CodeOff, "Guias indisponíveis neste agente.")
	}
	if wait, ok := s.allow("g:"+id.Account, QueryLimit, QueryWindow); !ok {
		return limited(wait)
	}
	out := Response{OK: true, Account: id.Account}
	var err error
	if req.Op == OpGuides {
		var l protocol.SelfServiceGuides
		l, err = backend.SelfServiceGuides(ctx, u)
		out.Guides = l.Guides
	} else {
		v := protocol.SelfServiceGuideVote{SelfServiceUser: u, ID: req.ID, Helped: req.Action == "sim"}
		if req.Action != "sim" && req.Action != "nao" || v.Check() != nil {
			return fail(CodeInvalid, "guia inválido")
		}
		var res protocol.SelfServiceResponse
		res, err = backend.SelfServiceGuideVote(ctx, v)
		out.Result = &res
	}
	var re *agent.RejectedError
	if errors.As(err, &re) && re.Status == http.StatusNotFound {
		return fail(CodeOff, "O servidor ainda não tem guias.")
	}
	if err != nil {
		return s.backendError("guias", err)
	}
	return out
}
