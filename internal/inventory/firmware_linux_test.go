package inventory

import (
	"io/fs"
	"testing"

	"github.com/tasantiago/patchd/internal/uefiboot"
)

func TestFirmwareLinux(t *testing.T) {
	for nome, c := range map[string]struct {
		arquivos map[string]string
		quer     string
	}{
		"UEFI, Secure Boot ligado, TPM 2": {map[string]string{efiPlatform: "64\n", secureBootVar: "\x06\x00\x00\x00\x01", tpmVersionFile: "2\n"}, "uefi|s|2.0||?|?|?"},
		"UEFI, Secure Boot desligado":     {map[string]string{efiPlatform: "64\n", secureBootVar: "\x06\x00\x00\x00\x00"}, "uefi|n|nenhum||?|?|?"},
		"a db cortada não derruba":        {map[string]string{efiPlatform: "64\n", secureBootVar: "\x06\x00\x00\x00\x01", secureBootDB: "\x07\x00\x00\x00lixo"}, "uefi|s|nenhum||?|?|?"},
		"legado":                          {map[string]string{dmiDir + "bios_vendor": "SeaBIOS\n"}, "legado|n|nenhum||?|?|?"},
		"container (nada)":                {map[string]string{}, ""},
	} {
		col := &linuxCollector{readFile: arquivosComErros(c.arquivos, map[string]error{secureBootVar + "x": fs.ErrPermission})}
		f := col.firmware()
		got := ""
		if f != nil {
			got = txt(f)
			if err := f.Check(); err != nil {
				t.Errorf("%s: %v", nome, err)
			}
		}
		if got != c.quer {
			t.Errorf("%s: %q, quer %q", nome, got, c.quer)
		}
	}
}

func TestOrdemDeInicializacaoLinux(t *testing.T) {
	v := func(nome string) string { return uefiboot.EfivarsDir + "/" + nome + "-" + uefiboot.GUID }
	arquivos := map[string]string{efiPlatform: "64\n", v("BootOrder"): "\x07\x00\x00\x00\x01\x00\x00\x00", v("BootCurrent"): "\x06\x00\x00\x00\x00\x00",
		v("Boot0000"): "\x07\x00\x00\x00\x01\x00\x00\x00\x04\x00U\x00\x00\x00\x7f\xff\x04\x00"}
	f := (&linuxCollector{readFile: arquivosComErros(arquivos, nil)}).firmware()
	if f == nil || f.Boot == nil || f.Boot.Current != "0000" || len(f.Boot.Entries) != 1 || f.Boot.Entries[0].Name != "U" || f.Check() != nil {
		t.Fatalf("%+v", f)
	}
	arquivos[v("BootOrder")] = "\x07" // cortada: sem a ordem, e o resto continua
	if f := (&linuxCollector{readFile: arquivosComErros(arquivos, nil)}).firmware(); f == nil || f.Boot != nil || f.Mode != "uefi" {
		t.Errorf("%+v", f)
	}
}
