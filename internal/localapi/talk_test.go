package localapi

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"github.com/tasantiago/patchd/internal/agent"
	"github.com/tasantiago/patchd/internal/protocol"
)

type comConversa struct {
	backend
	chamada *protocol.TalkCall
	pedido  protocol.TalkRequest
	erro    error
	pede    *protocol.TalkAsk
}

func (b *comConversa) TalkAsk() *protocol.TalkAsk { return b.pede }

func (b *comConversa) TalkCall() *protocol.TalkCall { return b.chamada }
func (b *comConversa) Talk(_ context.Context, q protocol.TalkRequest) (protocol.TalkView, error) {
	b.pedido = q
	return protocol.TalkView{ID: q.ID, By: "tecnico"}, b.erro
}

func TestServeConversa(t *testing.T) {
	ctx, ana, bia := context.Background(), Identity{Account: `EXEMPLO\ana`}, Identity{Account: `EXEMPLO\bia`}
	s, _, _ := servidor(&backend{})
	if r := s.Serve(ctx, ana, Request{Op: OpTalkCall}); r.Code != CodeOff {
		t.Errorf("agente anterior: %+v", r)
	}
	b := &comConversa{}
	s, _, _ = servidor(b)
	s.DisplayName = func(string) string { return "Ana\nSouza" } // fora do formato: vai sem o nome, e a mensagem não se perde
	if r := s.Serve(ctx, ana, Request{Op: OpTalkCall}); !r.OK || r.TalkCall != nil {
		t.Errorf("sem conversa: %+v", r)
	}
	if r := s.Serve(ctx, ana, Request{Op: OpTalk, ID: 7, Action: protocol.TalkRead}); r.Code != CodeNoTalk || b.pedido.ID != 0 {
		t.Errorf("a conversa que o agente não tem não chega ao servidor: %+v", r)
	}
	b.chamada = &protocol.TalkCall{ID: 7, By: "tecnico"}
	if r := s.Serve(ctx, ana, Request{Op: OpTalkCall}); r.TalkCall == nil || r.TalkCall.ID != 7 {
		t.Errorf("a chamada: %+v", r)
	}
	s.AtScreen = func(_ context.Context, conta string) bool { return conta == bia.Account }
	if s.Serve(ctx, ana, Request{Op: OpTalkCall}).TalkCall != nil || s.Serve(ctx, bia, Request{Op: OpTalkCall}).TalkCall == nil {
		t.Error("só quem está na tela recebe")
	}
	b.chamada, b.pede = nil, &protocol.TalkAsk{By: "tecnico", What: "ver a sua tela"}
	if s.Serve(ctx, ana, Request{Op: OpTalkCall}).TalkAsk != nil || s.Serve(ctx, bia, Request{Op: OpTalkCall}).TalkAsk == nil {
		t.Error("a pergunta na tela, só para quem está nela, e sem precisar de conversa")
	}
	b.chamada, b.pede = &protocol.TalkCall{ID: 7, By: "tecnico", Account: `exemplo\ANA`}, nil
	if r := s.Serve(ctx, bia, Request{Op: OpTalkCall}); r.TalkCall != nil {
		t.Error("a chamada de uma conta apareceu para outra")
	}
	if r := s.Serve(ctx, bia, Request{Op: OpTalk, ID: 7, Action: protocol.TalkRead}); r.Code != CodeNoTalk || b.pedido.ID != 0 {
		t.Errorf("outra conta leu: %+v", r)
	}
	r := s.Serve(ctx, ana, Request{Op: OpTalk, ID: 7, Action: protocol.TalkSay, Detail: " oi  \r\n"})
	if !r.OK || r.Talk == nil || b.pedido.Text != "oi" || b.pedido.Account != ana.Account || b.pedido.DisplayName != "" {
		t.Errorf("dizer: %+v %+v", r, b.pedido)
	}
	for _, q := range []Request{{ID: 7, Action: protocol.TalkSay}, {ID: 7, Action: "apagar"}, {ID: 7, Action: protocol.TalkSay, Detail: strings.Repeat("a", protocol.MaxTalkText+1)}} {
		q.Op = OpTalk
		if r := s.Serve(ctx, ana, q); r.Code != CodeInvalid {
			t.Errorf("%+v: %+v", q.Action, r)
		}
	}
	for codigo, erro := range map[string]error{CodeNoTalk: &agent.RejectedError{Status: http.StatusNotFound}, CodeLimit: &agent.RejectedError{Status: http.StatusConflict, Message: "cheia"},
		CodeUnavailable: &agent.TransientError{}} {
		b.erro = erro
		if r := s.Serve(ctx, ana, Request{Op: OpTalk, ID: 7, Action: protocol.TalkRead}); r.Code != codigo {
			t.Errorf("quero %s: %+v", codigo, r)
		}
	}
	for range talkLimit {
		s.Serve(ctx, ana, Request{Op: OpTalk, ID: 7, Action: protocol.TalkRead})
	}
	if r := s.Serve(ctx, ana, Request{Op: OpTalk, ID: 7, Action: protocol.TalkRead}); r.Code != CodeLimit {
		t.Errorf("sem teto: %+v", r)
	}
	if r := s.Serve(ctx, ana, Request{Op: OpCatalog}); !r.OK {
		t.Errorf("a conversa gastou as consultas da pessoa: %+v", r)
	}
}
