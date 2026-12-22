package usbstore

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/protocol"
)

func TestAnotaSoComOServidorMandando(t *testing.T) {
	ctx := t.Context()
	agora := time.Date(2026, 12, 22, 9, 0, 0, 0, time.UTC)
	var ligados []Device
	var falha error
	olhadas := 0
	w := &Watch{Now: func() time.Time { return agora }, List: func(context.Context) ([]Device, error) { olhadas++; return ligados, falha }}
	kingston, sandisk := Device{Name: " Kingston  DataTraveler ", Serial: "ABC123", Bytes: 1 << 34}, Device{Name: "SanDisk Ultra", Serial: "Z9"}
	ligados = []Device{kingston}
	w.Look(ctx)
	if olhadas != 0 || w.Report() != nil {
		t.Fatal("desligado: nem olha")
	}
	w.SetPolicy(true)
	w.Look(ctx)
	agora = agora.Add(10 * time.Minute)
	ligados = []Device{kingston, sandisk, {}}
	w.Look(ctx)
	r := w.Report()
	if len(r) != 3 {
		t.Fatalf("%+v", r)
	}
	i := slices.IndexFunc(r, func(d protocol.USBDevice) bool { return d.Serial == "ABC123" })
	if d := r[i]; d.Name != "Kingston DataTraveler" || d.Bytes != 1<<34 || !d.LastAt.Equal(agora) || !d.FirstAt.Equal(agora.Add(-10*time.Minute)) {
		t.Errorf("%+v", d)
	}
	if !slices.ContainsFunc(r, func(d protocol.USBDevice) bool { return d.Name == "Disco USB" }) {
		t.Error("o sem nome")
	}
	// Uma falha não apaga o que já foi visto. Tirado, continua na lista por 24 horas.
	falha, ligados = errors.New("sem acesso"), nil
	w.Look(ctx)
	falha = nil
	agora = agora.Add(23 * time.Hour)
	w.Look(ctx)
	if len(w.Report()) != 3 {
		t.Error("esqueceu antes da hora")
	}
	agora = agora.Add(2 * time.Hour)
	w.Look(ctx)
	if len(w.Report()) != 0 {
		t.Error("não esqueceu")
	}
	for i := range protocol.MaxUSBDevices + 5 {
		ligados = append(ligados, Device{Name: "x", Serial: fmt.Sprint(i)})
	}
	w.Look(ctx)
	if n := len(w.Report()); n != protocol.MaxUSBDevices {
		t.Errorf("limite: %d", n)
	}
	agora = agora.AddDate(-1, 0, 0) // o relógio foi acertado para trás
	w.Look(ctx)
	if n := len(w.Report()); n != protocol.MaxUSBDevices {
		t.Errorf("relógio: %d", n)
	}
	w.SetPolicy(false)
	if w.Report() != nil {
		t.Error("desligado: esquece")
	}
}

func TestRegistroDoWindows(t *testing.T) {
	for _, c := range []struct{ path, enum, nome, serie string }{
		{`USBSTOR\Disk&Ven_Kingston&Prod_DataTraveler_3.0&Rev_PMAP\E0D55EA574A3F5B1&0`, "USBSTOR", "Kingston DataTraveler 3.0", "E0D55EA574A3F5B1"},
		{`USBSTOR\Disk&Ven_&Prod_USB_DISK_2.0&Rev_PMAP\7&1a2b3c4d&0&_&0`, "USBSTOR", "USB DISK 2.0", ""}, // número inventado pelo Windows
		{`SCSI\Disk&Ven_NVMe&Prod_Exemplo\5&2c&0&000000`, "SCSI", "NVMe Exemplo", ""},
		{`USB\VID_0000&PID_0001\S5EXEMPLO`, "USB", "", "S5EXEMPLO"},
	} {
		enum, model, serial, ok := splitInstance(c.path)
		if !ok || enum != c.enum || modelName(model) != c.nome || serial != c.serie {
			t.Errorf("%s: %q %q %q %v", c.path, enum, modelName(model), serial, ok)
		}
	}
	for _, p := range []string{"", `USBSTOR`, `USBSTOR\x`, `USBSTOR\\y`, `a\b\c\d`} {
		if _, _, _, ok := splitInstance(p); ok {
			t.Errorf("%q aceito", p)
		}
	}
	if friendly("Kingston DataTraveler 3.0 USB Device") != "Kingston DataTraveler 3.0" {
		t.Error("o nome do Windows")
	}
	if !cardReader("Generic- USB3.0 CRW") || !cardReader("Multiple Card Reader") || cardReader("SanDisk Ultra") {
		t.Error("o leitor de cartão")
	}
}

const plist = `<?xml version="1.0" encoding="UTF-8"?><!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0"><dict>%s</dict></plist>`

func TestDiskutilDoMac(t *testing.T) {
	lista := fmt.Sprintf(plist, `<key>AllDisks</key><array><string>disk4</string><string>disk4s1</string></array>
<key>AllDisksAndPartitions</key><array><dict><key>DeviceIdentifier</key><string>disk4</string></dict></array>
<key>VolumesFromDisks</key><array><string>FOTOS</string></array><key>WholeDisks</key><array><string>disk4</string><string>disk5; rm</string><string>/x</string></array>`)
	if l := wholeDisks([]byte(lista)); len(l) != 2 || l[0] != "disk4" {
		t.Errorf("%q", l)
	}
	info := func(bus, nome string, bytes int) []byte {
		return []byte(fmt.Sprintf(plist, fmt.Sprintf(`<key>BusProtocol</key><string>%s</string><key>Ejectable</key><true/><key>MediaName</key><string>%s</string><key>TotalSize</key><integer>%d</integer>`, bus, nome, bytes)))
	}
	if d, ok := diskInfo(info("USB", "DataTraveler 3.0 Media", 31000000000)); !ok || d.Name != "DataTraveler 3.0" || d.Bytes != 31000000000 {
		t.Errorf("%+v %v", d, ok)
	}
	for nome, b := range map[string][]byte{"interno": info("PCI-Express", "APPLE SSD", 5), "sem mídia": info("USB", "Leitor", 0), "leitor de cartão": info("USB", "USB3.0 CRW", 9),
		"cortado": []byte(strings.TrimSuffix(string(info("USB", "x", 5)), "</integer></dict></plist>")), "lixo": []byte("<<<"), "vazio": nil} {
		if d, ok := diskInfo(b); ok {
			t.Errorf("%s: %+v", nome, d)
		}
	}
}

// No computador do teste, a leitura de verdade tem de funcionar, com ou sem um pen drive ligado.
func TestLeituraDeVerdade(t *testing.T) {
	l, err := attached(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("%d disco(s) USB: %+v", len(l), l)
}
