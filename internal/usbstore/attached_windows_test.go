package usbstore

import (
	"strings"
	"testing"

	"golang.org/x/sys/windows/registry"
)

// Um Registro de mentira, na parte do usuário do teste.
func TestRegistroDeMentira(t *testing.T) {
	const base = `Software\patchd-teste-usb\`
	apaga := func() {
		var some func(path string)
		some = func(path string) {
			k, err := registry.OpenKey(registry.CURRENT_USER, path, registry.ENUMERATE_SUB_KEYS)
			if err != nil {
				return
			}
			subs, _ := k.ReadSubKeyNames(-1)
			k.Close()
			for _, s := range subs {
				some(path + `\` + s)
			}
			_ = registry.DeleteKey(registry.CURRENT_USER, path)
		}
		some(strings.TrimSuffix(base, `\`))
	}
	apaga()
	t.Cleanup(apaga)
	poe := func(path string, n uint32, vals map[string]string) {
		t.Helper()
		k, _, err := registry.CreateKey(registry.CURRENT_USER, base+path, registry.SET_VALUE)
		if err != nil {
			t.Fatal(err)
		}
		defer k.Close()
		if n > 0 {
			_ = k.SetDWordValue("Count", n)
		}
		for nome, v := range vals {
			if err := k.SetStringValue(nome, v); err != nil {
				t.Fatal(err)
			}
		}
	}
	if l, err := attachedIn(registry.CURRENT_USER, base); err != nil || l != nil {
		t.Fatalf("sem nada: %+v %v", l, err)
	}
	const pen = `USBSTOR\Disk&Ven_Kingston&Prod_DataTraveler_3.0&Rev_PMAP\E0D55EA5&0`
	poe(`Services\disk\Enum`, 4, map[string]string{"0": `SCSI\Disk&Ven_NVMe&Prod_Interno\5&2c&0&000000`, "1": pen, "2": `USBSTOR\Disk&Ven_SanDisk&Prod_Ultra&Rev_1\Z9&0`, "3": `USBSTOR\Disk&Ven_Generic-&Prod_USB3.0_CRW&Rev_1\X&0`})
	poe(`Enum\`+pen, 0, map[string]string{"FriendlyName": "Kingston DataTraveler 3.0 USB Device"})
	poe(`Services\UASPStor\Enum`, 1, map[string]string{"0": `USB\VID_0000&PID_0001\S5EXEMPLO`})
	l, err := attachedIn(registry.CURRENT_USER, base)
	if err != nil || len(l) != 3 || l[0] != (Device{Name: "Kingston DataTraveler 3.0", Serial: "E0D55EA5"}) || l[1] != (Device{Name: "SanDisk Ultra", Serial: "Z9"}) ||
		l[2] != (Device{Name: "Disco USB (VID_0000&PID_0001)", Serial: "S5EXEMPLO"}) {
		t.Errorf("%+v %v", l, err)
	}
}

// O Windows de verdade mantém a lista dos discos no formato que se espera: ao menos o do sistema.
func TestListaDeDiscosDeVerdade(t *testing.T) {
	l, err := instances(registry.LOCAL_MACHINE, controlSet+`Services\disk\Enum`)
	if err != nil || len(l) == 0 {
		t.Fatalf("%q %v", l, err)
	}
	for _, p := range l {
		if _, _, _, ok := splitInstance(p); !ok {
			t.Errorf("fora do formato: %q", p)
		}
	}
}
