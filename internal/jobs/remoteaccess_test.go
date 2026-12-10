package jobs

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func TestParametrosDoAcessoRemoto(t *testing.T) {
	agora := time.Date(2026, 12, 10, 14, 0, 0, 0, time.UTC)
	ok := []string{
		`{"action":"liberar","until":"2026-12-10T14:30:00Z","box_key":"0123456789ab","sealed":"YWJj"}`,
		`{"action":"encerrar"}`,
	}
	for _, s := range ok {
		if _, err := ParseRemoteAccessParams(json.RawMessage(s)); err != nil {
			t.Errorf("%s: %v", s, err)
		}
	}
	for _, s := range []string{
		`{"action":"liberar","box_key":"0123456789ab","sealed":"YWJj"}`,
		`{"action":"liberar","until":"2026-12-10T14:30:00Z","box_key":"xyz","sealed":"YWJj"}`,
		`{"action":"liberar","until":"2026-12-10T14:30:00Z","box_key":"0123456789ab","sealed":"!!"}`,
		`{"action":"liberar","until":"2026-12-10T14:30:00Z","box_key":"0123456789ab"}`,
		`{"action":"encerrar","sealed":"YWJj"}`,
		`{"action":"abrir"}`,
		`{"action":"encerrar","senha":"x"}`,
	} {
		if _, err := ParseRemoteAccessParams(json.RawMessage(s)); err == nil {
			t.Errorf("aceitou %s", s)
		}
	}
	p := RemoteAccessParams{Until: agora.Add(30 * time.Minute)}
	if p.CheckWindow(agora) != nil || p.CheckWindow(agora.Add(time.Hour)) == nil {
		t.Error("janela de 30 minutos")
	}
	if err := (RemoteAccessParams{Until: agora.Add(5 * time.Hour)}).CheckWindow(agora); err == nil || !strings.Contains(err.Error(), "mais de") {
		t.Errorf("janela longa: %v", err)
	}
	if !KnownType(TypeRemoteAccess) {
		t.Error("tipo desconhecido")
	}
}
