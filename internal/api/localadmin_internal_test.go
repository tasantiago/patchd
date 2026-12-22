package api

import (
	"log/slog"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/jobs"
	"github.com/tasantiago/patchd/internal/machinebox"
	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/store"
)

func TestQuandoTrocarASenhaLocal(t *testing.T) {
	agora := time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC)
	ha := func(d time.Duration) time.Time { return agora.Add(-d) }
	vista := func(d time.Duration) *time.Time { x := ha(d); return &x }
	ativa := func(idade time.Duration, revelada *time.Time) store.LocalAdminPassword {
		return store.LocalAdminPassword{ID: 1, State: store.BIOSActive, UpdatedAt: ha(idade), LastRevealedAt: revelada}
	}
	ultima := func(estado string, idade time.Duration) store.LocalAdminPassword {
		return store.LocalAdminPassword{ID: 2, State: estado, UpdatedAt: ha(idade)}
	}
	nada := store.LocalAdminPassword{}
	dia := 24 * time.Hour
	for nome, c := range map[string]struct {
		ativa, ultima store.LocalAdminPassword
		dias          int
		quer          bool
	}{
		"desligado, nunca trocada":         {nada, nada, 0, false},
		"ligado, nunca trocada":            {nada, nada, 30, true},
		"no prazo":                         {ativa(29*dia, nil), ativa(29*dia, nil), 30, false},
		"vencida":                          {ativa(30*dia, nil), ativa(30*dia, nil), 30, true},
		"vencida, desligado":               {ativa(90*dia, nil), ativa(90*dia, nil), 0, false},
		"revelada agora":                   {ativa(dia, vista(time.Hour)), ativa(dia, vista(time.Hour)), 30, false},
		"revelada há 8 h, mesmo desligado": {ativa(dia, vista(8*time.Hour)), ativa(dia, vista(8*time.Hour)), 0, true},
		"falhou há pouco":                  {ativa(40*dia, nil), ultima(store.BIOSFailed, time.Hour), 30, false},
		"falhou ontem":                     {ativa(40*dia, nil), ultima(store.BIOSFailed, dia), 30, true},
		"incerta ontem, mesmo desligado":   {ativa(dia, nil), ultima(store.BIOSUncertain, dia), 0, true},
	} {
		if got := localAdminDue(c.ativa, c.ultima, c.dias, agora); got != c.quer {
			t.Errorf("%s: %v", nome, got)
		}
	}
	entregue := ha(time.Hour)
	for nome, c := range map[string]struct {
		j    store.JobRow
		quer string
	}{
		"feito": {store.JobRow{State: jobs.StateDone}, store.BIOSActive}, "recusado": {store.JobRow{State: jobs.StateRejected}, store.BIOSFailed},
		"falhou": {store.JobRow{State: jobs.StateFailed}, store.BIOSFailed}, "venceu sem entregar": {store.JobRow{State: jobs.StateExpired}, store.BIOSFailed},
		"venceu depois de entregar": {store.JobRow{State: jobs.StateExpired, DeliveredAt: &entregue}, store.BIOSUncertain}, "esperando": {store.JobRow{State: jobs.StatePending}, ""},
	} {
		if s, _, _ := localAdminOutcome(c.j); s != c.quer {
			t.Errorf("%s: %q", nome, s)
		}
	}
}

// A passada troca quem está na hora, e só quem fala com o servidor: a senha mandada a um computador
// parado venceria sem chegar.
func TestPassadaDaSenhaLocal(t *testing.T) {
	ctx := t.Context()
	st := store.NewMemory()
	guarda, _ := machinebox.Generate()
	caixa, _ := machinebox.Generate()
	pub, _ := machinebox.Public(caixa)
	_, priv, _ := jobs.GenerateKey()
	a := &api{store: st, logger: slog.New(slog.DiscardHandler), now: time.Now, params: prazoFixo{dias: "30"}, jobKey: priv}
	WithBIOSEscrow(guarda)(a)
	for i, id := range []string{"note-ligado", "note-parado", "note-antigo"} {
		_, _ = st.SaveInventory(ctx, id, protocol.InventoryReport{SchemaVersion: 1, Hash: id})
		visto, caps := time.Now(), []string{protocol.CapabilityLocalAdmin}
		if i == 1 {
			visto = visto.Add(-72 * time.Hour)
		}
		if i == 2 {
			caps = nil
		}
		if _, err := st.CheckInAll(ctx, id, store.Checkin{Capabilities: caps, At: visto, State: &protocol.MachineState{CollectedAt: visto, BoxKey: machinebox.EncodePublic(pub)}}); err != nil {
			t.Fatal(err)
		}
	}
	for volta, quer := range []int{1, 0} {
		if n, err := a.localAdminPass(ctx); err != nil || n != quer {
			t.Errorf("passada %d: %d trocas, %v; quero %d", volta+1, n, err, quer)
		}
	}
	if l, _ := st.LocalAdminPasswords(ctx, "note-ligado"); len(l) != 1 || l[0].CreatedBy != localAdminAuto || l[0].JobID == 0 {
		t.Errorf("%+v", l)
	}
}

// prazoFixo: o parâmetro da troca, e mais nenhum.
type prazoFixo struct {
	Settings
	dias string
}

func (p prazoFixo) Value(string) string { return p.dias }
