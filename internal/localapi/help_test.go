package localapi

import (
	"bytes"
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/tasantiago/patchd/internal/agent"
	"github.com/tasantiago/patchd/internal/protocol"
)

type backendAjuda struct {
	*backend
	res      protocol.SelfServiceResponse
	err      error
	pedido   protocol.SelfServiceHelp
	fecha    protocol.SelfServiceHelpClose
	vezes    int
	responde protocol.SelfServiceHelpReply
	corrige  protocol.SelfServiceHelpFix
	foto     protocol.SelfServiceHelpPhoto
}

func (b *backendAjuda) SelfServiceHelpPhoto(_ context.Context, h protocol.SelfServiceHelpPhoto) (protocol.SelfServiceResponse, error) {
	b.foto, b.vezes = h, b.vezes+1
	return b.res, b.err
}

func (b *backendAjuda) SelfServiceHelpFix(_ context.Context, h protocol.SelfServiceHelpFix) (protocol.SelfServiceResponse, error) {
	b.corrige, b.vezes = h, b.vezes+1
	return b.res, b.err
}

func (b *backendAjuda) SelfServiceHelp(_ context.Context, h protocol.SelfServiceHelp) (protocol.SelfServiceResponse, error) {
	b.pedido, b.vezes = h, b.vezes+1
	return b.res, b.err
}

func (b *backendAjuda) SelfServiceHelpClose(_ context.Context, h protocol.SelfServiceHelpClose) (protocol.SelfServiceResponse, error) {
	b.fecha, b.vezes = h, b.vezes+1
	return b.res, b.err
}

func (b *backendAjuda) SelfServiceHelpReply(_ context.Context, h protocol.SelfServiceHelpReply) (protocol.SelfServiceResponse, error) {
	b.responde, b.vezes = h, b.vezes+1
	return b.res, b.err
}

// O pedido de ajuda leva a conta do token (não a que o app diria) e o texto limpo; aberto,
// adianta o check-in, para o diagnóstico; o texto ruim não sai da máquina.
func TestServeAjuda(t *testing.T) {
	ctx, id := context.Background(), Identity{Account: `EXEMPLO\ana`, SID: "S-1-5-21-1-2-3-1001"}
	pede := Request{Op: OpHelp, Name: "internet", Detail: " sem rede\r\ndesde cedo ", Contact: " ramal  1 "}
	s, _, _ := servidor(&backend{})
	if r := s.Serve(ctx, id, pede); r.OK || r.Code != CodeOff {
		t.Fatalf("agente de teste: %+v", r)
	}
	b := &backendAjuda{backend: &backend{}, res: protocol.SelfServiceResponse{Status: protocol.SelfServiceHelpOpened, HelpID: 3}}
	s, _, _ = servidor(b)
	acordou := 0
	s.OnCreated = func() { acordou++ }
	if r := s.Serve(ctx, id, pede); !r.OK || r.Result.HelpID != 3 || acordou != 1 {
		t.Fatalf("%+v %d", r, acordou)
	}
	if b.pedido.Account != id.Account || b.pedido.SID != id.SID || b.pedido.Text != "sem rede\ndesde cedo" || b.pedido.Contact != "ramal 1" {
		t.Errorf("%+v", b.pedido)
	}
	b.res.Status = protocol.SelfServiceHelpCancelled
	if r := s.Serve(ctx, id, Request{Op: OpHelpClose, ID: 3}); !r.OK || b.fecha.ID != 3 || b.fecha.Account != id.Account || acordou != 1 {
		t.Errorf("encerrar: %+v", r)
	}
	if r := s.Serve(ctx, id, Request{Op: OpHelpReply, ID: 3, Detail: " ainda\r\nnão "}); !r.OK || b.responde.ID != 3 || b.responde.Text != "ainda\nnão" || b.responde.Account != id.Account {
		t.Errorf("responder: %+v %+v", r, b.responde)
	}
	b.res.Status = protocol.SelfServiceFixAsked // a correção também adianta o check-in: a pessoa está esperando
	outra := Identity{Account: `EXEMPLO\bia`, SID: "S-1-5-21-1-2-3-1002"}
	if r := s.Serve(ctx, outra, Request{Op: OpHelpFix, Name: "impressao"}); !r.OK || b.corrige.Fix != "impressao" || b.corrige.Account != outra.Account || acordou != 2 {
		t.Errorf("corrigir: %+v %+v", r, b.corrige)
	}
	b.res.Status = protocol.SelfServiceHelpOpened
	antes := b.vezes
	for _, ruim := range []Request{{Op: OpHelp, Name: "internet", Detail: "oi"}, {Op: OpHelp, Name: "inventado", Detail: "sem rede"}, {Op: OpHelpClose}, {Op: OpHelpReply, ID: 3, Detail: "."}, {Op: OpHelpReply, Detail: "ainda não"}, {Op: OpHelpFix}, {Op: OpHelpFix, Name: "del *"}} {
		if r := s.Serve(ctx, id, ruim); r.OK || r.Code != CodeInvalid {
			t.Errorf("%+v: %+v", ruim, r)
		}
	}
	if b.vezes != antes {
		t.Error("o texto ruim foi ao servidor")
	}
	b.err = &agent.RejectedError{Status: 404}
	if r := s.Serve(ctx, id, pede); r.Code != CodeServer {
		t.Errorf("servidor anterior: %+v", r)
	}
	b.err = &agent.RejectedError{Status: 400, Code: "invalid_help", Message: "escolha o assunto"}
	if r := s.Serve(ctx, id, pede); r.Code != CodeInvalid || r.Error != "escolha o assunto" {
		t.Errorf("recusado: %+v", r)
	}
	b.err = nil
	s.Serve(ctx, id, pede)
	if r := s.Serve(ctx, id, pede); r.Code != CodeLimit {
		t.Errorf("limite: %+v", r)
	}
}

