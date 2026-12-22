package localapi

import (
	"context"
	"errors"
	"net/http"

	"github.com/tasantiago/patchd/internal/agent"
	"github.com/tasantiago/patchd/internal/protocol"
)

// help manda o pedido de ajuda (OpHelp), a resposta de quem pediu (OpHelpReply) ou o encerramento
// (OpHelpClose; com Name, o que achou do atendimento), ou pede uma correção liberada (OpHelpFix), com a conta do token de quem chamou.
func (s *Server) help(ctx context.Context, id Identity, u protocol.SelfServiceUser, req Request) Response {
	backend, ok := s.Backend.(HelpBackend)
	if !ok {
		return fail(CodeOff, "Pedidos de ajuda indisponíveis neste agente.")
	}
	h := protocol.SelfServiceHelp{SelfServiceUser: u, Category: req.Name, Text: req.Detail, Contact: req.Contact}
	h.Clean()
	reply := protocol.SelfServiceHelpReply{SelfServiceUser: u, ID: req.ID, Text: req.Detail}
	reply.Clean()
	fix := protocol.SelfServiceHelpFix{SelfServiceUser: u, Fix: req.Name}
	photo := protocol.SelfServiceHelpPhoto{SelfServiceUser: u, ID: req.ID, JPEG: req.JPEG}
	switch req.Op {
	case OpHelpPhoto:
		if err := photo.Check(); err != nil {
			return fail(CodeInvalid, err.Error())
		}
	case OpHelpFix:
		if err := fix.Check(); err != nil {
			return fail(CodeInvalid, err.Error())
		}
	case OpHelp:
		if err := h.Check(); err != nil {
			return fail(CodeInvalid, err.Error())
		}
	case OpHelpReply:
		if err := reply.Check(); err != nil {
			return fail(CodeInvalid, err.Error())
		}
	default:
		if req.ID <= 0 || req.Name != "" && req.Name != protocol.HelpGood && req.Name != protocol.HelpBad {
			return fail(CodeInvalid, "pedido inválido")
		}
	}
	if wait, ok := s.allow("h:"+id.Account, RequestLimit, RequestWindow); !ok {
		s.Logger.Warn("autoatendimento: limite de pedidos de ajuda", "account", id.Account)
		return limited(wait)
	}
	var res protocol.SelfServiceResponse
	var err error
	switch req.Op {
	case OpHelp:
		res, err = backend.SelfServiceHelp(ctx, h)
	case OpHelpReply:
		res, err = backend.SelfServiceHelpReply(ctx, reply)
	case OpHelpPhoto:
		res, err = backend.SelfServiceHelpPhoto(ctx, photo)
	case OpHelpFix:
		res, err = backend.SelfServiceHelpFix(ctx, fix)
	default:
		res, err = backend.SelfServiceHelpClose(ctx, protocol.SelfServiceHelpClose{SelfServiceUser: u, ID: req.ID, Rating: req.Name, Text: protocol.CleanText(req.Detail)})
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
	if (res.Status == protocol.SelfServiceHelpOpened || res.Status == protocol.SelfServiceFixAsked) && s.OnCreated != nil {
		s.OnCreated() // o diagnóstico pedido junto, ou a correção, vem no check-in de agora
	}
	return Response{OK: true, Account: id.Account, Result: &res}
}
