package lostfile

import "testing"

// O arquivo do pen drive tirado não "foi apagado".
func TestPenDriveTirado(t *testing.T) {
	for path, quer := range map[string]bool{"/media/patchd-teste/PEN/ata.odt": true, "/run/media/patchd-teste/PEN/2026/ata.odt": true, "/media/ata.odt": false, "/media/ana/ata.odt": false, "/home/ana/ata.odt": false} {
		if got := unplugged(path, nil); got != quer {
			t.Errorf("%s: %v", path, got)
		}
	}
}
