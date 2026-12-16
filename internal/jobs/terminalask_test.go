package jobs

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

// O pedido de permissão do terminal pelo Telegram e a permissão no comando.
func TestParametrosDaPerguntaDoTerminal(t *testing.T) {
	agora := time.Date(2026, 12, 16, 14, 0, 0, 0, time.UTC)
	bom := TerminalAskParams{Session: strings.Repeat("cd", 16), Until: agora.Add(TerminalAskFor), By: "thyago", Reason: "chamado 1234: impressora sumiu"}
	raw, _ := json.Marshal(bom)
	p, err := ParseTerminalAskParams(raw)
	if err != nil || p != bom || !KnownType(TypeTerminalAsk) {
		t.Fatalf("%+v %v", p, err)
	}
	if err := checkParams(Job{Type: TypeTerminalAsk, Params: raw}); err != nil {
		t.Fatalf("checkParams: %v", err)
	}
	for nome, mexe := range map[string]func(*TerminalAskParams){
		"sessão curta":  func(p *TerminalAskParams) { p.Session = "abc" },
		"sessão maiúsc": func(p *TerminalAskParams) { p.Session = strings.Repeat("CD", 16) },
		"sem prazo":     func(p *TerminalAskParams) { p.Until = time.Time{} },
		"sem quem":      func(p *TerminalAskParams) { p.By = "" },
		"motivo linha":  func(p *TerminalAskParams) { p.Reason = "a\nb" },
		"motivo longo":  func(p *TerminalAskParams) { p.Reason = strings.Repeat("x", 201) },
	} {
		p := bom
		mexe(&p)
		raw, _ := json.Marshal(p)
		if _, err := ParseTerminalAskParams(raw); err == nil {
			t.Errorf("%s: aceitou", nome)
		}
	}
	if _, err := ParseTerminalAskParams(json.RawMessage(`{"session":"` + bom.Session + `","extra":1}`)); err == nil {
		t.Error("campo desconhecido aceito")
	}
	// O prazo, pelo relógio de quem executa.
	if err := bom.CheckWindow(agora); err != nil {
		t.Errorf("janela boa: %v", err)
	}
	if err := bom.CheckWindow(agora.Add(TerminalAskFor)); err == nil {
		t.Error("prazo vencido aceito")
	}
	longo := bom
	longo.Until = agora.Add(2 * time.Hour)
	if err := longo.CheckWindow(agora); err == nil {
		t.Error("janela de 2 h aceita")
	}

	// O comando com a permissão: o mesmo formato da sessão; vazio continua valendo (o painel).
	c := CommandParams{Shell: ShellPowerShell, Command: "Get-Service spooler", TimeoutSec: 60, Consent: bom.Session}
	raw, _ = json.Marshal(c)
	if got, err := ParseCommandParams(raw); err != nil || got != c {
		t.Fatalf("comando com permissão: %+v %v", got, err)
	}
	c.Consent = "nao-hex"
	if err := c.Validate(); err == nil {
		t.Error("permissão inválida aceita")
	}
	c.Consent = ""
	raw, _ = json.Marshal(c)
	if strings.Contains(string(raw), "consent") {
		t.Errorf("o comando do painel mudou de formato: %s", raw)
	}
}
