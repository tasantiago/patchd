package screens

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestTelasDoLinux(t *testing.T) {
	dir := t.TempDir()
	saida := func(nome, status, enabled string, edid []byte) {
		d := filepath.Join(dir, nome)
		if err := os.MkdirAll(d, 0o700); err != nil {
			t.Fatal(err)
		}
		for f, v := range map[string][]byte{"status": []byte(status + "\n"), "enabled": []byte(enabled + "\n"), "edid": edid} {
			if err := os.WriteFile(filepath.Join(d, f), v, 0o600); err != nil {
				t.Fatal(err)
			}
		}
	}
	saida("card1-eDP-1", "connected", "enabled", nil)
	saida("card1-HDMI-A-1", "connected", "disabled", edid("EPSON PJ"))
	saida("card1-DP-1", "disconnected", "disabled", nil)
	saida("card1-DP-2", "connected", "enabled", edid("DELL P2422H"))
	s, err := readDRM(dir)
	if g := tela(s); err != nil || g != "DELL P2422H, pelo DisplayPort ou USB-C | EPSON PJ, pelo HDMI parada |  (do notebook) []" {
		t.Errorf("%q %v", g, err)
	}
	if _, err := readDRM(t.TempDir()); !errors.Is(err, ErrUnknown) {
		t.Error(err)
	}
}
