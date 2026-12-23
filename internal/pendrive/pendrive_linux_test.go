package pendrive

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

func arquivo(t *testing.T, path, texto string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(texto+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestPenDrivesDoLinux(t *testing.T) {
	sys, etc := t.TempDir(), t.TempDir()
	disco := func(nome, lugar, tamanho, modelo string, partes ...string) {
		dir := filepath.Join(sys, "devices", lugar, "block", nome)
		arquivo(t, filepath.Join(dir, "size"), tamanho)
		arquivo(t, filepath.Join(dir, "dev"), "8:"+fmt.Sprint(16*(int(nome[2])-'a')))
		arquivo(t, filepath.Join(dir, "device", "vendor"), "Kingston")
		arquivo(t, filepath.Join(dir, "device", "model"), modelo)
		for i, p := range partes {
			arquivo(t, filepath.Join(dir, p, "partition"), fmt.Sprint(i+1))
			arquivo(t, filepath.Join(dir, p, "dev"), fmt.Sprintf("8:%d", 16*(int(nome[2])-'a')+i+1))
		}
		_ = os.MkdirAll(filepath.Join(sys, "block"), 0o700)
		if err := os.Symlink(dir, filepath.Join(sys, "block", nome)); err != nil {
			t.Fatal(err)
		}
	}
	disco("sda", "pci/ata1", "1000", "SSD", "sda1")
	disco("sdb", "pci/usb1/1-1", "1000", "DataTraveler", "sdb1")
	disco("sdc", "pci/usb1/1-2", "1000", "Sem pasta", "sdc1", "sdc2")
	disco("sdd", "pci/usb1/1-3", "0", "Leitora vazia")
	mounts := filepath.Join(etc, "mountinfo")
	arquivo(t, mounts, "25 1 8:1 / / rw - ext4 /dev/sda1 rw\n90 25 8:17 / /media/ana/MEU\\040PEN rw - vfat /dev/sdb1 rw")
	s := readFrom(sys, mounts, etc)
	if got := fmt.Sprintf("%v %v %+v", s.Read, s.Blocked, s.Drives); got != "true false [{Name:Kingston DataTraveler At:/media/ana/MEU PEN Trouble:} {Name:Kingston Sem pasta At: Trouble:fechado}]" {
		t.Error(got)
	}
	for texto, quer := range map[string]bool{"blacklist usb-storage": true, "install usb_storage /bin/true": true, "  install usb-storage /usr/bin/false # CIS": true, "# blacklist usb-storage": false, "blacklist usb-storage-extra": false, "options usb-storage delay_use=1": false} {
		arquivo(t, filepath.Join(etc, "x.conf"), texto)
		if s := readFrom(sys, mounts, etc); s.Blocked != quer {
			t.Errorf("%q: %v", texto, s.Blocked)
		}
	}
	if s := readFrom(filepath.Join(sys, "nada"), mounts, etc); s.Read {
		t.Error("sem /sys não se sabe")
	}
}
