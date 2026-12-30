package localapi

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"github.com/tasantiago/patchd/internal/agent"
	"github.com/tasantiago/patchd/internal/protocol"
)

// TalkBackend é o caminho da conversa com o técnico (docs/conversa.md; os agentes de teste podem não ter).
type TalkBackend interface {
	TalkCall() *protocol.TalkCall
	Talk(ctx context.Context, q protocol.TalkRequest) (protocol.TalkView, error)
}

// AskBackend é o agente que diz se há uma pergunta na tela agora.
type AskBackend interface{ TalkAsk() *protocol.TalkAsk }

// Limites da conversa, por conta: a Central pergunta de poucos em poucos segundos, e isso não gasta as consultas da pessoa.
const (
	talkCallLimit = 900
	talkLimit     = 600
)

func (s *Server) talk(ctx context.Context, id Identity, req Request) Response {
	key, limit := "talk-call:", talkCallLimit
	if req.Op == OpTalk {
		key, limit = "talk:", talkLimit
	}
	if wait, ok := s.allow(key+id.Account, limit, QueryWindow); !ok {
		return limited(wait)
	}
	backend, ok := s.Backend.(TalkBackend)
	if !ok {
		return fail(CodeOff, "Este agente não tem a conversa com a TI.")
	}
	call := backend.TalkCall()
	if call != nil && call.Account != "" && !strings.EqualFold(call.Account, id.Account) {
		call = nil
	}
	if req.Op == OpTalkCall {
		var ask *protocol.TalkAsk
		if b, ok := s.Backend.(AskBackend); ok {
			ask = b.TalkAsk()
		}
		if (call != nil || ask != nil) && s.AtScreen != nil && !s.AtScreen(ctx, id.Account) {
			call, ask = nil, nil // a sessão desconectada não recebe: quem está na tela é outra pessoa
		}
		return Response{OK: true, Account: id.Account, TalkCall: call, TalkAsk: ask}
	}
	if call == nil || call.ID != req.ID {
		return fail(CodeNoTalk, "A conversa já acabou.")
	}
	q := protocol.TalkRequest{ID: req.ID, Account: id.Account, DisplayName: s.displayName(id.Account), Action: req.Action, Text: protocol.CleanText(req.Detail)}
	if protocol.CheckSuggestionText(q.DisplayName, 1, 256, false) != nil { // o nome é só enfeite: sem ele, vai a conta
		q.DisplayName = ""
	}
	if err := q.Check(); err != nil {
		return fail(CodeInvalid, err.Error())
	}
	v, err := backend.Talk(ctx, q)
	var re *agent.RejectedError
	switch {
	case errors.As(err, &re) && re.Status == http.StatusNotFound:
		return fail(CodeNoTalk, "A conversa já acabou.")
	case errors.As(err, &re) && re.Status == http.StatusConflict:
		return fail(CodeLimit, re.Message)
	case err != nil:
		return s.backendError("conversa", err)
	}
	return Response{OK: true, Account: id.Account, Talk: &v}
}
