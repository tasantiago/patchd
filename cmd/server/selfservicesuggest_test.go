package main

import (
	"bytes"
	"context"
	"strings"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/selfservice"
	"github.com/tasantiago/patchd/internal/store"
	"github.com/tasantiago/patchd/internal/thirdparty"
)

// As sugestões de programa pelo terminal: listar (com o para que precisa), responder com as
// mesmas regras do painel e a resposta na trilha com a origem da linha de comando.
func TestSugestoesPelaLinhaDeComando(t *testing.T) {
	ctx := context.Background()
	mem := store.NewMemory()
	m, _ := thirdparty.Default()
	svc := &selfservice.Service{Store: mem, Manifest: thirdparty.NewLive(m), Now: time.Now}
	st := memoriaComPrefixo{mem}
	roda := func(args ...string) (int, string, string) {
		var o, e bytes.Buffer
		code := selfServiceSuggestions(ctx, st, svc, args, "thyago", &o, &e)
		return code, o.String(), e.String()
	}
	if _, o, _ := roda("suggestions"); !strings.Contains(o, "nenhuma sugestão de programa esperando") {
		t.Errorf("vazia: %s", o)
	}
	a, _ := mem.CreateSelfServiceSuggestion(ctx, store.SelfServiceSuggestion{MachineID: "60ef97e4-0001-4000", Account: `EXEMPLO\ana`,
		Name: "Editor de diagramas", Detail: "Para os fluxos\ndo setor"})
	b, _ := mem.CreateSelfServiceSuggestion(ctx, store.SelfServiceSuggestion{Account: `EXEMPLO\bia`, Name: "Leitor 3D"})
	code, o, _ := roda("suggestions")
	if code != exitOK || !strings.Contains(o, "Editor de diagramas") || !strings.Contains(o, "60ef97e4") || !strings.Contains(o, "nº 1, para que precisa: Para os fluxos do setor") ||
		!strings.Contains(o, "2 sugestão(ões) esperando a resposta") {
		t.Fatalf("lista: %d\n%s", code, o)
	}
	for nome, args := range map[string][]string{
		"sem -id":            {"answer", "-state", "recusado", "-note", "x"},
		"sem -state":         {"answer", "-id", "1"},
		"suggestions com id": {"suggestions", "-id", "1"},
	} {
		if code, _, _ := roda(args...); code != exitConfig {
			t.Errorf("%s: %d", nome, code)
		}
	}
	if code, _, e := roda("answer", "-id", "1", "-state", "recusado"); code != exitRuntime || !strings.Contains(e, "na recusa, escreva o motivo") {
		t.Errorf("recusa sem nota: %d %s", code, e)
	}
	if code, _, e := roda("answer", "-id", "99", "-state", "avaliando"); code != exitRuntime || !strings.Contains(e, "a sugestão nº 99 não existe") {
		t.Errorf("que não existe: %d %s", code, e)
	}
	if code, o, e := roda("answer", "-id", "1", "-state", "adicionado", "-note", "Já está na Loja."); code != exitOK || !strings.Contains(o, "sugestão nº 1 (Editor de diagramas, de EXEMPLO\\ana): incluído") {
		t.Fatalf("responder: %d %s %s", code, o, e)
	}
	if code, _, e := roda("answer", "-id", "1", "-state", "recusado", "-note", "não"); code != exitRuntime || !strings.Contains(e, "já foi respondida") {
		t.Errorf("depois da final: %d %s", code, e)
	}
	if s, _, _ := mem.SelfServiceSuggestionByID(ctx, a); s.State != protocol.SuggestionAdded || s.AnsweredBy != "thyago" {
		t.Errorf("gravada: %+v", s)
	}
	ev, _ := mem.AuditEvents(ctx, store.AuditFilter{Action: "autoatendimento.sugestao_resposta"})
	if len(ev) != 1 || ev[0].Source != cliSource || ev[0].Username != "thyago" || !strings.Contains(ev[0].Detail, "Incluído · Já está na Loja.") {
		t.Errorf("trilha: %+v", ev)
	}
	// Só as abertas por padrão; -all traz a respondida, com a resposta.
	if _, o, _ := roda("suggestions"); strings.Contains(o, "Editor de diagramas") || !strings.Contains(o, "Leitor 3D") {
		t.Errorf("abertas: %s", o)
	}
	if _, o, _ := roda("suggestions", "-all"); !strings.Contains(o, "thyago: Já está na Loja.") || !strings.Contains(o, "1 sugestão(ões) esperando a resposta entre as 2 listadas") {
		t.Errorf("-all: %s", o)
	}
	_ = b
}

// A lista mostra as 50 mais novas; com mais abertas, o rodapé dizia "50 sugestão(ões)
// esperando a resposta", como se fossem todas.
func TestSugestoesPelaLinhaDeComandoAcimaDoLimite(t *testing.T) {
	ctx := context.Background()
	mem := store.NewMemory()
	for i := 0; i < 51; i++ {
		_, _ = mem.CreateSelfServiceSuggestion(ctx, store.SelfServiceSuggestion{Account: `EXEMPLO\ana`, Name: "Programa " + strings.Repeat("x", i%5+2)})
	}
	var o, e bytes.Buffer
	if code := listSuggestions(ctx, memoriaComPrefixo{mem}, false, &o, &e); code != exitOK {
		t.Fatalf("%d %s", code, e.String())
	}
	if strings.Contains(o.String(), "50 sugestão(ões) esperando a resposta\n") || !strings.Contains(o.String(), "mais de 50") {
		t.Errorf("rodapé:\n%s", o.String()[strings.LastIndex(strings.TrimSpace(o.String()), "\n")+1:])
	}
}
