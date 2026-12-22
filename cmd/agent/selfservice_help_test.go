package main

import (
	"bytes"
	"context"
	"strings"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/localapi"
	"github.com/tasantiago/patchd/internal/protocol"
)

// Os pedidos de ajuda e os avisos pela linha de comando.
func TestAjudaPelaLinhaDeComando(t *testing.T) {
	var got localapi.Request
	chamou := 0
	var resp localapi.Response
	old := localCall
	t.Cleanup(func() { localCall = old })
	localCall = func(_ context.Context, r localapi.Request) (localapi.Response, error) {
		got = r
		chamou++
		return resp, nil
	}
	roda := func(args ...string) (int, string, string) {
		var out, errb bytes.Buffer
		rc := run(append([]string{"selfservice"}, args...), func(string) (string, bool) { return "", false }, &out, &errb)
		return rc, out.String(), errb.String()
	}
	for _, args := range [][]string{{"help", "-subject", "internet"}, {"help", "-detail", "x"}, {"help-reply", "-id", "2"}, {"help-reply", "-detail", "oi"}, {"help-close"}, {"help-close", "-id", "-3"}, {"help-rate", "-id", "3"}, {"help-rate", "-id", "3", "-rating", "10"}, {"notices", "sobra"}} {
		if rc, _, errs := roda(args...); rc != exitConfig || errs == "" {
			t.Errorf("%q: %d %q", args, rc, errs)
		}
	}
	if chamou != 0 {
		t.Fatal("comando incompleto não chega ao agente")
	}
	if _, _, errs := roda(); !strings.Contains(errs, "impressora, lento") || strings.Contains(errs, "%!") {
		t.Errorf("uso: %q", errs)
	}

	resp = localapi.Response{OK: true, Result: &protocol.SelfServiceResponse{Status: protocol.SelfServiceHelpOpened, HelpID: 7, Message: "Pedido nº 7 enviado"}}
	if rc, out, _ := roda("help", "-subject", "internet", "-detail", "caiu", "-contact", "ramal 12"); rc != 0 || got.Op != localapi.OpHelp || got.Name != "internet" || got.Detail != "caiu" || got.Contact != "ramal 12" || !strings.Contains(out, "nº 7") {
		t.Errorf("pedir: %d %q %+v", rc, out, got)
	}
	resp.Result.Status = protocol.SelfServiceHelpAnswered
	if rc, _, _ := roda("help-reply", "-id", "7", "-detail", "ainda não"); rc != 0 || got.Op != localapi.OpHelpReply || got.ID != 7 || got.Detail != "ainda não" {
		t.Errorf("responder: %d %+v", rc, got)
	}
	resp.Result.Status = protocol.SelfServiceFixAsked
	if rc, _, _ := roda("help-fix", "-fix", "impressao"); rc != 0 || got.Op != localapi.OpHelpFix || got.Name != "impressao" {
		t.Errorf("corrigir: %d %+v", rc, got)
	}
	resp.Result.Status = protocol.SelfServiceHelpCancelled
	if roda("help-rate", "-id", "7", "-rating", "bom", "-detail", "valeu"); got.Op != localapi.OpHelpClose || got.ID != 7 || got.Name != "bom" || got.Detail != "valeu" {
		t.Errorf("avaliar: %+v", got)
	}
	if rc, _, _ := roda("help-close", "-id", "7"); rc != 0 || got.Op != localapi.OpHelpClose || got.ID != 7 {
		t.Errorf("encerrar: %d %+v", rc, got)
	}
	resp.Result.Status = protocol.SelfServiceRefused
	if rc, _, _ := roda("help-close", "-id", "7"); rc != exitRuntime {
		t.Errorf("recusado: %d", rc)
	}

	em := time.Date(2026, 1, 5, 9, 30, 0, 0, time.Local)
	resp = localapi.Response{OK: true, Catalog: &protocol.SelfServiceCatalog{}}
	if rc, out, _ := roda("help"); rc != exitRuntime || !strings.Contains(out, "ainda não recebe") {
		t.Errorf("desligado: %d %q", rc, out)
	}
	resp.Catalog.Help = &protocol.SelfServiceHelpState{Note: "Urgente? Ramal 9."}
	if rc, out, _ := roda("help"); rc != 0 || !strings.Contains(out, "Ramal 9") || !strings.Contains(out, "nenhum pedido") {
		t.Errorf("vazio: %d %q", rc, out)
	}
	resp.Catalog.Help.Tickets = []protocol.SelfServiceHelpView{
		{ID: 7, Category: "internet", Text: "caiu\ntudo", State: protocol.HelpAttending, By: "ana.souza", CreatedAt: em, Talk: []protocol.SelfServiceHelpLine{{At: em, By: "ana.souza", Text: "qual sala?"}, {At: em, Text: "a 12"}}},
		{ID: 6, Category: "outro", Text: "monitor", State: protocol.HelpDone, Reply: "trocado", CreatedAt: em},
		{ID: 5, Category: "outro", Text: "teclado", State: protocol.HelpNew, CreatedAt: em},
		{ID: 4, Category: "outro", Text: "mouse", State: protocol.HelpCancelled, CreatedAt: em}}
	rc, out, _ := roda("help")
	for _, x := range []string{"nº 7 · 05/01 09:30 · Internet ou rede · em atendimento com ana.souza", "caiu\n      tudo", "ana.souza: qual sala?", "você: a 12", "resolvido", "TI: trocado", "encerrado por você", "esperando a TI"} {
		if !strings.Contains(out, x) {
			t.Errorf("faltou %q em %q", x, out)
		}
	}
	if rc != 0 || got.Op != localapi.OpCatalog {
		t.Errorf("listar: %d %+v", rc, got)
	}

	resp = localapi.Response{Code: localapi.CodeIdentity, Error: "sem usuário"}
	if rc, _, errs := roda("help"); rc != exitRuntime || !strings.Contains(errs, "sem sudo") {
		t.Errorf("como root: %d %q", rc, errs)
	}
	resp = localapi.Response{OK: true}
	if rc, out, _ := roda("notices"); rc != 0 || got.Op != localapi.OpNotices || !strings.Contains(out, "nenhum aviso") {
		t.Errorf("sem avisos: %d %q", rc, out)
	}
	resp.Notices = []protocol.SelfServiceNotice{{ID: 1, Text: "rede volta às 15h", At: em, Until: em.Add(4 * time.Hour)}}
	if _, out, _ := roda("notices"); !strings.Contains(out, "05/01 09:30 · até 05/01 13:30\n  rede volta às 15h") {
		t.Errorf("aviso: %q", out)
	}
}

