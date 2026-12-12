package api_test

import (
	"context"
	"encoding/json"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/api"
	"github.com/tasantiago/patchd/internal/identity"
	"github.com/tasantiago/patchd/internal/protocol"
)

// TestNULNosTextosDoAgente: o PostgreSQL recusa o caractere NUL (U+0000) em text e em jsonb.
// Um texto do agente com ele (a saída de um comando colada numa mensagem de erro, um nome de
// programa lido de um registro corrompido) não pode virar 500 para sempre na rota. O banco em
// memória aceita o NUL, então só este teste pega uma regressão do texto.CleanAll em decodeJSON.
func TestNULNosTextosDoAgente(t *testing.T) {
	st := postgresDeTeste(t)
	ctx := context.Background()
	log := &syncBuffer{}
	h := api.New(st, slog.New(slog.NewTextHandler(log, nil)))
	tok, hash := identity.NewSecret(identity.EnrollmentPrefix)
	if _, err := st.CreateEnrollmentToken(ctx, hash, "teste", time.Now().Add(time.Hour), 1); err != nil {
		t.Fatal(err)
	}
	m := registra(t, h, tok)
	agora := time.Now().UTC()
	const nul = "a\x00b"

	inv := protocol.InventoryReport{SchemaVersion: protocol.InventorySchemaVersion, AgentVersion: "v-teste", CollectedAt: agora,
		OS:       protocol.OSInfo{Family: "windows", ID: "windows", Name: "Windows " + nul, Version: "11", Hostname: "pc-teste"},
		Software: []protocol.Software{{Name: "Programa " + nul, Version: "1.0", Publisher: nul, Scope: "machine", Source: "registry"}},
		Errors:   []string{"erro " + nul}}
	inv.Hash, _ = inv.ContentHash()
	scan := protocol.PatchScanReport{SchemaVersion: protocol.PatchSchemaVersion, AgentVersion: "v-teste", ScannedAt: agora,
		Scans:  []protocol.ScanResult{{Source: "windows-update", Error: "falhou " + nul}},
		Errors: []string{"reinício: " + nul}}
	checkin := protocol.CheckinRequest{AgentVersion: "v-teste", SentAt: agora, Reason: nul,
		State: &protocol.MachineState{CollectedAt: agora, Errors: []string{nul}, Users: []protocol.LoggedUser{{Account: nul, Session: "console"}}}}
	for _, c := range []struct {
		rota string
		v    any
	}{
		{"/api/v1/agent/inventory", inv},
		{"/api/v1/agent/scan", scan},
		{"/api/v1/agent/checkin", checkin},
		{protocol.SelfServiceSuggestPath, map[string]string{"name": "Programa " + nul, "detail": nul, "account": `EXEMPLO\ana.souza`}},
	} {
		corpo, _ := json.Marshal(c.v)
		r := envia(h, "POST", c.rota, m.Credential, corpo)
		if r.Code >= 500 {
			t.Errorf("%s: %d %s", c.rota, r.Code, strings.TrimSpace(r.Body.String()))
		}
	}
	if strings.Contains(log.String(), "falha interna") {
		t.Errorf("falha interna no log:\n%s", log)
	}
}
