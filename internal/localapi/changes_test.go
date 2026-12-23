package localapi

import (
	"context"
	"testing"

	"github.com/tasantiago/patchd/internal/agent"
	"github.com/tasantiago/patchd/internal/protocol"
)

type backendMudancas struct {
	*backend
	conta string
	err   error
}

func (b *backendMudancas) SelfServiceChanges(_ context.Context, u protocol.SelfServiceUser) (protocol.SelfServiceChanges, error) {
	b.conta = u.Account
	return protocol.SelfServiceChanges{Changes: []protocol.SelfServiceChange{{Title: "x"}}}, b.err
}

func TestServeMudancas(t *testing.T) {
	ctx, id := context.Background(), Identity{Account: `EXEMPLO\ana`, SID: "S-1-5-21-1-2-3-1001"}
	s, _, _ := servidor(&backend{})
	if r := s.Serve(ctx, id, Request{Op: OpChanges}); r.Code != CodeOff {
		t.Errorf("agente sem isto: %+v", r)
	}
	b := &backendMudancas{backend: &backend{}}
	s, _, _ = servidor(b)
	if r := s.Serve(ctx, id, Request{Op: OpChanges, Name: `EXEMPLO\bia`}); !r.OK || len(r.Changes.Changes) != 1 || b.conta != id.Account {
		t.Errorf("a conta é a de quem chamou: %+v %q", r, b.conta)
	}
	b.err = &agent.RejectedError{Status: 404}
	if r := s.Serve(ctx, id, Request{Op: OpChanges}); r.Code != CodeOff {
		t.Errorf("servidor anterior, ou desligado: %+v", r)
	}
	b.err = nil
	for range QueryLimit {
		_ = s.Serve(ctx, id, Request{Op: OpChanges})
	}
	if r := s.Serve(ctx, id, Request{Op: OpChanges}); r.Code != CodeLimit {
		t.Errorf("sem limite: %+v", r)
	}
}
