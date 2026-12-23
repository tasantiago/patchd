package screens

import (
	"os"
	"testing"
	"unsafe"

	"golang.org/x/sys/windows"
)

// No Windows de verdade do CI, se a placa dele deixar: vira a tela, lê e desvira.
func TestDesviraDeVerdade(t *testing.T) {
	if os.Getenv("PATCHD_TEST_CORRECOES") != "1" {
		t.Skip("muda a tela: só no CI")
	}
	s, err := Read(t.Context())
	if err != nil || len(s.Screens) == 0 || s.Screens[0].Device == "" {
		t.Skipf("sem tela: %+v %v", s, err)
	}
	device := s.Screens[0].Device
	m, err := settingsOf(device)
	if err != nil {
		t.Fatal(err)
	}
	name, _ := windows.UTF16PtrFromString(devicePrefix + device)
	m.Turn, m.Fields = 2, changesTurn|changesSize
	if r, _, _ := procChange.Call(uintptr(unsafe.Pointer(name)), uintptr(unsafe.Pointer(&m)), 0, 0, 0); r != 0 {
		t.Skipf("esta placa não vira a tela: %d", int32(r))
	}
	if s, _ := Read(t.Context()); s.Screens[0].Turned != 180 {
		t.Errorf("virada, e a leitura não vê: %+v", s.Screens)
	}
	if err := Upright(t.Context(), device); err != nil {
		t.Errorf("desvirar: %v", err)
	}
	if s, _ := Read(t.Context()); s.Screens[0].Turned != 0 {
		t.Errorf("continua virada: %+v", s.Screens)
	}
}
