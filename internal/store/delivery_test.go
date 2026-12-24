package store

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/jobs"
	"github.com/tasantiago/patchd/internal/protocol"
)

type contratoEntrega interface {
	contratoAprovacao
	contratoAprovacaoTerceiros
	SaveInventory(ctx context.Context, id string, r protocol.InventoryReport) (bool, error)
	NextJobID(ctx context.Context) (int64, error)
	CreateJob(ctx context.Context, j NewJob) error
	FinishJob(ctx context.Context, id int64, state, detail string, at time.Time) (bool, error)
	MarkJobsUnblocked(ctx context.Context, machineID string, ids []int64, at time.Time) (int, error)
	JobForMachine(ctx context.Context, machineID string, id int64) (JobRow, bool, error)
	DeliveryJobs(ctx context.Context, machineID string, types []string, since, now time.Time) ([]DeliveryJob, error)
	DeliveryResults(ctx context.Context, types []string, since time.Time, limit int) ([]DeliveryJob, error)
	FleetDeliveryJobs(ctx context.Context, typ, mark string, since time.Time, limit int) ([]DeliveryJob, error)
	SetPatchDelivery(ctx context.Context, list []PatchApproval, since *time.Time, again bool) (int, error)
	SetThirdPartyDelivery(ctx context.Context, app, version string, since *time.Time, again bool) (bool, error)
	StopPatchDelivery(ctx context.Context, list []PatchApproval, stop *DeliveryStop) error
	StopThirdPartyDelivery(ctx context.Context, a ThirdPartyApproval, stop *DeliveryStop) error
	CancelDeliveryJobs(ctx context.Context, types []string, app string, now time.Time) (int, error)
}

// testarParada: a entrega que parou sozinha fica gravada na aprovação, até alguém retomar ou parar.
func testarParada(t *testing.T, st contratoEntrega) {
	ctx := context.Background()
	desde := time.Now().UTC().Truncate(time.Microsecond).Add(-time.Hour)
	depois := desde.Add(time.Minute)
	parou := &DeliveryStop{Failed: 5, Total: 7, Reason: `sem espaço em "/var"`}
	falha := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	_, err := st.ApprovePatches(ctx, []PatchApproval{{Item: "nano", FixedIn: "7.2", ApprovedBy: "ana", DeliverSince: &desde}, {Item: "less", FixedIn: "590", ApprovedBy: "ana", DeliverSince: &desde}, {Item: "wget", FixedIn: "1.21", ApprovedBy: "ana"}})
	falha(err)
	_, err = st.ApproveThirdParty(ctx, ThirdPartyApproval{AppID: "vlc", Version: "3.0.21", ApprovedBy: "ana", DeliverSince: &desde})
	falha(err)
	correcao := func(item string) (a PatchApproval) {
		t.Helper()
		l, err := st.PatchApprovals(ctx)
		falha(err)
		for _, x := range l {
			if x.Item == item {
				a = x
			}
		}
		return a
	}
	programa := func() ThirdPartyApproval {
		t.Helper()
		l, err := st.ThirdPartyApprovals(ctx)
		falha(err)
		for _, x := range l {
			if x.AppID == "vlc" {
				return x
			}
		}
		t.Fatal("sem o programa")
		return ThirdPartyApproval{}
	}
	falha(st.StopPatchDelivery(ctx, []PatchApproval{correcao("nano"), correcao("wget")}, parou))
	if n, l, w := correcao("nano").Stop, correcao("less").Stop, correcao("wget").Stop; n == nil || *n != *parou || l != nil || w != nil {
		t.Errorf("parou só a que estava ligada: %+v %+v %+v", n, l, w)
	}
	falha(st.StopThirdPartyDelivery(ctx, programa(), parou))
	if s := programa().Stop; s == nil || *s != *parou {
		t.Errorf("programa: %+v", s)
	}
	// Alguém retomou enquanto se olhavam os resultados: vale o que a pessoa fez.
	vista, visto := correcao("nano"), programa()
	n, err := st.SetPatchDelivery(ctx, []PatchApproval{vista}, &depois, true)
	falha(err)
	ok, err := st.SetThirdPartyDelivery(ctx, "vlc", "3.0.21", &depois, true)
	falha(err)
	if n != 1 || !ok || correcao("nano").Stop != nil || programa().Stop != nil {
		t.Errorf("retomar desfaz: %d %t %+v %+v", n, ok, correcao("nano").Stop, programa().Stop)
	}
	falha(st.StopPatchDelivery(ctx, []PatchApproval{vista}, parou))
	falha(st.StopThirdPartyDelivery(ctx, visto, parou))
	if correcao("nano").Stop != nil || programa().Stop != nil {
		t.Error("a parada de antes passou por cima da retomada")
	}
	// Desfeita pelos resultados, e desligada por alguém.
	falha(st.StopPatchDelivery(ctx, []PatchApproval{correcao("nano")}, parou))
	falha(st.StopPatchDelivery(ctx, []PatchApproval{correcao("nano")}, nil))
	if correcao("nano").Stop != nil {
		t.Error("não desfez")
	}
	falha(st.StopPatchDelivery(ctx, []PatchApproval{correcao("less")}, parou))
	if n, _ := st.SetPatchDelivery(ctx, []PatchApproval{{Item: "less", FixedIn: "590"}}, nil, false); n != 1 || correcao("less").Stop != nil || correcao("less").DeliverSince != nil {
		t.Errorf("parar: %d %+v", n, correcao("less"))
	}
	falha(st.StopThirdPartyDelivery(ctx, programa(), parou))
	falha(st.StopThirdPartyDelivery(ctx, programa(), nil))
	if programa().Stop != nil {
		t.Error("programa: não desfez")
	}
}

