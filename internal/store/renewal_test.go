package store

import (
	"context"
	"reflect"
	"testing"

	"github.com/tasantiago/patchd/internal/protocol"
)

// O processador e a memória do inventário atual; sem hardware ou aposentada, nada inventado.
func testarHardware(t *testing.T, st interface {
	SaveInventory(ctx context.Context, id string, r protocol.InventoryReport) (bool, error)
	RetireMachine(ctx context.Context, id, reason, by string) (bool, error)
	FleetHardware(ctx context.Context) (map[string]MachineHardware, error)
}) {
	ctx := t.Context()
	for id, hw := range map[string]*protocol.Hardware{"hw-1": {CPUModel: "Processador <1>", MemoryBytes: 17179869184}, "hw-2": {Manufacturer: "HP", Model: "HP ProDesk 600 G5", BIOSVersion: "R07 Ver. 02.19.00", BIOSDate: "20250801000000.000000+000",
		Firmware: &protocol.Firmware{Mode: "uefi", SecureBoot: new(true), SecureBootCerts: "2011", SecureBootCertsError: "0x80070013"}}, "hw-3": nil, "hw-4": {CPUModel: "X"}} {
		if _, err := st.SaveInventory(ctx, id, protocol.InventoryReport{SchemaVersion: 1, Hash: "sha256:" + id, OS: protocol.OSInfo{Hostname: id}, Hardware: hw}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := st.RetireMachine(ctx, "hw-4", "teste", "ana"); err != nil {
		t.Fatal(err)
	}
	got, err := st.FleetHardware(ctx)
	for id, h := range got { // a memória deixa de fora quem não tem hardware; o banco devolve em branco: dá no mesmo
		if h == (MachineHardware{}) {
			delete(got, id)
		}
	}
	if err != nil || !reflect.DeepEqual(got, map[string]MachineHardware{"hw-1": {CPU: "Processador <1>", Memory: 17179869184},
		"hw-2": {Manufacturer: "HP", Model: "HP ProDesk 600 G5", BIOSVersion: "R07 Ver. 02.19.00", BIOSDate: "20250801000000.000000+000", FirmwareMode: "uefi", Certs: "2011", CertsError: "0x80070013", SecureBoot: new(true)}}) {
		t.Errorf("%+v %v", got, err)
	}
}

func TestHardwareDoParqueMemoria(t *testing.T) { testarHardware(t, NewMemory()) }

func TestHardwareDoParquePostgres(t *testing.T) {
	pool := bancoDeTeste(t)
	if err := Migrate(t.Context(), pool, silencioso()); err != nil {
		t.Fatal(err)
	}
	testarHardware(t, NewPostgres(pool))
}
