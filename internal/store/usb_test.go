package store

import (
	"context"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/protocol"
)

type contratoUSB interface {
	SaveUSBDevices(ctx context.Context, machineID string, l []protocol.USBDevice) error
	USBDevices(ctx context.Context, f USBFilter) ([]USBDevice, error)
	MergeMachines(ctx context.Context, source, target, reason string, e AuditEvent) error
}

func testarUSB(t *testing.T, st contratoUSB, registra func(id string)) {
	ctx := context.Background()
	agora := time.Now().UTC().Truncate(time.Second)
	registra("note-a")
	registra("note-b")
	d := func(nome, serie string, bytes uint64, de, ate time.Duration) protocol.USBDevice {
		return protocol.USBDevice{Name: nome, Serial: serie, Bytes: bytes, FirstAt: agora.Add(de), LastAt: agora.Add(ate)}
	}
	salva := func(id string, l ...protocol.USBDevice) {
		t.Helper()
		if err := st.SaveUSBDevices(ctx, id, l); err != nil {
			t.Fatal(err)
		}
	}
	salva("note-a")
	salva("note-a", d("Kingston", "ABC", 1<<34, -2*time.Hour, -time.Hour), d("Sem\x00 série", "", 1<<63, -time.Hour, -time.Hour))
	salva("note-a", d("Kingston", "ABC", 0, -time.Hour, 0)) // o agente repete; sem o tamanho desta vez
	salva("note-b", d("Kingston", "ABC", 1<<34, -5*time.Hour, -3*time.Hour))
	l, err := st.USBDevices(ctx, USBFilter{MachineID: "note-a"})
	if err != nil || len(l) != 2 || l[0].Serial != "ABC" || l[0].Bytes != 1<<34 || !l[0].FirstAt.Equal(agora.Add(-2*time.Hour)) || !l[0].LastAt.Equal(agora) || l[1].Bytes != 0 || l[1].Name != "Sem\ufffd série" {
		t.Fatalf("%+v %v", l, err)
	}
	if l, _ := st.USBDevices(ctx, USBFilter{}); len(l) != 3 || l[2].MachineID != "note-b" {
		t.Errorf("o parque: %+v", l)
	}
	if l, _ := st.USBDevices(ctx, USBFilter{Since: agora.Add(-2 * time.Hour), Limit: 1}); len(l) != 1 {
		t.Errorf("desde e limite: %+v", l)
	}
	if err := st.MergeMachines(ctx, "note-b", "note-a", "o mesmo equipamento", AuditEvent{Username: "ana", At: agora}); err != nil {
		t.Fatal(err)
	}
	if l, _ := st.USBDevices(ctx, USBFilter{MachineID: "note-b"}); len(l) != 0 {
		t.Errorf("ficou no registro incorporado: %+v", l)
	}
	if l, _ := st.USBDevices(ctx, USBFilter{MachineID: "note-a"}); len(l) != 2 || !l[0].FirstAt.Equal(agora.Add(-5*time.Hour)) || !l[0].LastAt.Equal(agora) {
		t.Errorf("depois da mescla: %+v", l)
	}
}

func TestPenDrivesMemoria(t *testing.T) {
	st := NewMemory()
	testarUSB(t, st, registraMaquinas(t, st))
}

func TestPenDrivesPostgres(t *testing.T) {
	pool := bancoDeTeste(t)
	if err := Migrate(t.Context(), pool, silencioso()); err != nil {
		t.Fatal(err)
	}
	st := NewPostgres(pool)
	testarUSB(t, st, registraMaquinas(t, st))
	if _, err := st.Prune(t.Context(), Retention{History: 90 * 24 * time.Hour, Jobs: 100 * 24 * time.Hour}, time.Now().Add(200*24*time.Hour), false); err != nil {
		t.Fatal(err)
	}
	if l, _ := st.USBDevices(t.Context(), USBFilter{}); len(l) != 0 {
		t.Errorf("retenção: %+v", l)
	}
}
