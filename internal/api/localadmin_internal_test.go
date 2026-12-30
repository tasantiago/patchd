package api

import (
	"context"
	"encoding/json"
	"log/slog"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/adminpw"
	"github.com/tasantiago/patchd/internal/jobs"
	"github.com/tasantiago/patchd/internal/machinebox"
	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/settings"
	"github.com/tasantiago/patchd/internal/store"
)

func TestQuandoTrocarASenhaLocal(t *testing.T) {
	agora := time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC)
	ha := func(d time.Duration) time.Time { return agora.Add(-d) }
	ativa := func(idade time.Duration, trocar *time.Time) store.LocalAdminPassword {
		return store.LocalAdminPassword{ID: 1, State: store.BIOSActive, UpdatedAt: ha(idade), RotateAt: trocar}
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
		"desligado, nunca trocada":       {nada, nada, 0, false},
		"ligado, nunca trocada":          {nada, nada, 30, true},
		"no prazo":                       {ativa(29*dia, nil), ativa(29*dia, nil), 30, false},
		"vencida":                        {ativa(30*dia, nil), ativa(30*dia, nil), 30, true},
		"vencida, desligado":             {ativa(90*dia, nil), ativa(90*dia, nil), 0, false},
		"falhou há pouco":                {ativa(40*dia, nil), ultima(store.BIOSFailed, time.Hour), 30, false},
		"falhou ontem":                   {ativa(40*dia, nil), ultima(store.BIOSFailed, dia), 30, true},
		"incerta ontem, mesmo desligado": {ativa(dia, nil), ultima(store.BIOSUncertain, dia), 0, true},
	} {
		if got := localAdminDue(c.ativa, c.ultima, c.dias, agora); got != c.quer {
			t.Errorf("%s: %v", nome, got)
		}
	}
	// A revelada: na hora marcada; depois de uma tentativa que falhou, cada vez mais devagar.
	marcada := func(atraso time.Duration) store.LocalAdminPassword { x := ha(atraso); return ativa(dia, &x) }
	for nome, c := range map[string]struct {
		vale, ultima store.LocalAdminPassword
		quer         bool
	}{
		"nunca revelada":                {ativa(dia, nil), ativa(dia, nil), false},
		"antes da hora":                 {marcada(-time.Second), marcada(-time.Second), false},
		"na hora":                       {marcada(0), marcada(0), true},
		"falhou há 4 min":               {marcada(5 * time.Minute), ultima(store.BIOSFailed, 4*time.Minute), false},
		"falhou há 5 min":               {marcada(6 * time.Minute), ultima(store.BIOSFailed, 5*time.Minute), true},
		"falha há 3 h, a última há 1 h": {marcada(3 * time.Hour), ultima(store.BIOSFailed, time.Hour), false},
		"falha há 3 h, a última há 2 h": {marcada(3 * time.Hour), ultima(store.BIOSUncertain, 2*time.Hour), true},
		"falha há um mês, hoje":         {marcada(30 * dia), ultima(store.BIOSFailed, 23*time.Hour), false},
		"falha há um mês, ontem":        {marcada(30 * dia), ultima(store.BIOSFailed, dia), true},
		"falhou antes de ser vista":     {marcada(0), ultima(store.BIOSFailed, 10*time.Minute), true},
	} {
		if got := localAdminRevealedDue(c.vale, c.ultima, agora); got != c.quer {
			t.Errorf("revelada, %s: %v", nome, got)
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
	for id, caps := range map[string][]string{"note-a": {protocol.CapabilityLocalAdmin}, "note-b": {protocol.CapabilityLocalAdmin}, "note-antigo": nil} {
		_, _ = st.SaveInventory(ctx, id, protocol.InventoryReport{SchemaVersion: 1, Hash: id})
		if _, err := st.CheckInAll(ctx, id, store.Checkin{Capabilities: caps, At: time.Now(), State: &protocol.MachineState{CollectedAt: time.Now(), BoxKey: machinebox.EncodePublic(pub)}}); err != nil {
			t.Fatal(err)
		}
	}
	passa := func(depois time.Duration, quer int) {
		t.Helper()
		a.now = func() time.Time { return time.Now().Add(depois) }
		if n, err := a.localAdminPass(ctx); err != nil || n != quer {
			t.Errorf("%s depois: %d trocas, %v; quero %d", depois, n, err, quer)
		}
	}
	passa(72*time.Hour, 0) // ninguém fala com o servidor há 3 dias
	passa(0, 2)            // o agente anterior fica de fora
	passa(0, 0)            // já há uma em andamento em cada um
	if l, _ := st.LocalAdminPasswords(ctx, "note-a"); len(l) != 1 || l[0].CreatedBy != localAdminAuto || l[0].JobID == 0 {
		t.Errorf("%+v", l)
	}
}

// Os Macs e os computadores com Linux só entram na passada com a conta de suporte escolhida, cada sistema com a sua; trocada a conta, a
// nova vence já, e a do Windows não muda.
func TestPassadaDaSenhaDosMacsEDosLinux(t *testing.T) {
	ctx := t.Context()
	st := store.NewMemory()
	guarda, _ := machinebox.Generate()
	caixa, _ := machinebox.Generate()
	pub, _ := machinebox.Public(caixa)
	_, priv, _ := jobs.GenerateKey()
	par := parametros{LocalAdminKey: "30"}
	a := &api{store: st, logger: slog.New(slog.DiscardHandler), now: time.Now, params: par, jobKey: priv}
	WithBIOSEscrow(guarda)(a)
	for id, caps := range map[string][]string{"mac-ana": {protocol.CapabilityLocalAdminMac}, "note-rui": {protocol.CapabilityLocalAdmin}, "lin-bia": {protocol.CapabilityLocalAdminLinux}} {
		_, _ = st.SaveInventory(ctx, id, protocol.InventoryReport{SchemaVersion: 1, Hash: id})
		if _, err := st.CheckInAll(ctx, id, store.Checkin{Capabilities: caps, At: time.Now(), State: &protocol.MachineState{CollectedAt: time.Now(), BoxKey: machinebox.EncodePublic(pub)}}); err != nil {
			t.Fatal(err)
		}
	}
	// passa confere quem troca, e deixa a troca como feita há idade dias. quer: o computador e a conta dele.
	passa := func(nome string, idade int, quer map[string]string) {
		t.Helper()
		antes := map[string]int{}
		for _, id := range []string{"mac-ana", "note-rui", "lin-bia"} {
			l, _ := st.LocalAdminPasswords(ctx, id)
			antes[id] = len(l)
		}
		if n, err := a.localAdminPass(ctx); err != nil || n != len(quer) {
			t.Errorf("%s: %d trocas, %v; quero %d", nome, n, err, len(quer))
		}
		for id := range antes {
			l, _ := st.LocalAdminPasswords(ctx, id)
			conta, devia := quer[id]
			if (len(l) > antes[id]) != devia || devia && l[0].Account != conta {
				t.Fatalf("%s: %s: %d guardadas, eram %d", nome, id, len(l), antes[id])
			}
			if devia {
				if ok, err := st.SettleLocalAdmin(ctx, l[0].ID, l[0].JobID, store.BIOSActive, "", time.Now().AddDate(0, 0, -idade)); !ok || err != nil {
					t.Fatal(ok, err)
				}
			}
		}
	}
	passa("sem a conta dos Macs", 2, map[string]string{"note-rui": ""})
	par[LocalAdminMacKey] = "suporte"
	passa("com a conta", 2, map[string]string{"mac-ana": "suporte"})
	passa("no prazo", 0, nil)
	par[LocalAdminMacKey] = "ti"
	passa("outra conta", 31, map[string]string{"mac-ana": "ti"})
	passa("a do Mac venceu", 2, map[string]string{"mac-ana": "ti"})
	passa("no prazo de novo", 0, nil)
	par[LocalAdminLinuxKey] = "root"
	passa("com a conta do Linux", 31, map[string]string{"lin-bia": "root"})
	passa("a do Linux venceu", 2, map[string]string{"lin-bia": "root"})
	par[LocalAdminLinuxKey], par[LocalAdminMacKey] = "suporte", ""
	passa("outra conta no Linux, e nenhuma nos Macs", 0, map[string]string{"lin-bia": "suporte"})
	passa("no prazo, os três", 0, nil)
}

type parametros map[string]string

func (p parametros) Value(k string) string  { return p[k] }
func (parametros) Groups() []settings.Group { return nil }
func (parametros) Apply(context.Context, map[string]string, string) ([]settings.Change, error) {
	return nil, nil
}
func (parametros) Reset(context.Context, string, string) (settings.Change, bool, error) {
	return settings.Change{}, false, nil
}

// prazoFixo: o parâmetro da troca, e mais nenhum.
type prazoFixo struct {
	Settings
	dias string
}

func (p prazoFixo) Value(string) string { return p.dias }

// Quem copia o token de um instalador registra, pela internet, um Mac que não existe, com a chave de cifragem dele. A senha de hoje, que
// vale em todos os Macs de verdade, não pode ir para ele sozinha: só para o que uma pessoa marcou, e o recém-registrado vem desmarcado.
func TestSenhaDeHojeNaoVaiSozinhaParaUmMacFalso(t *testing.T) {
	ctx := t.Context()
	_, priv, _ := jobs.GenerateKey()
	guarda, _ := machinebox.Generate()
	guardaPub, _ := machinebox.Public(guarda)
	caixa, _ := machinebox.Generate()
	pub, _ := machinebox.Public(caixa)
	agora := time.Now().UTC().AddDate(0, 0, -30)
	st := store.NewMemory()
	st.SetClock(func() time.Time { return agora })
	a := &api{store: st, logger: slog.New(slog.DiscardHandler), now: func() time.Time { return agora }, jobKey: priv,
		params: parametros{LocalAdminMacKey: "suporte", LocalAdminKey: "30"}}
	WithBIOSEscrow(guarda)(a)
	env, _ := adminpw.SealShared(guardaPub, "suporte", "a de todos os Macs")
	_ = st.SetMacSupportPassword(ctx, store.MacSupportPassword{Account: "suporte", Escrow: env, EscrowKeyID: machinebox.KeyID(guardaPub), SetAt: agora, SetBy: "ana"})
	entra := func(id string, donos ...string) {
		_, _ = st.SaveInventory(ctx, id, protocol.InventoryReport{SchemaVersion: 1, Hash: id})
		if _, err := st.CheckInAll(ctx, id, store.Checkin{Capabilities: []string{protocol.CapabilityLocalAdminMac, protocol.CapabilityMacTakeOver, protocol.CapabilityJobs}, At: agora,
			State: &protocol.MachineState{CollectedAt: agora, BoxKey: machinebox.EncodePublic(pub), Mac: &protocol.MacState{Owners: donos}}}); err != nil {
			t.Fatal(err)
		}
	}
	entra("antigo", "ana.souza", "suporte")
	agora = agora.AddDate(0, 0, 29)
	entra("falso-que-diz", "suporte")
	entra("falso-que-esconde") // diz que a conta não existe nele
	entra("antigo", "ana.souza", "suporte")

	n, err := a.localAdminPass(ctx)
	if err != nil || n != 1 {
		t.Errorf("trocas sozinhas: %d %v", n, err)
	}
	for id, quer := range map[string]int{"antigo": 0, "falso-que-diz": 0, "falso-que-esconde": 1} {
		l, _ := st.Jobs(ctx, id, 10)
		if len(l) != quer {
			t.Errorf("%s: %d pedidos", id, len(l))
		}
		for _, j := range l {
			full, _, _ := st.JobForMachine(ctx, id, j.ID)
			var job jobs.Job
			_ = json.Unmarshal([]byte(full.Payload), &job)
			p, err := jobs.ParseLocalAdminParams(job.Params)
			if err != nil || len(p.Old) != 0 {
				t.Errorf("%s recebeu %d senhas de antes (%v)", id, len(p.Old), err)
			}
		}
	}
	// Na tela, quem é novo vem primeiro, e desmarcado.
	v, err := a.macSupportViewOf(ctx, true, nil)
	if err != nil || len(v.Rows) != 2 || v.News != 1 || v.Rows[0].ID != "falso-que-diz" || !v.Rows[0].New || v.Rows[1].New {
		t.Errorf("%+v %v", v, err)
	}
}
