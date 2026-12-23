package pendrive

import (
	"encoding/binary"
	"testing"
)

// descritor monta o STORAGE_DEVICE_DESCRIPTOR do Windows.
func descritor(bus uint32, fabricante, modelo string) []byte {
	b := make([]byte, 36)
	if fabricante != "" {
		binary.LittleEndian.PutUint32(b[12:], uint32(len(b)))
		b = append(b, fabricante+"\x00"...)
	}
	binary.LittleEndian.PutUint32(b[16:], uint32(len(b)))
	b = append(b, modelo+"\x00"...)
	binary.LittleEndian.PutUint32(b[28:], bus)
	return b
}

func TestDescritorDoWindows(t *testing.T) {
	if bus, name := describe(descritor(7, "Kingston", "DataTraveler 3.0")); bus != 7 || name != "Kingston DataTraveler 3.0" {
		t.Errorf("%d %q", bus, name)
	}
	if bus, name := describe(descritor(11, "", "SSD ")); bus != 11 || name != "SSD" {
		t.Errorf("%d %q", bus, name)
	}
	cortado := descritor(7, "Kingston", "x")
	binary.LittleEndian.PutUint32(cortado[16:], 9999)
	if _, name := describe(cortado); name != "Kingston" {
		t.Errorf("fora do que veio: %q", name)
	}
	if bus, name := describe([]byte{1, 2, 3}); bus != 0 || name != "" {
		t.Errorf("curto: %d %q", bus, name)
	}
}

// Neste computador: lê de verdade, sem mudar nada.
func TestPenDrivesDeVerdade(t *testing.T) {
	s := Read(t.Context())
	t.Logf("%+v", s)
	for _, d := range s.Drives {
		if d.Name == "" || len(s.Drives) > maxDrives {
			t.Errorf("%+v", d)
		}
	}
}
