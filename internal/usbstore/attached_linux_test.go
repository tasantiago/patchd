package usbstore

import (
	"os"
	"path/filepath"
	"testing"
)

func TestSysfsDoLinux(t *testing.T) {
	sys := t.TempDir()
	poe := func(dir string, campos map[string]string) {
		t.Helper()
		for k, v := range campos {
			p := filepath.Join(sys, dir, k)
			if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(p, []byte(v+"\n"), 0o600); err != nil {
				t.Fatal(err)
			}
		}
	}
	bloco := func(nome, dir string) {
		t.Helper()
		_ = os.MkdirAll(filepath.Join(sys, "block"), 0o700)
		if err := os.Symlink(filepath.Join(sys, dir), filepath.Join(sys, "block", nome)); err != nil {
			t.Fatal(err)
		}
	}
	const usb = "devices/pci0000:00/usb1/1-2"
	poe(usb, map[string]string{"idVendor": "0951", "serial": "E0D55EA5", "manufacturer": "Kingston", "product": "DataTraveler"})
	poe(usb+"/1-2:1.0/host2/block/sdb", map[string]string{"size": "60530688", "device/vendor": "Kingston ", "device/model": "DataTraveler 3.0"})
	poe("devices/pci0000:00/usb1/1-3", map[string]string{"idVendor": "0bda", "manufacturer": "Generico", "product": "Disco"})
	poe("devices/pci0000:00/usb1/1-3/host3/block/sdc", map[string]string{"size": "2048"})
	poe("devices/pci0000:00/usb1/1-3/host3/block/sdd", map[string]string{"size": "0", "device/model": "vazio"})
	poe("devices/pci0000:00/ata1/block/sda", map[string]string{"size": "99", "device/model": "interno"})
	bloco("sdb", usb+"/1-2:1.0/host2/block/sdb")
	bloco("sdc", "devices/pci0000:00/usb1/1-3/host3/block/sdc")
	bloco("sdd", "devices/pci0000:00/usb1/1-3/host3/block/sdd")
	bloco("sda", "devices/pci0000:00/ata1/block/sda")
	bloco("sde", "devices/sumiu")
	l, err := attachedIn(sys)
	if err != nil || len(l) != 2 || l[0] != (Device{"Kingston DataTraveler 3.0", "E0D55EA5", 60530688 * 512}) || l[1] != (Device{"Generico Disco", "", 2048 * 512}) {
		t.Errorf("%+v %v", l, err)
	}
	if l, err := attachedIn(filepath.Join(sys, "nada")); err != nil || l != nil {
		t.Errorf("sem sysfs: %+v %v", l, err)
	}
}
