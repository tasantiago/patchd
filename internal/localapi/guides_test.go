package localapi

import (
	"context"
	"testing"

	"github.com/tasantiago/patchd/internal/agent"
	"github.com/tasantiago/patchd/internal/protocol"
)

type backendGuias struct {
	*backend
	voto protocol.SelfServiceGuideVote
	err  error
}

func (b *backendGuias) SelfServiceGuides(context.Context, protocol.SelfServiceUser) (protocol.SelfServiceGuides, error) {
	return protocol.SelfServiceGuides{Guides: []protocol.SelfServiceGuide{{ID: 1, Title: "a"}}}, b.err
}

func (b *backendGuias) SelfServiceGuideVote(_ context.Context, v protocol.SelfServiceGuideVote) (protocol.SelfServiceResponse, error) {
	b.voto = v
	return protocol.SelfServiceResponse{Status: protocol.SelfServiceGuideVoted}, b.err
}

func TestServeGuias(t *testing.T) {
	ctx, id := context.Background(), Identity{Account: `EXEMPLO\ana`, SID: "S-1-5-21-1-2-3-1001"}
	s, _, _ := servidor(&backend{})
	if r := s.Serve(ctx, id, Request{Op: OpGuides}); r.Code != CodeOff {
		t.Errorf("%+v", r)
	}
	b := &backendGuias{backend: &backend{}}
	s, _, _ = servidor(b)
	if r := s.Serve(ctx, id, Request{Op: OpGuides}); !r.OK || len(r.Guides) != 1 {
		t.Errorf("%+v", r)
	}
	if r := s.Serve(ctx, id, Request{Op: OpGuideVote, ID: 1, Action: "sim"}); !r.OK || !b.voto.Helped || b.voto.ID != 1 || b.voto.Account != id.Account {
		t.Errorf("%+v %+v", r, b.voto)
	}
	for _, ruim := range []Request{{Op: OpGuideVote, ID: 1}, {Op: OpGuideVote, Action: "nao"}, {Op: OpGuideVote, ID: 1, Action: "talvez"}} {
		if r := s.Serve(ctx, id, ruim); r.Code != CodeInvalid {
			t.Errorf("%+v: %+v", ruim, r)
		}
	}
	b.err = &agent.RejectedError{Status: 404}
	if r := s.Serve(ctx, id, Request{Op: OpGuides}); r.Code != CodeOff {
		t.Errorf("servidor anterior: %+v", r)
	}
}
