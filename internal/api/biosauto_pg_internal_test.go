package api

import (
	"fmt"
	"io"
	"log/slog"
	"net/http/httptest"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/biospw"
	"github.com/tasantiago/patchd/internal/biosstd"
	"github.com/tasantiago/patchd/internal/jobs"
	"github.com/tasantiago/patchd/internal/machinebox"
	"github.com/tasantiago/patchd/internal/panel"
	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/store"
)

// As duas passadas automáticas contra o PostgreSQL, que é onde elas vão rodar. PATCHD_TEST_PARQUE muda o tamanho, para medir.
func TestAutomaticoDaBIOSNoPostgres(t *testing.T) {
	st, _ := shieldPG(t)
	ctx, agora := t.Context(), time.Now().UTC()
	n := 30
	if v, err := strconv.Atoi(os.Getenv("PATCHD_TEST_PARQUE")); err == nil && v > 0 {
		n = v
	}
	guarda, _ := machinebox.Generate()
	guardaPub, _ := machinebox.Public(guarda)
	caixa, _ := machinebox.Generate()
	caixaPub, _ := machinebox.Public(caixa)
	_, chave, _ := jobs.GenerateKey()
	par := parametros{BIOSRotateKey: "90", BIOSStdAutoKey: biosstd.GoalWake}
	a := &api{store: st, logger: slog.New(slog.NewTextHandler(io.Discard, nil)), jobKey: chave, params: par, now: func() time.Time { return agora }}
	WithBIOSEscrow(guarda)(a)
	// Três modelos. Metade tem a senha da guarda, vencida; a outra metade não tem senha e está fora do padrão.
	sim, nao := true, false
	for i := range n {
		id, comSenha := fmt.Sprintf("pc-%05d", i), i%2 == 0
		fw := &protocol.Firmware{Interface: "hp", AdminPassword: &nao, Settings: []protocol.BIOSSetting{{Name: "Wake On LAN", Kind: protocol.BIOSKindEnum, Value: "Disable", Possible: []string{"Disable", "Boot to Hard Drive"}}}}
		if comSenha {
			fw.AdminPassword, fw.Settings[0].Value = &sim, "Boot to Hard Drive"
		}
		if _, err := st.SaveInventory(ctx, id, protocol.InventoryReport{SchemaVersion: 1, Hash: id, OS: protocol.OSInfo{Family: "windows", Hostname: id},
			Hardware: &protocol.Hardware{Sources: []string{}, Manufacturer: "HP", Model: fmt.Sprintf("HP ProDesk %d00 G5", 4+i%3), Firmware: fw}}); err != nil {
			t.Fatal(err)
		}
		if err := st.SaveHostState(ctx, id, &protocol.MachineState{CollectedAt: agora, BoxKey: machinebox.EncodePublic(caixaPub), BIOSCopy: true}, "192.0.2.1"); err != nil {
			t.Fatal(err)
		}
		if !comSenha {
			continue
		}
		env, _ := biospw.Seal(guardaPub, id, "abcd2345efgh")
		velha := agora.AddDate(0, 0, -200)
		g, _, err := st.CreateBIOSPassword(ctx, store.BIOSPassword{MachineID: id, Escrow: env, EscrowKeyID: a.escrow.id, CreatedAt: velha, CreatedBy: "ana"})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := st.AttachBIOSJob(ctx, g.ID, 900000+g.ID, velha); err != nil {
			t.Fatal(err)
		}
		if ok, err := st.SettleBIOSPassword(ctx, g.ID, 900000+g.ID, store.BIOSActive, "teste", velha); err != nil || !ok {
			t.Fatal(ok, err)
		}
	}
	mede := func(o string, quer int, f func() (int, error)) {
		t.Helper()
		t0 := time.Now()
		got, err := f()
		if err != nil || got != quer {
			t.Fatalf("%s: %d pedidos, e não %d: %v", o, got, quer, err)
		}
		t.Logf("%s, com %d computadores: %v", o, n, time.Since(t0).Round(time.Millisecond))
	}
	senhas, padrao := func() (int, error) { return a.biosRotatePass(ctx) }, func() (int, error) { return a.biosStdAutoPass(ctx) }
	mede("senhas, um de cada modelo", 3, senhas)
	mede("padrão, um de cada modelo", 3, padrao)
	mede("senhas, esperando os primeiros", 0, senhas)
	mede("padrão, esperando os primeiros", 0, padrao)
	// Os três primeiros do padrão gravam: os outros do modelo vão, até o limite do dia.
	l, err := st.BIOSSettingsBy(ctx, biosStdAutoBy, agora.Add(-time.Hour))
	if err != nil || len(l) != 3 {
		t.Fatalf("%+v %v", l, err)
	}
	for _, j := range l {
		if ok, err := st.FinishJob(ctx, j.ID, jobs.StateDone, "", agora); err != nil || !ok {
			t.Fatal(ok, err)
		}
	}
	mede("padrão, os outros", min(n/2, biosAutoLimit)-3, padrao)
	for _, p := range []struct {
		o string
		f func(*httptest.ResponseRecorder)
	}{
		{"página da rotação", func(w *httptest.ResponseRecorder) {
			a.biosRotatePage(w, httptest.NewRequest("GET", biosRotateURL, nil), panel.Session{Username: "ana", Role: panel.RoleAdmin})
		}},
		{"página do padrão", func(w *httptest.ResponseRecorder) {
			a.biosStdPage(w, httptest.NewRequest("GET", padraoBase, nil), panel.Session{Username: "ana", Role: panel.RoleAdmin})
		}},
	} {
		mede(p.o, 0, func() (int, error) {
			w := httptest.NewRecorder()
			p.f(w)
			if w.Code != 200 || !strings.Contains(w.Body.String(), "</html>") {
				return w.Code, fmt.Errorf("%.200s", w.Body.String())
			}
			return 0, nil
		})
	}
}
