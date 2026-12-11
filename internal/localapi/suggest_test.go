package localapi

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/tasantiago/patchd/internal/agent"
	"github.com/tasantiago/patchd/internal/protocol"
)

// backendSugestao: o backend com a sugestão de programa.
type backendSugestao struct {
	*backend
	res   protocol.SelfServiceResponse
	err   error
	vezes int
	quem  protocol.SelfServiceSuggestion
}

func (b *backendSugestao) SelfServiceSuggest(_ context.Context, sug protocol.SelfServiceSuggestion) (protocol.SelfServiceResponse, error) {
	b.vezes++
	b.quem = sug
	return b.res, b.err
}

func TestServeSugestao(t *testing.T) {
	ctx := context.Background()
	id := Identity{Account: `EXEMPLO\ana`, SID: "S-1-5-21-1-2-3-1001", Groups: []string{`EXEMPLO\g`}}
	pede := Request{Op: OpSuggest, Name: "  Editor  de Diagramas ", Detail: "Para os fluxos\r\ndo setor. "}
	// Backend sem sugestão (agente de teste): desligado, não falha interna.
	s, _, _ := servidor(&backend{})
	if r := s.Serve(ctx, id, pede); r.OK || r.Code != CodeOff {
		t.Fatalf("sem sugestão: %+v", r)
	}
	b := &backendSugestao{backend: &backend{}, res: protocol.SelfServiceResponse{Status: protocol.SelfServiceSuggested, SuggestionID: 7, Message: "ok"}}
	s, _, _ = servidor(b)
	r := s.Serve(ctx, id, pede)
	if !r.OK || r.Result == nil || r.Result.SuggestionID != 7 {
		t.Fatalf("%+v", r)
	}
	// A identidade é a do token; o texto chega limpo.
	if b.quem.Account != id.Account || b.quem.SID != id.SID || len(b.quem.Groups) != 1 || b.quem.Name != "Editor de Diagramas" ||
		b.quem.Detail != "Para os fluxos\ndo setor." {
		t.Fatalf("sugestão: %+v", b.quem)
	}
	// Fora do formato: recusado aqui, sem ir ao servidor.
	antes := b.vezes
	for nome, ruim := range map[string]Request{
		"sem nome":      {Op: OpSuggest},
		"nome curto":    {Op: OpSuggest, Name: "x"},
		"nome longo":    {Op: OpSuggest, Name: strings.Repeat("é", protocol.MaxSuggestionName+1)},
		"detalhe longo": {Op: OpSuggest, Name: "Editor", Detail: strings.Repeat("é", protocol.MaxSuggestionDetail+1)},
		"controle":      {Op: OpSuggest, Name: "Editor\x1b[0m"},
	} {
		if r := s.Serve(ctx, id, ruim); r.OK || r.Code != CodeInvalid {
			t.Errorf("%s: %+v", nome, r)
		}
	}
	if b.vezes != antes {
		t.Errorf("o texto ruim foi ao servidor")
	}
	// O servidor recusando o texto: a mensagem dele; servidor anterior (sem a rota): explica.
	b.err = &agent.RejectedError{Status: 400, Code: "invalid_suggestion", Message: "nome do programa: use até 100 caracteres"}
	if r := s.Serve(ctx, id, pede); r.OK || r.Code != CodeInvalid || !strings.Contains(r.Error, "100 caracteres") {
		t.Errorf("recusado pelo servidor: %+v", r)
	}
	b.err = &agent.RejectedError{Status: 404, Code: "not_found"}
	if r := s.Serve(ctx, id, pede); r.OK || r.Code != CodeServer || !strings.Contains(r.Error, "ainda não recebe") {
		t.Errorf("servidor anterior: %+v", r)
	}
	b.err = errors.New("dial tcp: recusada")
	if r := s.Serve(ctx, id, pede); r.OK || r.Code != CodeUnavailable {
		t.Errorf("servidor fora: %+v", r)
	}
	// O limite de pedidos vale por conta (as 4 que foram ao servidor contaram; o texto ruim, não).
	b.err = nil
	if r := s.Serve(ctx, id, pede); !r.OK {
		t.Errorf("a quinta: %+v", r)
	}
	if r := s.Serve(ctx, id, pede); r.OK || r.Code != CodeLimit {
		t.Errorf("sem limite: %+v", r)
	}
	if r := s.Serve(ctx, Identity{Account: `EXEMPLO\bia`}, pede); !r.OK {
		t.Errorf("outra conta: %+v", r)
	}
}
