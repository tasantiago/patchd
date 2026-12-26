package main

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/protocol"
)

// O antivírus tira a Central: o agente conta desde quando, não insiste no mesmo dia, põe de volta no seguinte e, quando ela fica, para de contar.
func TestCentralQueSome(t *testing.T) {
	dir := t.TempDir()
	agora := time.Date(2026, 12, 25, 12, 0, 0, 0, time.UTC)
	img := []byte("a Central da v0.90.0")
	dest := filepath.Join(dir, "patchd-app.exe")
	g := newAppGuard(dest, func() ([]byte, error) { return img, nil })
	g.now = func() time.Time { return agora }
	sync := func(mudou bool, quer error) {
		t.Helper()
		if ch, err := g.Sync(); ch != mudou || !errors.Is(err, quer) {
			t.Fatalf("Sync: %t %v", ch, err)
		}
	}
	diz := func(desde time.Time) {
		t.Helper()
		c := g.Report()
		if desde.IsZero() != (c == nil) || c != nil && (!c.Since.Equal(desde) || c.Reason != "") {
			t.Fatalf("Report: %+v, queria %v", c, desde)
		}
	}
	tira := func() {
		t.Helper()
		if err := os.Remove(dest); err != nil {
			t.Fatal(err)
		}
	}
	diz(time.Time{}) // o agente ainda não pôs nada
	sync(true, nil)
	sync(false, nil)
	diz(time.Time{})

	// Some entre um contato e outro.
	tira()
	agora = agora.Add(time.Hour)
	sumiu := agora
	diz(sumiu)
	agora = agora.Add(time.Hour)
	sync(false, errAppGone) // o computador reiniciou: não insiste
	diz(sumiu)
	if _, err := os.Lstat(dest); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("pôs de volta no mesmo dia")
	}

	// No dia seguinte, volta, e o antivírus a tira de novo.
	agora = agora.Add(23 * time.Hour)
	diz(sumiu)
	if b, err := os.ReadFile(dest); err != nil || string(b) != string(img) {
		t.Fatalf("não voltou: %q %v", b, err)
	}
	tira()
	agora = agora.Add(time.Hour)
	diz(sumiu)

	// Com a exceção feita, a do outro dia fica: em dez minutos, não há mais o que contar.
	agora = agora.Add(23 * time.Hour)
	diz(sumiu)
	agora = agora.Add(9 * time.Minute)
	diz(sumiu)
	agora = agora.Add(time.Minute)
	diz(time.Time{})

	// Outra versão vai para o lugar na hora, mesmo que a anterior tenha acabado de sumir.
	tira()
	diz(agora)
	img = []byte("a Central da v0.91.0")
	sync(true, nil)
	diz(time.Time{})

	// O antivírus a devolve da quarentena: conta como de volta.
	tira()
	agora = agora.Add(time.Hour)
	diz(agora)
	if err := os.WriteFile(dest, img, 0o600); err != nil {
		t.Fatal(err)
	}
	diz(time.Time{})

	// O agente que a tira não estranha a falta, e a próxima vai para o lugar na hora.
	tira()
	if err := errors.Join(forgetApp(dest), forgetApp(dest)); err != nil {
		t.Fatal(err)
	}
	diz(time.Time{})
	sync(true, nil)
	if (*appGuard)(nil).Report() != nil {
		t.Error("sem vigia")
	}
}

// O antivírus não deixa nem gravar: o que o sistema disse vai junto, numa linha que o servidor aceita. A Central que está no lugar não some por isso.
func TestCentralQueNaoVolta(t *testing.T) {
	agora := time.Date(2026, 12, 25, 12, 0, 0, 0, time.UTC)
	dir := filepath.Join(t.TempDir(), "programa")
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	dest := filepath.Join(dir, "patchd-app.exe")
	g := newAppGuard(dest, func() ([]byte, error) { return []byte("x"), nil })
	g.now = func() time.Time { return agora }
	if err := os.Mkdir(dest+".novo", 0o700); err != nil { // o arquivo novo não pode ser gravado
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dest+".novo", "ocupada"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if ch, err := g.Sync(); ch || err == nil || !strings.Contains(err.Error(), "gravar a Central nova") {
		t.Fatalf("%t %v", ch, err)
	}
	c := g.Report()
	if c == nil || !c.Since.Equal(agora) || c.Reason == "" || len(c.Reason) > protocol.MaxStateText || strings.Contains(c.Reason, "gravar a Central") {
		t.Fatalf("%+v", c)
	}
	if err := os.RemoveAll(dest + ".novo"); err != nil {
		t.Fatal(err)
	}
	agora = agora.Add(appRetry)
	if c := g.Report(); c == nil || c.Reason != "" {
		t.Errorf("voltou, e ainda não se sabe se fica: %+v", c)
	}
	agora = agora.Add(appSettle)
	if c := g.Report(); c != nil {
		t.Errorf("ficou: %+v", c)
	}
	// Um registro estragado não prende ninguém: vale como se fosse a primeira vez.
	if err := errors.Join(os.WriteFile(g.record, []byte("{"), 0o600), os.Remove(dest)); err != nil {
		t.Fatal(err)
	}
	if ch, err := g.Sync(); !ch || err != nil {
		t.Errorf("%t %v", ch, err)
	}
	// Sem a Central embutida (compilado fora do build), não há o que vigiar.
	sem := newAppGuard(filepath.Join(t.TempDir(), "patchd-app.exe"), func() ([]byte, error) { return nil, errNoEmbeddedApp })
	if _, err := sem.Sync(); !errors.Is(err, errNoEmbeddedApp) || sem.Report() != nil {
		t.Errorf("%v", err)
	}
}
