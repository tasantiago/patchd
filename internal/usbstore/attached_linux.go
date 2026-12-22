package usbstore

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

func attached(context.Context) ([]Device, error) { return attachedIn("/sys") }

// attachedIn lê os discos do sysfs cujo caminho passa por um USB. O que está sem mídia (o leitor de
// cartão vazio) tem tamanho zero e fica de fora.
func attachedIn(sys string) (out []Device, err error) {
	disks, err := os.ReadDir(filepath.Join(sys, "block"))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil // contêiner, ou um sistema sem discos
	}
	if err != nil {
		return nil, err
	}
	for _, e := range disks {
		dir, err := filepath.EvalSymlinks(filepath.Join(sys, "block", e.Name()))
		if err != nil || !strings.Contains(dir, "/usb") {
			continue // tirado agora há pouco, ou não é USB
		}
		sectors, _ := strconv.ParseUint(line(dir, "size"), 10, 64)
		if sectors == 0 {
			continue
		}
		d := Device{Name: strings.TrimSpace(line(dir, "device/vendor") + " " + line(dir, "device/model")), Bytes: sectors * 512}
		// O número de série é do aparelho USB, acima do disco.
		for up := filepath.Dir(dir); strings.Contains(up, "/usb"); up = filepath.Dir(up) {
			if line(up, "idVendor") == "" {
				continue
			}
			d.Serial = line(up, "serial")
			if d.Name == "" {
				d.Name = strings.TrimSpace(line(up, "manufacturer") + " " + line(up, "product"))
			}
			break
		}
		if !cardReader(d.Name) {
			out = append(out, d)
		}
	}
	return out, nil
}

func line(dir, name string) string {
	b, err := os.ReadFile(filepath.Join(dir, name))
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(b))
}
