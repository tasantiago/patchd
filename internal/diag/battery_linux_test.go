package diag

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/tasantiago/patchd/internal/protocol"
)

func TestBateriaDoSys(t *testing.T) {
	dir := t.TempDir()
	if _, err := batteryFrom(dir); !errors.Is(err, errNotHere) {
		t.Errorf("sem bateria: %v", err)
	}
	escreve(t, filepath.Join(dir, "BAT0"), map[string]string{"capacity": "77\n", "charge_full": "2000\n", "charge_full_design": "4000\n", "cycle_count": "-1\n"})
	set, err := batteryFrom(dir)
	if err != nil {
		t.Fatal(err)
	}
	var d protocol.Diagnosis
	set(&d)
	if *d.Battery != (protocol.DiagBattery{Health: 50, Charge: 77}) {
		t.Errorf("%+v", d.Battery)
	}
}

func escreve(t *testing.T, dir string, arqs map[string]string) {
	t.Helper()
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	for n, v := range arqs {
		if err := os.WriteFile(filepath.Join(dir, n), []byte(v), 0o600); err != nil {
			t.Fatal(err)
		}
	}
}
