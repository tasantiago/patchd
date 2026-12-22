package localapi

import (
	"context"
	"errors"
	"net/http"

	"github.com/tasantiago/patchd/internal/agent"
	"github.com/tasantiago/patchd/internal/protocol"
)

// help manda o pedido de ajuda (OpHelp) ou o encerra (OpHelpClose), com a conta do token de
// quem chamou.
func (s *Server) help(ctx context.Context, id Identity, u protocol.SelfServiceUser, req Request) Response {
	backend, ok := s.Backend.(HelpBackend)
	if !ok {
		return fail(CodeOff, "Pedidos de ajuda indisponíveis neste agente.")
	}
	h := protocol.SelfServiceHelp{SelfServiceUser: u, Category: req.Name, Text: req.Detail, Contact: req.Contact}
	h.Clean()
	if req.Op == OpHelp {
		if err := h.Check(); err != nil {
			return fail(CodeInvalid, err.Error())
		}
	} else if req.ID <= 0 {
		return fail(CodeInvalid, "pedido inválido")
	}
	if wait, ok := s.allow("h:"+id.Account, RequestLimit, RequestWindow); !ok {
		s.Logger.Warn("autoatendimento: limite de pedidos de ajuda", "account", id.Account)
		return limited(wait)
	}
	var res protocol.SelfServiceResponse
	var err error
	if req.Op == OpHelp {
		res, err = backend.SelfServiceHelp(ctx, h)
	} else {
		res, err = backend.SelfServiceHelpClose(ctx, protocol.SelfServiceHelpClose{SelfServiceUser: u, ID: req.ID})
	}
	var re *agent.RejectedError
	switch {
	case errors.As(err, &re) && re.Status == http.StatusNotFound:
		return fail(CodeServer, "o servidor ainda não recebe pedidos de ajuda; avise o suporte")
	case errors.As(err, &re) && re.Code == "invalid_help":
		return fail(CodeInvalid, re.Message)
	case err != nil:
		return s.backendError("pedido de ajuda", err)
	}
	s.Logger.Info("autoatendimento: pedido de ajuda", "account", id.Account, "op", req.Op, "status", res.Status, "pedido", res.HelpID)
	if res.Status == protocol.SelfServiceHelpOpened && s.OnCreated != nil {
		s.OnCreated() // o diagnóstico pedido junto vem no check-in de agora
	}
	return Response{OK: true, Account: id.Account, Result: &res}
}