// help-fix sem o nome mostra o que a TI liberou e a última tentativa.
func TestCorrecoesPelaLinhaDeComando(t *testing.T) {
	old := localCall
	t.Cleanup(func() { localCall = old })
	st := &protocol.SelfServiceHelpState{}
	localCall = func(_ context.Context, r localapi.Request) (localapi.Response, error) {
		if r.Op != localapi.OpCatalog {
			t.Errorf("%+v", r)
		}
		return localapi.Response{OK: true, Catalog: &protocol.SelfServiceCatalog{Help: st}}, nil
	}
	roda := func() string {
		var out, errb bytes.Buffer
		if rc := run([]string{"selfservice", "help-fix"}, func(string) (string, bool) { return "", false }, &out, &errb); rc != 0 {
			t.Fatalf("%d %s", rc, errb.String())
		}
		return out.String()
	}
	if s := roda(); !strings.Contains(s, "não liberou") {
		t.Errorf("%q", s)
	}
	st.Fixes = []protocol.SelfServiceFixOption{{ID: "impressao", Label: "A impressora não imprime", Hint: "Esvazia a fila."}}
	st.Fixing = &protocol.SelfServiceFixing{JobID: 3, Label: "A impressora não imprime", State: protocol.SelfFixDone, Text: "Mande de novo.", At: time.Now()}
	if s := roda(); !strings.Contains(s, "impressao · A impressora não imprime") || !strings.Contains(s, "feito\n  Mande de novo.") {
		t.Errorf("%q", s)
	}
}

func TestMeuComputadorPelaLinhaDeComando(t *testing.T) {
	old := localCall
	t.Cleanup(func() { localCall = old })
	localCall = func(_ context.Context, r localapi.Request) (localapi.Response, error) {
		if r.Op != localapi.OpMyComputer {
			t.Errorf("%+v", r)
		}
		return localapi.Response{OK: true, MyComputer: &protocol.MyComputer{Items: []protocol.MyItem{
			{Level: protocol.MyAct, Title: "Sua senha vence amanhã", Do: "Troque agora."}, {Level: protocol.MyFine, Title: "Relógio certo"}}}}, nil
	}
	var out, errb bytes.Buffer
	if rc := run([]string{"selfservice", "computer"}, func(string) (string, bool) { return "", false }, &out, &errb); rc != 0 || out.String() != "!   Sua senha vence amanhã\n    Troque agora.\nok  Relógio certo\n" {
		t.Errorf("%d %q %s", rc, out.String(), errb.String())
	}
}
