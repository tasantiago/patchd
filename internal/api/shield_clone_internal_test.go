package api

import (
	"context"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/identity"
	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/shield"
)

// Laboratório clonado de uma imagem sem sysprep: as contas locais têm o mesmo SID em todos os
// computadores. "O SID manda" juntava PC-01\aluno e PC-02\aluno num jogador só, e a linha
// trocava de conta a cada Central aberta (o XP de um ia para o outro). O SID de conta local
// (o domínio é o nome do próprio computador) não identifica a pessoa: fica de fora.
func TestShieldContaLocalDeImagemClonada(t *testing.T) {
	st, pool := shieldPG(t)
	ctx := context.Background()
	agora := time.Now().UTC()
	creds := map[string]string{}
	for _, m := range []struct{ id, host string }{{"m-a", "PC-01"}, {"m-b", "pc-02.exemplo.local"}} {
		cred, hash := identity.NewSecret(identity.CredentialPrefix)
		creds[m.id] = cred
		if _, err := pool.Exec(ctx, `INSERT INTO machines (id, credential_hash, last_seen_at, agent_version) VALUES ($1, $2, $3, 'v1.0.0')`, m.id, hash, agora); err != nil {
			t.Fatal(err)
		}
		if _, err := st.SaveInventory(ctx, m.id, protocol.InventoryReport{SchemaVersion: 1, Hash: "h-" + m.id, CollectedAt: agora,
			OS: protocol.OSInfo{Family: "windows", ID: "windows", Hostname: m.host}}); err != nil {
			t.Fatal(err)
		}
	}
	pol := shield.Default()
	pol.Enabled = true
	if _, err := st.SaveShieldPolicy(ctx, pol, "", "admin"); err != nil {
		t.Fatal(err)
	}
	cs := &complianceShield{}
	h := New(st, slog.New(slog.DiscardHandler), WithCompliance(cs))
	pede := func(cred, corpo string) {
		t.Helper()
		req := httptest.NewRequest("POST", "http://patchd.exemplo"+protocol.ShieldPath, strings.NewReader(corpo))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", "Bearer "+cred)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		if w.Code != http.StatusOK {
			t.Fatalf("Shield: %d %s", w.Code, w.Body.String())
		}
	}
	const sid = "S-1-5-21-111-222-333-1001" // o mesmo nas duas cópias da imagem
	pede(creds["m-a"], `{"account":"PC-01\\aluno","groups":[],"sid":"`+sid+`"}`)
	pede(creds["m-b"], `{"account":"PC-02\\aluno","groups":[],"sid":"`+sid+`"}`)
	a, okA, _ := st.ShieldPlayerByAccount(ctx, `pc-01\aluno`)
	b, okB, _ := st.ShieldPlayerByAccount(ctx, `pc-02\aluno`)
	if !okA || !okB || a.ID == b.ID {
		t.Fatalf("as duas contas locais viraram uma pessoa: %+v (%v) %+v (%v)", a, okA, b, okB)
	}
	// A conta de domínio continua com o SID (a conta renomeada segue a mesma pessoa).
	pede(creds["m-a"], `{"account":"EXEMPLO\\ana.souza","groups":[],"sid":"S-1-5-21-9-8-7-1105"}`)
	if pl, ok, _ := st.ShieldPlayerByAccount(ctx, `exemplo\ana.souza`); !ok || pl.SID != "S-1-5-21-9-8-7-1105" {
		t.Fatalf("conta de domínio sem o SID: %+v", pl)
	}
}
