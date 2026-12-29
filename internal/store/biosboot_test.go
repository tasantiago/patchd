package store

import (
	"context"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/protocol"
)

type contratoBoot interface {
	contratoBIOSLote
	BootFleet(ctx context.Context, capability string) (map[string]BootFleetRow, error)
	BIOSSettingNames(ctx context.Context) (map[string]int, error)
	CheckInAll(ctx context.Context, id string, c Checkin) (bool, error)
}

func testarBoot(t *testing.T, st contratoBoot) {
	ctx := context.Background()
	inv := func(id string, fw *protocol.Firmware) {
		t.Helper()
		rep := protocol.InventoryReport{SchemaVersion: 1, Hash: "h-" + id, CollectedAt: time.Now().UTC(), OS: protocol.OSInfo{Hostname: id}}
		if fw != nil {
			rep.Hardware = &protocol.Hardware{Sources: []string{}, Firmware: fw}
		}
		if _, err := st.SaveInventory(ctx, id, rep); err != nil {
			t.Fatal(err)
		}
	}
	ordem := &protocol.BootConfig{Current: "0000", Entries: []protocol.BootEntry{{ID: "0003", Name: "Pendrive", Kind: protocol.BootUSB, Off: true}, {ID: "0000", Name: "Windows", Kind: protocol.BootDisk}}}
	cfg := []protocol.BIOSSetting{{Name: "Fast Boot", Kind: protocol.BIOSKindEnum, Value: "Enable"}}
	inv("b-1", &protocol.Firmware{Mode: protocol.FirmwareUEFI, Boot: ordem, Settings: append(cfg, protocol.BIOSSetting{Name: "Asset", Kind: protocol.BIOSKindString, Value: "1"})})
	inv("b-2", &protocol.Firmware{Mode: protocol.FirmwareLegacy, Settings: cfg})
	inv("b-3", nil)
	inv("b-4", &protocol.Firmware{Mode: protocol.FirmwareUEFI, Boot: ordem, Settings: cfg})
	if _, err := st.RetireMachine(ctx, "b-4", "teste", "t"); err != nil {
		t.Fatal(err)
	}
	t0 := time.Now().UTC().Truncate(time.Second)
	if _, err := st.CheckInAll(ctx, "b-1", Checkin{AgentVersion: "v1", Capabilities: []string{"outra", "partida-v1"}, At: t0}); err != nil {
		t.Fatal(err)
	}
	for _, j := range []NewJob{{ID: 9301, MachineID: "b-1", Type: "bios_boot"}, {ID: 9302, MachineID: "b-1", Type: "bios_boot"}, {ID: 9303, MachineID: "b-1", Type: "rescan"}} {
		j.Signed, j.CreatedBy, j.NotAfter = protocol.SignedJob{Payload: "x", Signature: "x"}, "t", t0.Add(time.Hour)
		if err := st.CreateJob(ctx, j); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := st.FinishJob(ctx, 9302, "concluido", "", t0); err != nil {
		t.Fatal(err)
	}
	l, err := st.BootFleet(ctx, "partida-v1")
	if err != nil {
		t.Fatal(err)
	}
	a := l["b-1"]
	if a.Mode != protocol.FirmwareUEFI || !a.Able || a.LastJob != 9302 || a.LastState != "concluido" || a.LastFinished == nil || !a.LastFinished.Equal(t0) ||
		a.Boot == nil || a.Boot.Current != "0000" || len(a.Boot.Entries) != 2 || a.Boot.Entries[0] != ordem.Entries[0] {
		t.Errorf("b-1: %+v", a)
	}
	if b := l["b-2"]; b.Mode != protocol.FirmwareLegacy || b.Boot != nil || b.Able || b.LastJob != 0 {
		t.Errorf("b-2: %+v", b)
	}
	if c, ok := l["b-3"]; !ok || c.Boot != nil || c.Mode != "" {
		t.Errorf("b-3 (sem firmware) fica na lista: %+v %v", c, ok)
	}
	if _, ok := l["b-4"]; ok {
		t.Error("a aposentada")
	}
	n, err := st.BIOSSettingNames(ctx)
	if err != nil || n["Fast Boot"] != 2 || n["Asset"] != 1 {
		t.Errorf("nomes: %v %v", n, err)
	}
}

func TestBootMemoria(t *testing.T) { testarBoot(t, NewMemory()) }

func TestBootPostgres(t *testing.T) {
	pool := bancoDeTeste(t)
	if err := Migrate(context.Background(), pool, silencioso()); err != nil {
		t.Fatal(err)
	}
	testarBoot(t, NewPostgres(pool))
}
