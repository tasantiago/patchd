package main

import (
	"strings"
	"testing"

	"github.com/tasantiago/patchd/internal/api"
	"github.com/tasantiago/patchd/internal/settings"
)

// O padrão automático da BIOS nasce vazio, só aceita os objetivos que existem e diz na tela o que está ligado.
func TestParametroDoPadraoDaBIOS(t *testing.T) {
	var d settings.Def
	for _, x := range settingDefs(func(string) (string, bool) { return "", false }) {
		if x.Key == api.BIOSStdAutoKey {
			d = x
		}
	}
	if d.Key == "" || d.Default != "" || d.Show("") != "nada" {
		t.Fatalf("%+v", d)
	}
	if v, err := d.Check("wol, usb,wol"); err != nil || v != "wol,usb" {
		t.Error(v, err)
	}
	if _, err := d.Check("wol,senha"); err == nil {
		t.Error("a senha não é objetivo daqui")
	}
	if s := d.Show("wol,usb"); !strings.Contains(s, "Wake on LAN ligado, Boot por USB desligado") {
		t.Error(s)
	}
}
