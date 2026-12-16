package inventory

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

// O carimbo do Mac muda quando um aplicativo entra, sai ou é atualizado (o Info.plist), quando
// o histórico de instalações muda e a cada 6 h; sem nenhuma pasta, é vazio (lista sempre).
func TestCarimboDosAplicativosDoMac(t *testing.T) {
	dir := t.TempDir()
	apps := filepath.Join(dir, "Applications")
	hist := filepath.Join(dir, "InstallHistory.plist")
	app := func(nome, versao string) {
		t.Helper()
		p := filepath.Join(apps, nome, "Contents")
		if err := os.MkdirAll(p, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(p, "Info.plist"), []byte("<plist>"+versao+"</plist>"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	app("Google Chrome.app", "154")
	_ = os.WriteFile(hist, []byte("a"), 0o644)
	agora := time.Date(2026, 12, 16, 10, 0, 0, 0, time.UTC)
	carimbo := func(at time.Time) string {
		return macAppsStamp([]string{apps, filepath.Join(dir, "nao-existe")}, []string{hist}, os.ReadDir, os.Stat, at)
	}
	c1 := carimbo(agora)
	if c1 == "" || carimbo(agora) != c1 || carimbo(agora.Add(time.Hour)) != c1 {
		t.Fatalf("estável: %q", c1)
	}
	toca := func(p string) {
		t.Helper()
		fi, _ := os.Stat(p)
		if err := os.Chtimes(p, fi.ModTime().Add(time.Minute), fi.ModTime().Add(time.Minute)); err != nil {
			t.Fatal(err)
		}
	}
	// Atualizado dentro do pacote (o Info.plist muda).
	app("Google Chrome.app", "155")
	toca(filepath.Join(apps, "Google Chrome.app", "Contents", "Info.plist"))
	c2 := carimbo(agora)
	if c2 == c1 {
		t.Error("atualização não mudou o carimbo")
	}
	// Aplicativo novo.
	app("Firefox.app", "157")
	toca(apps)
	c3 := carimbo(agora)
	if c3 == c2 {
		t.Error("aplicativo novo não mudou o carimbo")
	}
	// Instalação por pacote (histórico).
	toca(hist)
	if carimbo(agora) == c3 {
		t.Error("histórico não mudou o carimbo")
	}
	// A cada 6 h, muda mesmo sem nada novo.
	if carimbo(agora.Add(macStampEvery)) == carimbo(agora) {
		t.Error("a janela de 6 h não mudou o carimbo")
	}
	// Outro sistema: vazio.
	if c := macAppsStamp([]string{filepath.Join(dir, "x")}, []string{hist}, os.ReadDir, os.Stat, agora); c != "" {
		t.Errorf("sem pastas: %q", c)
	}
}

// O aplicativo dentro da pasta do fabricante ("/Applications/Adobe Photoshop 2026/...") também
// muda o carimbo.
func TestCarimboDoMacNaPastaDoFabricante(t *testing.T) {
	dir := t.TempDir()
	apps := filepath.Join(dir, "Applications")
	plist := filepath.Join(apps, "Adobe Photoshop 2026", "Adobe Photoshop 2026.app", "Contents", "Info.plist")
	if err := os.MkdirAll(filepath.Dir(plist), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(plist, []byte("<plist>27.0</plist>"), 0o644); err != nil {
		t.Fatal(err)
	}
	agora := time.Date(2026, 12, 16, 10, 0, 0, 0, time.UTC)
	carimbo := func() string { return macAppsStamp([]string{apps}, nil, os.ReadDir, os.Stat, agora) }
	c1 := carimbo()
	fi, _ := os.Stat(plist)
	if err := os.Chtimes(plist, fi.ModTime().Add(time.Minute), fi.ModTime().Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	if carimbo() == c1 {
		t.Error("a atualização dentro da pasta do fabricante não mudou o carimbo")
	}
}
