//go:build linux || darwin

package main

import (
	"encoding/xml"
	"strings"
	"testing"
)

func TestUnixAutostartEscapesExecutable(t *testing.T) {
	exe := `/opt/app com espaço/a&b/patchd-agent`
	b, err := unixAutostart(exe, "darwin")
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		Dict struct {
			Args []string `xml:"array>string"`
		} `xml:"dict"`
	}
	if err := xml.Unmarshal(b, &doc); err != nil {
		t.Fatal(err)
	}
	if len(doc.Dict.Args) != 2 || doc.Dict.Args[0] != exe || doc.Dict.Args[1] != "app" {
		t.Fatalf("argumentos: %+v", doc)
	}
	// "Fechar este ícone" sai sem erro: o launchd só reabre a Central que caiu.
	if !strings.Contains(string(b), "<key>KeepAlive</key><dict><key>SuccessfulExit</key><false/></dict>") {
		t.Fatalf("KeepAlive: %s", b)
	}
	b, err = unixAutostart(exe, "linux")
	if err != nil || !strings.Contains(string(b), `Exec="`+exe+`" app`+"\n") {
		t.Fatalf("XDG: %s %v", b, err)
	}
	if _, err := unixAutostart("/tmp/app\nExec=evil", "linux"); err == nil {
		t.Fatal("aceitou injeção na configuração")
	}
}

// O item da Central no menu de aplicativos: o nome do painel, o "-abrir" e o ícone; sem
// injeção pelo caminho nem pelo nome.
func TestCentralNoMenuDoLinux(t *testing.T) {
	b, err := linuxMenuEntry(`/opt/patchd com espaço/patchd-agent`, "Central de Software")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"Name=Central de Software\n", `Exec="/opt/patchd com espaço/patchd-agent" app -abrir` + "\n", "Icon=patchd-central\n", "Terminal=false\n"} {
		if !strings.Contains(string(b), want) {
			t.Errorf("sem %q:\n%s", want, b)
		}
	}
	if _, err := linuxMenuEntry("/opt/a", "Central\nExec=/bin/evil"); err == nil {
		t.Error("aceitou quebra de linha no nome")
	}
	if _, err := linuxMenuEntry("relativo/a", "Central"); err == nil {
		t.Error("aceitou caminho relativo")
	}
	if !strings.Contains(centralIconSVG, "<svg") {
		t.Error("ícone")
	}
}
