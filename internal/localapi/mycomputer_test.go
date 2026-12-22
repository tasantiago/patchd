package localapi

import (
	"context"
	"testing"

	"github.com/tasantiago/patchd/internal/protocol"
)

// Responde à conta do token, não à que o app diria; o agente sem a leitura diz que não há.
func TestServeMeuComputador(t *testing.T) {
	ctx, id := context.Background(), Identity{Account: `EXEMPLO\ana`, SID: "S-1-5-21-1-2-3-1001"}
	s, _, _ := servidor(&backend{})
	if r := s.Serve(ctx, id, Request{Op: OpMyComputer}); r.OK || r.Code != CodeOff {
		t.Errorf("%+v", r)
	}
	quem := ""
	s.MyComputer = func(_ context.Context, account string) protocol.MyComputer {
		quem = account
		return protocol.MyComputer{Items: []protocol.MyItem{{ID: "senha"}}}
	}
	if r := s.Serve(ctx, id, Request{Op: OpMyComputer, Name: `EXEMPLO\bia`}); !r.OK || quem != id.Account || len(r.MyComputer.Items) != 1 {
		t.Errorf("%+v, para %s", r, quem)
	}
}
