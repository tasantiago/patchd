package inventory

import (
	"errors"
	"strings"

	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/secureboot"
	"github.com/tasantiago/patchd/internal/uefiboot"
)

// O firmware no Linux (Aula 21.1), só leitura: o modo pelo /sys/firmware/efi, o Secure Boot
// pela variável EFI e a versão do TPM pelo /sys/class/tpm. As senhas da BIOS não têm uma
// interface comum no Linux: ficam sem informação.
const (
	efiDir         = "/sys/firmware/efi/"
	efiPlatform    = efiDir + "fw_platform_size" // existe em toda máquina iniciada por UEFI
	secureBootVar  = efiDir + "efivars/SecureBoot-8be4df61-93ca-11d2-aa0d-00e098032b8c"
	secureBootDB   = efiDir + "efivars/db-d719b2cb-3d3a-4596-a3bc-dad00e67656f"
	tpmVersionFile = "/sys/class/tpm/tpm0/tpm_version_major"
	tpmDevice      = "/sys/class/tpm/tpm0/dev"
)

func (c *linuxCollector) firmware() *protocol.Firmware {
	var f protocol.Firmware
	if _, err := c.readFile(efiPlatform); err == nil {
		f.Mode = protocol.FirmwareUEFI
		// A variável: 4 bytes de atributos e 1 byte com o valor (1 = ligado).
		if b, err := c.readFile(secureBootVar); err == nil && len(b) >= 5 {
			on := b[4] == 1
			f.SecureBoot = &on
		}
		// Os certificados em que a placa confia: 4 bytes de atributos e as listas.
		if b, err := c.readFile(secureBootDB); err == nil && len(b) > 4 {
			f.SecureBootCerts = secureboot.FromDB(secureboot.Names(b[4:]))
		}
		f.Boot, _ = uefiboot.Read(readVars(c.readFile))
	} else if _, err := c.readFile(dmiDir + "bios_vendor"); err == nil {
		// Há DMI e não há EFI: a máquina iniciou pelo BIOS legado.
		f.Mode = protocol.FirmwareLegacy
		off := false
		f.SecureBoot = &off
	}
	if b, err := c.readFile(tpmVersionFile); err == nil {
		switch strings.TrimSpace(string(b)) {
		case "2":
			f.TPM = "2.0"
		case "1":
			f.TPM = "1.2"
		}
	} else if _, err := c.readFile(tpmDevice); err != nil && f.Mode != "" {
		f.TPM = protocol.TPMNone
	}
	if f.Empty() {
		return nil
	}
	return &f
}

// readVars são as variáveis da placa, só para ler, pelo leitor de arquivos do coletor.
type readVars func(string) ([]byte, error)

func (r readVars) Read(name string) ([]byte, error) {
	b, err := r(uefiboot.EfivarsDir + "/" + name + "-" + uefiboot.GUID)
	if err != nil {
		return nil, err
	}
	if len(b) < 4 {
		return nil, errors.New("menor que os atributos")
	}
	return b[4:], nil
}

func (readVars) Write(string, []byte) error { return errors.ErrUnsupported }
func (readVars) Delete(string) error        { return errors.ErrUnsupported }
