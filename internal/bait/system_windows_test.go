package bait

import (
	"path/filepath"
	"testing"

	"golang.org/x/sys/windows"
)

var ataquesDoSistema = map[string]func(pasta string){}

// A pasta nasce escondida, e o Windows informa quanto este processo já gravou.
func TestIscaNoWindows(t *testing.T) {
	casa := t.TempDir()
	b := nova(t, t.TempDir(), casa)
	b.SetPolicy(ligada)
	b.passa(t, 0)
	p, _ := windows.UTF16PtrFromString(filepath.Join(casa, Folder))
	if a, err := windows.GetFileAttributes(p); err != nil || a&windows.FILE_ATTRIBUTE_HIDDEN == 0 {
		t.Errorf("atributos %x %v", a, err)
	}
	if w := writes(); w[windows.GetCurrentProcessId()].bytes == 0 {
		t.Errorf("sem a medida deste processo (%d lidos)", len(w))
	}
}
