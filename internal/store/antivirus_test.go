package store

import (
	"context"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/protocol"
)

func testarAlertaDoAntivirus(t *testing.T, st interface {
	SaveInventory(ctx context.Context, id string, rep protocol.InventoryReport) (bool, error)
	CheckInAll(ctx context.Context, id string, c Checkin) (bool, error)
	RetireMachine(ctx context.Context, id, reason, by string) (bool, error)
	ServiceReadings(ctx context.Context) ([]ServiceReading, error)
	SoftwareNamed(ctx context.Context, machines, pieces []string) (map[string]string, error)
	SaveAntivirusCheck(ctx context.Context, found []AntivirusFinding, fixed, out []string, now time.Time, confirm time.Duration) (int, int, error)
	AntivirusAlerts(ctx context.Context, f AntivirusFilter) ([]AntivirusAlert, error)
	AntivirusCounts(ctx context.Context) (int, int, error)
	AckAntivirusAlerts(ctx context.Context, ids []int64, by, note string, at time.Time) (int, error)
}) {
	ctx, hora := t.Context(), time.Date(2026, 12, 31, 12, 0, 0, 0, time.UTC)
	for _, id := range []string{"a", "b", "c", "d"} {
		rep := protocol.InventoryReport{SchemaVersion: 1, Hash: id, OS: protocol.OSInfo{Family: "windows"}, Software: []protocol.Software{{Name: "Editor 100% Exemplo"}}}
		if id == "b" {
			rep.Software = append(rep.Software, protocol.Software{Name: "Antivírus EXEMPLO Agent"})
		}
		if _, err := st.SaveInventory(ctx, id, rep); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := st.CheckInAll(ctx, "a", Checkin{At: hora, State: &protocol.MachineState{CollectedAt: hora, Services: &protocol.RunningServices{Family: "windows", Names: []string{"Spooler"}}}}); err != nil {
		t.Fatal(err)
	}
	l, err := st.ServiceReadings(ctx)
	if err != nil || len(l) != 4 || l[0].Services == nil || l[0].Services.Names[0] != "Spooler" || l[0].At == nil || l[1].Services != nil {
		t.Fatalf("leituras: %+v %v", l, err)
	}
	if m, err := st.SoftwareNamed(ctx, []string{"a", "b"}, []string{"exemplo agent", "0%e"}); err != nil || len(m) != 1 || m["b"] != "Antivírus EXEMPLO Agent" {
		t.Errorf("programas: %v %v", m, err)
	}
	const confirma = 30 * time.Minute
	passa := func(at time.Time, abre, fecha int, fixed, out []string, ids ...string) {
		t.Helper()
		var f []AntivirusFinding
		for _, id := range ids {
			f = append(f, AntivirusFinding{MachineID: id, Kind: AntivirusStopped, Detail: "falta A", At: at})
		}
		if o, c, err := st.SaveAntivirusCheck(ctx, f, fixed, out, at.Add(time.Minute), confirma); o != abre || c != fecha || err != nil {
			t.Fatalf("%s: abriu %d, fechou %d, %v; quero %d e %d", at.Format("15:04"), o, c, err, abre, fecha)
		}
	}
	conta := func(f AntivirusFilter, quer int) []AntivirusAlert {
		t.Helper()
		l, err := st.AntivirusAlerts(ctx, f)
		if err != nil || len(l) != quer {
			t.Fatalf("%+v: %+v %v, quero %d", f, l, err, quer)
		}
		return l
	}
	passa(hora, 0, 0, nil, nil, "a", "b", "c", "nao-existe")
	passa(hora, 0, 0, nil, nil, "a", "b", "c") // a mesma leitura de novo não confirma nada
	conta(AntivirusFilter{}, 0)
	passa(hora.Add(10*time.Minute), 0, 0, []string{"c"}, nil, "a", "b") // o c só estava ligando
	passa(hora.Add(40*time.Minute), 2, 0, nil, nil, "a", "b", "c")
	x := conta(AntivirusFilter{Open: true}, 2)[1]
	if x.MachineID != "a" || !x.Since.Equal(hora) || !x.SeenAt.Equal(hora.Add(40*time.Minute)) || x.Detail != "falta A" || x.ClosedAt != nil {
		t.Errorf("%+v", x)
	}
	if n, err := st.AckAntivirusAlerts(ctx, []int64{x.ID, 999}, "ana", "chamado 4700", hora.Add(time.Hour)); n != 1 || err != nil {
		t.Fatal(n, err)
	}
	if n, _ := st.AckAntivirusAlerts(ctx, []int64{x.ID}, "bia", "", hora.Add(time.Hour)); n != 0 {
		t.Error("reconheceu de novo")
	}
	if o, u, err := st.AntivirusCounts(ctx); o != 2 || u != 1 || err != nil {
		t.Error(o, u, err)
	}
	passa(hora.Add(2*time.Hour), 0, 0, nil, nil) // sem leitura de ninguém: tudo fica como estava
	conta(AntivirusFilter{Open: true}, 2)
	passa(hora.Add(3*time.Hour), 0, 2, []string{"a"}, []string{"b"})
	conta(AntivirusFilter{Open: true}, 0)
	for _, x := range conta(AntivirusFilter{ClosedSince: hora.Add(3 * time.Hour)}, 2) {
		if x.Fixed != (x.MachineID == "a") {
			t.Errorf("%+v", x)
		}
	}
	passa(hora.Add(4*time.Hour), 1, 0, nil, nil, "a", "c") // o c continuava esperando a segunda leitura
	passa(hora.Add(5*time.Hour), 1, 0, nil, nil, "a", "c")
	conta(AntivirusFilter{Open: true}, 2)
	if _, err := st.RetireMachine(ctx, "c", "teste", "ana"); err != nil {
		t.Fatal(err)
	}
	conta(AntivirusFilter{Open: true}, 1)
	passa(hora.Add(6*time.Hour), 0, 1, nil, nil, "a")
	passa(hora.Add(91*24*time.Hour+6*time.Hour), 0, 0, nil, nil, "a") // os fechados saem depois de 90 dias
	conta(AntivirusFilter{}, 1)
}

func TestAlertaDoAntivirusMemoria(t *testing.T) { testarAlertaDoAntivirus(t, NewMemory()) }

func TestAlertaDoAntivirusPostgres(t *testing.T) {
	pool := bancoDeTeste(t)
	if err := Migrate(t.Context(), pool, silencioso()); err != nil {
		t.Fatal(err)
	}
	testarAlertaDoAntivirus(t, NewPostgres(pool))
}
