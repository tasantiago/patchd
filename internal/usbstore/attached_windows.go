package usbstore

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"strconv"

	"golang.org/x/sys/windows/registry"
)

const controlSet = `SYSTEM\CurrentControlSet\`

// attached lê do Registro os discos que o Windows está usando agora: o driver de disco e o do USB rápido
// (UAS) mantêm a lista dos aparelhos deles. Nenhum aparelho é aberto.
func attached(context.Context) ([]Device, error) {
	return attachedIn(registry.LOCAL_MACHINE, controlSet)
}

func attachedIn(root registry.Key, base string) (out []Device, err error) {
	disks, err := instances(root, base+`Services\disk\Enum`)
	if err != nil {
		return nil, err
	}
	for _, path := range disks {
		enum, model, serial, ok := splitInstance(path)
		if !ok || enum != "USBSTOR" {
			continue
		}
		d := Device{Name: friendly(text(root, base+`Enum\`+path, "FriendlyName")), Serial: serial}
		if d.Name == "" {
			d.Name = modelName(model)
		}
		if !cardReader(d.Name) {
			out = append(out, d)
		}
	}
	// O disco externo rápido (UAS) aparece no driver de disco como SCSI, sem dizer que é USB. O número de
	// série está no driver dele.
	fast, err := instances(root, base+`Services\UASPStor\Enum`)
	if err != nil {
		return nil, err
	}
	for _, path := range fast {
		if _, model, serial, ok := splitInstance(path); ok {
			out = append(out, Device{Name: "Disco USB (" + model + ")", Serial: serial})
		}
	}
	return out, nil
}

// instances: os aparelhos que um driver está usando. A chave só existe com algum.
func instances(root registry.Key, path string) ([]string, error) {
	k, err := registry.OpenKey(root, path, registry.QUERY_VALUE)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	defer k.Close()
	n, _, err := k.GetIntegerValue("Count")
	if err != nil {
		return nil, nil // sem a contagem, sem aparelhos
	}
	var out []string
	for i := range min(n, 256) {
		if s, _, err := k.GetStringValue(strconv.FormatUint(i, 10)); err == nil && s != "" {
			out = append(out, s)
		}
	}
	return out, nil
}

func text(root registry.Key, path, name string) string {
	k, err := registry.OpenKey(root, path, registry.QUERY_VALUE)
	if err != nil {
		return ""
	}
	defer k.Close()
	s, _, _ := k.GetStringValue(name)
	return s
}
