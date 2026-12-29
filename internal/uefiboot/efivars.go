package uefiboot

import (
	"encoding/binary"
	"fmt"
	"os"
	"path/filepath"
)

// EfivarsDir é onde o Linux mostra as variáveis da placa: um arquivo por variável, com 4 bytes de atributos antes do valor.
const EfivarsDir = "/sys/firmware/efi/efivars"

// Efivars são as variáveis da placa vistas pelo Linux.
type Efivars struct{ Dir string }

func (e Efivars) path(name string) string { return filepath.Join(e.Dir, name+"-"+GUID) }

func (e Efivars) Read(name string) ([]byte, error) {
	b, err := os.ReadFile(e.path(name))
	if err != nil {
		return nil, err
	}
	if len(b) < 4 {
		return nil, fmt.Errorf("%s: menor que os atributos", name)
	}
	return b[4:], nil
}

// Write: o núcleo exige o valor inteiro numa escrita só. BootOrder e BootNext não têm a marca de imutável.
func (e Efivars) Write(name string, value []byte) error {
	f, err := os.OpenFile(e.path(name), os.O_WRONLY|os.O_CREATE, 0o644) // #nosec G302 G304 -- a pasta é a do núcleo, e o nome é fixo
	if err != nil {
		return err
	}
	_, err = f.Write(append(binary.LittleEndian.AppendUint32(nil, Attributes), value...))
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	return err
}

func (e Efivars) Delete(name string) error { return os.Remove(e.path(name)) }
