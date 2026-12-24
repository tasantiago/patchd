//go:build linux || darwin

package main

import (
	"encoding/xml"
	"os"
	"path/filepath"
	"runtime"
	"slices"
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

// Os arquivos da Central: postos, mantidos sem regravar e tirados.
func TestArquivosDaCentralNoSistema(t *testing.T) {
	dir := t.TempDir()
	a, b := filepath.Join(dir, "autostart", "central.desktop"), filepath.Join(dir, "central.svg")
	if os.Geteuid() != 0 {
		t.Skip("writeRootFile entrega o arquivo ao root")
	}
	quer := []sysFile{{path: a, data: []byte("um")}, {path: b, data: []byte("dois")}}
	if err := writeSystemFiles(quer); err != nil {
		t.Fatal(err)
	}
	antes, err := os.Stat(a)
	if err != nil || antes.Mode().Perm() != 0o644 {
		t.Fatalf("%v %v", antes, err)
	}
	if err := writeSystemFiles(quer); err != nil {
		t.Fatal(err)
	}
	if depois, _ := os.Stat(a); !os.SameFile(antes, depois) {
		t.Error("regravou o que já estava certo")
	}
	if err := writeSystemFiles([]sysFile{{path: a}, {path: b}, {path: filepath.Join(dir, "nunca-existiu")}}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(a); !os.IsNotExist(err) {
		t.Errorf("não tirou: %v", err)
	}
}

func TestQuaisArquivosDaCentral(t *testing.T) {
	quantos := 1 // o Mac: só o início da sessão
	if runtime.GOOS == "linux" {
		quantos = 3
	}
	on, err := userAppFiles(true, "Central de Software")
	if err != nil || len(on) != quantos {
		t.Fatalf("%d arquivos, %v", len(on), err)
	}
	for _, f := range on {
		if len(f.data) == 0 {
			t.Errorf("%s sem conteúdo", f.path)
		}
	}
	off, err := userAppFiles(false, "")
	if err != nil || len(off) != quantos || slices.ContainsFunc(off, func(f sysFile) bool { return f.data != nil }) {
		t.Errorf("para tirar: %+v %v", off, err)
	}
	if runtime.GOOS == "linux" { // o nome ruim não impede o início da sessão
		if l, err := userAppFiles(true, "a\nExec=/bin/evil"); err == nil || len(l) != 1 || len(l[0].data) == 0 {
			t.Errorf("nome com quebra de linha: %+v %v", l, err)
		}
	}
	var out strings.Builder
	if code := runCentralFiles([]string{"talvez", "x"}, &out); code != exitConfig || !strings.Contains(out.String(), "uso interno") {
		t.Errorf("chamada errada: %d %s", code, out.String())
	}
}
