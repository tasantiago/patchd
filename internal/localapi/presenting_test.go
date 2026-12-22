package localapi

import (
	"context"
	"testing"
)

// O aviso de apresentação só acende a espera do agente, e tem um limite próprio: não gasta o das
// consultas da pessoa.
func TestServeApresentacao(t *testing.T) {
	ctx, id := context.Background(), Identity{Account: `EXEMPLO\ana`, SID: "S-1-5-21-1-2-3-1001"}
	s, _, _ := servidor(&backend{})
	if r := s.Serve(ctx, id, Request{Op: OpPresenting}); r.OK || r.Code != CodeOff {
		t.Errorf("agente que não espera: %+v", r)
	}
	n := 0
	s.Presenting = func() { n++ }
	for range 3 * QueryLimit {
		s.Serve(ctx, id, Request{Op: OpPresenting})
	}
	if n == 0 || n > 2*QueryLimit {
		t.Errorf("limite: %d", n)
	}
	if r := s.Serve(ctx, id, Request{Op: OpWhoami}); !r.OK {
		t.Errorf("as outras consultas seguem: %+v", r)
	}
}