func (b *backendAjuda) SelfServiceNotices(_ context.Context, u protocol.SelfServiceUser) (protocol.SelfServiceNotices, error) {
	b.pedido.SelfServiceUser = u
	return protocol.SelfServiceNotices{Notices: []protocol.SelfServiceNotice{{ID: 7, Text: "caiu"}}}, b.err
}

// Os avisos da TI: a pergunta não gasta o limite dos pedidos; agente ou servidor anterior: desligado.
func TestServeAvisos(t *testing.T) {
	ctx, id := context.Background(), Identity{Account: `EXEMPLO\ana`, SID: "S-1-5-21-1-2-3-1001"}
	s, _, _ := servidor(&backend{})
	if r := s.Serve(ctx, id, Request{Op: OpNotices}); r.Code != CodeOff {
		t.Fatalf("%+v", r)
	}
	b := &backendAjuda{backend: &backend{}}
	s, _, _ = servidor(b)
	for range RequestLimit + 1 {
		if r := s.Serve(ctx, id, Request{Op: OpNotices}); !r.OK || len(r.Notices) != 1 || r.Notices[0].ID != 7 || b.pedido.Account != id.Account {
			t.Fatalf("%+v", r)
		}
	}
	b.err = &agent.RejectedError{Status: 404}
	if r := s.Serve(ctx, id, Request{Op: OpNotices}); r.Code != CodeOff {
		t.Errorf("servidor anterior: %+v", r)
	}
	b.err = &agent.RejectedError{Status: 500}
	if r := s.Serve(ctx, id, Request{Op: OpNotices}); r.OK || r.Code == CodeOff {
		t.Errorf("erro do servidor: %+v", r)
	}
}

// A foto da tela passa inteira pelo canal, com a conta do token; o limite maior é só dela.
func TestServeFoto(t *testing.T) {
	b := &backendAjuda{backend: &backend{}, res: protocol.SelfServiceResponse{Status: protocol.SelfServiceHelpPhotoSent, HelpID: 3}}
	s, _, _ := servidor(b)
	id := Identity{Account: `EXEMPLO\ana`, SID: "S-1-5-21-1-2-3-1001"}
	cheia := bytes.Repeat([]byte{0xff}, protocol.MaxHelpPhoto)
	linha, _ := json.Marshal(Request{Op: OpHelpPhoto, ID: 3, JPEG: cheia})
	req, err := readRequest(bytes.NewReader(append(linha, '\n')))
	if err != nil || len(req.JPEG) != len(cheia) {
		t.Fatalf("a maior foto não passa: %v", err)
	}
	if r := s.Serve(context.Background(), id, req); !r.OK || b.foto.ID != 3 || b.foto.Account != id.Account || len(b.foto.JPEG) != len(cheia) {
		t.Errorf("%+v", r)
	}
	for _, ruim := range []Request{{Op: OpHelpPhoto, ID: 3}, {Op: OpHelpPhoto, JPEG: []byte{1}}, {Op: OpHelpPhoto, ID: 3, JPEG: append(cheia, 1)}} {
		if r := s.Serve(context.Background(), id, ruim); r.OK || r.Code != CodeInvalid {
			t.Errorf("%d bytes: %+v", len(ruim.JPEG), r)
		}
	}
	linha, _ = json.Marshal(Request{Op: OpHelp, Detail: strings.Repeat("x", maxPlainRequest)})
	if _, err := readRequest(bytes.NewReader(append(linha, '\n'))); err == nil {
		t.Error("os outros pedidos continuam pequenos")
	}
}