// A entrega automática, igual na memória e no PostgreSQL.
func testarEntrega(t *testing.T, st contratoEntrega) {
	ctx := context.Background()
	agora := time.Now().UTC().Truncate(time.Microsecond)
	antes, desde := agora.Add(-time.Hour), agora.Add(-time.Minute)

	// As aprovações: cada uma com a sua escolha, uma a uma e em lote.
	if ok, err := st.ApprovePatch(ctx, PatchApproval{Item: "curl", FixedIn: "8.5", ApprovedBy: "ana", DeliverSince: &antes}); !ok || err != nil {
		t.Fatal(ok, err)
	}
	if l, err := st.ApprovePatches(ctx, []PatchApproval{{Item: "bash", FixedIn: "5.2", ApprovedBy: "ana"}, {Item: "vim", FixedIn: "9.1", ApprovedBy: "ana", DeliverSince: &antes}}); err != nil || len(l) != 2 {
		t.Fatal(l, err)
	}
	desdeQuando := func() map[string]*time.Time {
		t.Helper()
		l, err := st.PatchApprovals(ctx)
		if err != nil {
			t.Fatal(err)
		}
		m := map[string]*time.Time{}
		for _, a := range l {
			m[a.Item] = a.DeliverSince
		}
		return m
	}
	if m := desdeQuando(); m["curl"] == nil || !m["curl"].Equal(antes) || m["bash"] != nil || m["vim"] == nil {
		t.Fatalf("gravadas: %+v", m)
	}
	todas := []PatchApproval{{Item: "curl", FixedIn: "8.5"}, {Item: "bash", FixedIn: "5.2"}, {Item: "curl", FixedIn: "outra"}}
	if n, err := st.SetPatchDelivery(ctx, todas, &desde, false); n != 1 || err != nil { // a ligada fica com a data dela
		t.Errorf("ligar: %d %v", n, err)
	}
	if m := desdeQuando(); !m["curl"].Equal(antes) || m["bash"] == nil || !m["bash"].Equal(desde) {
		t.Errorf("ligadas: %+v", m)
	}
	if n, _ := st.SetPatchDelivery(ctx, todas[:1], &desde, true); n != 1 || !desdeQuando()["curl"].Equal(desde) {
		t.Errorf("retomar: %d", n)
	}
	if n, _ := st.SetPatchDelivery(ctx, todas, nil, false); n != 2 || desdeQuando()["bash"] != nil {
		t.Errorf("parar: %d", n)
	}
	_, _ = st.ApproveThirdParty(ctx, ThirdPartyApproval{AppID: "7zip", Version: "26.04", ApprovedBy: "ana", DeliverSince: &antes})
	if l, _ := st.ThirdPartyApprovals(ctx); len(l) != 1 || l[0].DeliverSince == nil || !l[0].DeliverSince.Equal(antes) {
		t.Errorf("programa: %+v", l)
	}
	for _, c := range []struct {
		since *time.Time
		again bool
		muda  bool
	}{{&desde, false, false}, {&desde, true, true}, {nil, false, true}, {nil, false, false}, {&desde, false, true}} {
		if ok, err := st.SetThirdPartyDelivery(ctx, "7zip", "26.04", c.since, c.again); ok != c.muda || err != nil {
			t.Errorf("%+v: %t %v", c, ok, err)
		}
	}

	// Os jobs.
	for _, id := range []string{"m1", "m2"} {
		if _, err := st.SaveInventory(ctx, id, protocol.InventoryReport{SchemaVersion: 1, Hash: id}); err != nil {
			t.Fatal(err)
		}
	}
	cria := func(maq, tipo, autor, app string, prazo time.Time) int64 {
		t.Helper()
		id, err := st.NextJobID(ctx)
		if err != nil {
			t.Fatal(err)
		}
		params, _ := json.Marshal(map[string]string{"app": app})
		payload, _ := json.Marshal(jobs.Job{ID: id, MachineID: maq, Type: tipo, Params: params})
		if err := st.CreateJob(ctx, NewJob{ID: id, MachineID: maq, Type: tipo, Signed: protocol.SignedJob{Payload: string(payload), Signature: "x"}, CreatedBy: autor, NotAfter: prazo}); err != nil {
			t.Fatal(err)
		}
		return id
	}
	amanha := agora.Add(24 * time.Hour)
	doPainel := cria("m1", jobs.TypeUpdate, "rui.lima", "", amanha)
	encerrado := cria("m1", jobs.TypeUpdate, "rui.lima", "", amanha)
	_, _ = st.FinishJob(ctx, encerrado, jobs.StateDone, "ok", agora)
	falhou := cria("m1", jobs.TypeUpdate, DeliveryAuthor, "", amanha)
	_, _ = st.FinishJob(ctx, falhou, jobs.StateFailed, "sem rede", agora)
	venceu := cria("m1", jobs.TypeWinUpdate, DeliveryAuthor, "", agora.Add(-time.Second))
	chrome := cria("m2", jobs.TypeThirdParty, DeliveryAuthor, "google-chrome", amanha)
	zip := cria("m2", jobs.TypeThirdParty, DeliveryAuthor, "7zip", amanha)
	l, err := st.DeliveryJobs(ctx, "m1", []string{jobs.TypeUpdate, jobs.TypeWinUpdate}, antes, agora)
	if err != nil || len(l) != 3 || l[0].ID != venceu || l[0].State != jobs.StateExpired || l[1].ID != falhou || l[1].Detail != "sem rede" || l[1].FinishedAt == nil || l[2].ID != doPainel || l[1].Payload == "" {
		t.Fatalf("de um computador: %+v %v", l, err)
	}
	if l, _ := st.DeliveryJobs(ctx, "m1", []string{jobs.TypeUpdate}, agora.Add(time.Hour), agora); len(l) != 1 || l[0].ID != doPainel {
		t.Errorf("os da entrega são só os de depois da data; os em aberto, todos: %+v", l)
	}
	if l, err := st.DeliveryResults(ctx, []string{jobs.TypeUpdate, jobs.TypeWinUpdate}, antes, 10); err != nil || len(l) != 1 || l[0].ID != falhou {
		t.Errorf("resultados: %+v %v", l, err)
	}
	if l, err := st.FleetDeliveryJobs(ctx, jobs.TypeThirdParty, "", antes, 1); err != nil || len(l) != 1 || l[0].ID != zip || l[0].MachineID != "m2" {
		t.Errorf("do parque, os mais novos: %+v %v", l, err)
	}
	if l, err := st.FleetDeliveryJobs(ctx, jobs.TypeThirdParty, "google-chrome", antes, 10); err != nil || len(l) != 1 || l[0].ID != chrome {
		t.Errorf("do parque, os de um programa: %+v %v", l, err)
	}
	// A aprovação do 7-Zip mudou: só o dele é cancelado, e o motivo diz que não foi alguém.
	if n, err := st.CancelDeliveryJobs(ctx, []string{jobs.TypeThirdParty}, "7zip", agora); n != 1 || err != nil {
		t.Errorf("cancelar: %d %v", n, err)
	}
	if j, _, _ := st.JobForMachine(ctx, "m2", zip); j.State != jobs.StateCanceled || j.Detail != DeliveryChanged {
		t.Errorf("cancelado: %+v", j)
	}
	if j, _, _ := st.JobForMachine(ctx, "m2", chrome); j.State != jobs.StatePending {
		t.Errorf("o outro programa: %+v", j)
	}
	if n, _ := st.CancelDeliveryJobs(ctx, []string{jobs.TypeUpdate}, "", agora); n != 0 {
		t.Errorf("cancelou o que alguém pediu: %d", n)
	}
	// O que segurava o adiado acabou: a hora vem junto.
	_, _ = st.FinishJob(ctx, chrome, jobs.StatePostponed, "programa aberto", agora)
	if n, err := st.MarkJobsUnblocked(ctx, "m2", []int64{chrome}, agora); n != 1 || err != nil {
		t.Fatal(n, err)
	}
	if l, _ := st.DeliveryJobs(ctx, "m2", []string{jobs.TypeThirdParty}, antes, agora); len(l) != 2 || l[1].ID != chrome || l[1].Unblocked == nil || !l[1].Unblocked.Equal(agora) {
		t.Errorf("liberado: %+v", l)
	}
}

func TestEntregaMemoria(t *testing.T) {
	testarEntrega(t, NewMemory())
	testarParada(t, NewMemory())
}

func TestEntregaPostgres(t *testing.T) {
	pool := bancoDeTeste(t)
	if err := Migrate(context.Background(), pool, silencioso()); err != nil {
		t.Fatal(err)
	}
	st := NewPostgres(pool)
	testarEntrega(t, st)
	testarParada(t, st)
	// Uma máquina só, sem trazer o parque; a aposentada e a que não existe não vêm.
	ctx := context.Background()
	if m, ok, err := st.Machine(ctx, "m1"); err != nil || !ok || m.ID != "m1" || m.InventoryHash != "m1" {
		t.Errorf("m1: %+v %t %v", m, ok, err)
	}
	if ok, err := st.RetireMachine(ctx, "m2", "trocada", "ana"); !ok || err != nil {
		t.Fatal(ok, err)
	}
	for _, id := range []string{"m2", "m9"} {
		if _, ok, err := st.Machine(ctx, id); ok || err != nil {
			t.Errorf("%s: %t %v", id, ok, err)
		}
	}
}
