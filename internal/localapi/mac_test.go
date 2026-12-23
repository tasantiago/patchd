package localapi

import (
	"context"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/protocol"
)

// guardiao faz as vezes de quem cuida da atualização no agente do Mac.
type guardiao struct {
	mac      *protocol.MyMac
	hora     bool
	contas   []string
	lembrou  int
	depois   []time.Time
	naoAdiar bool
}

func (g *guardiao) Mine(_ context.Context, account string) *protocol.MyMac {
	g.contas = append(g.contas, account)
	if g.mac == nil {
		return nil
	}
	m := *g.mac
	return &m
}

func (g *guardiao) Remind(_ context.Context, account string) bool {
	g.contas = append(g.contas, account)
	g.lembrou++
	return g.hora
}

func (g *guardiao) Later(at time.Time) bool {
	g.depois = append(g.depois, at)
	return !g.naoAdiar
}

func TestServeAtualizacaoDoMac(t *testing.T) {
	id := Identity{Account: `EXEMPLO\ana.souza`}
	g := &guardiao{mac: &protocol.MyMac{Update: protocol.MacUpdate{Title: "macOS Tahoe 26.7.5", Phase: protocol.MacPerson}}, hora: true}
	s := &Server{Backend: &backend{}, MyMac: g}
	pede := func(r Request) Response {
		r.Op = OpMacUpdate
		return s.Serve(t.Context(), id, r)
	}
	// Ler não conta como lembrete, e a conta é a de quem chamou.
	if r := pede(Request{}); !r.OK || r.MyMac == nil || r.MyMac.Remind || g.lembrou != 0 || g.contas[0] != id.Account {
		t.Errorf("ler: %+v %+v", r, g)
	}
	if r := pede(Request{Action: MacRemind}); !r.OK || !r.MyMac.Remind || g.lembrou != 1 {
		t.Errorf("lembrete: %+v", r)
	}
	at := time.Now().Add(time.Hour)
	if r := pede(Request{Action: MacLater, At: &at}); !r.OK || len(g.depois) != 1 || !g.depois[0].Equal(at) {
		t.Errorf("depois: %+v %v", r, g.depois)
	}
	if r := pede(Request{Action: MacLater}); r.OK || r.Code != CodeInvalid || len(g.depois) != 1 {
		t.Errorf("depois, sem a hora: %+v", r)
	}
	g.naoAdiar = true
	if r := pede(Request{Action: MacLater, At: &at}); r.OK || r.Code != CodeInvalid {
		t.Errorf("a hora não serve: %+v", r)
	}
	// Sem encomenda: a resposta é boa, e vazia; ninguém é lembrado do que não existe.
	g.mac, g.lembrou = nil, 0
	if r := pede(Request{Action: MacRemind}); !r.OK || r.MyMac != nil || g.lembrou != 0 {
		t.Errorf("sem encomenda: %+v %d", r, g.lembrou)
	}
	s.MyMac = nil
	if r := pede(Request{}); r.OK || r.Code != CodeOff {
		t.Errorf("fora do Mac: %+v", r)
	}
	// O ícone de todos os Macs pergunta: quem pergunta demais espera.
	s.MyMac = g
	ok := 0
	for range 3 * QueryLimit {
		if pede(Request{}).OK {
			ok++
		}
	}
	if ok > 2*QueryLimit {
		t.Errorf("sem limite: %d", ok)
	}
}
