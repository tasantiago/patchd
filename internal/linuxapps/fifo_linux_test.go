package linuxapps

import (
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"
)

// A pasta é da pessoa, e quem lê é o agente, como root. Um cano (mkfifo) no lugar da ficha faria a leitura esperar para sempre, e com ela o
// inventário e o resto do agente.
func TestCanoNoLugarDaFichaNaoPrendeOAgente(t *testing.T) {
	home, id := t.TempDir(), "org.exemplo.App"
	share := filepath.Join(home, userFlatpaks, id, "current/active/files/share/metainfo")
	menu := filepath.Join(home, userFlatpaks, id, "current/active/export/share/applications")
	for _, d := range []string{share, menu} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	for _, f := range []string{filepath.Join(share, id+".metainfo.xml"), filepath.Join(menu, id+".desktop")} {
		if err := syscall.Mkfifo(f, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	done := make(chan []Flatpak, 1)
	go func() { done <- UserFlatpaks(home, "ana.souza") }()
	select {
	case l := <-done:
		if len(l) != 1 || l[0].Name != id {
			t.Errorf("%+v", l)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("a leitura ficou presa no cano")
	}
}
