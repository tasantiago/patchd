package jobs

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func TestParametrosDaTela(t *testing.T) {
	agora := time.Date(2026, 12, 10, 14, 0, 0, 0, time.UTC)
	bom := ScreenParams{Session: strings.Repeat("ab", 16), Mode: ScreenControl, Until: agora.Add(30 * time.Minute), By: "EXEMPLO\\ana.souza",
		Reason: "chamado 1234", Width: 1280}
	raw, _ := json.Marshal(bom)
	p, err := ParseScreenParams(raw)
	if err != nil || p != bom || !KnownType(TypeScreen) {
		t.Fatalf("%+v %v", p, err)
	}
	if err := checkParams(Job{Type: TypeScreen, Params: raw}); err != nil {
		t.Fatalf("checkParams: %v", err)
	}
	for nome, mexe := range map[string]func(*ScreenParams){
		"sessão curta":  func(p *ScreenParams) { p.Session = "abc" },
		"sessão maiúsc": func(p *ScreenParams) { p.Session = strings.Repeat("AB", 16) },
		"modo":          func(p *ScreenParams) { p.Mode = "gravar" },
		"sem prazo":     func(p *ScreenParams) { p.Until = time.Time{} },
		"sem quem":      func(p *ScreenParams) { p.By = "" },
		"motivo linha":  func(p *ScreenParams) { p.Reason = "a\nb" },
		"largura":       func(p *ScreenParams) { p.Width = 333 },
	} {
		p := bom
		mexe(&p)
		raw, _ := json.Marshal(p)
		if _, err := ParseScreenParams(raw); err == nil {
			t.Errorf("%s: aceitou", nome)
		}
	}
	if _, err := ParseScreenParams(json.RawMessage(`{"session":"` + bom.Session + `","extra":1}`)); err == nil {
		t.Error("campo desconhecido aceito")
	}
	if bom.CheckWindow(agora) != nil || bom.CheckWindow(agora.Add(31*time.Minute)) == nil {
		t.Error("prazo")
	}
	longo := bom
	longo.Until = agora.Add(2 * time.Hour)
	if longo.CheckWindow(agora) == nil {
		t.Error("sessão de duas horas aceita")
	}
}

// FuzzParametrosDaTela: o que o ParseScreenParams aceita passa no Validate e não tem controle
// no texto que vai para a tela da pessoa.
func FuzzParametrosDaTela(f *testing.F) {
	f.Add([]byte(`{"session":"abababababababababababababababab","mode":"ver","until":"2026-12-10T15:00:00Z","by":"ana","reason":"chamado 1"}`))
	f.Add([]byte(`{"session":"x","mode":"controlar"}`))
	f.Fuzz(func(t *testing.T, raw []byte) {
		p, err := ParseScreenParams(raw)
		if err != nil {
			return
		}
		if p.Validate() != nil || strings.ContainsAny(p.By+p.Reason, "\x00\r\n\t") {
			t.Fatalf("aceito: %+v", p)
		}
	})
}

func TestTipoVizinhos(t *testing.T) {
	if !KnownType(TypeNeighbors) || checkParams(Job{Type: TypeNeighbors}) != nil || checkParams(Job{Type: TypeNeighbors, Params: []byte(`{"faixa":"10.0.0.0/8"}`)}) == nil {
		t.Fatal("o job vizinhos não leva parâmetros (a rede é a da máquina)")
	}
}
