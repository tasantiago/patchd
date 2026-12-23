package inuse

import (
	"os"
	"path/filepath"
	"testing"

	"golang.org/x/sys/windows"
)

// O Windows de verdade: um arquivo preso por este mesmo programa, um marcado como somente leitura, um baixado da internet
// e um em que a conta só pode ler.
func TestArquivoPresoDeVerdade(t *testing.T) {
	dir := t.TempDir()
	preso, marcado, baixado, livre := grava(t, dir, "preso.docx", nil), grava(t, dir, "marcado.docx", nil), grava(t, dir, "baixado.docx", nil), grava(t, dir, "livre.docx", nil)
	n, _ := windows.UTF16PtrFromString(preso)
	h, err := windows.CreateFile(n, windows.GENERIC_READ|windows.GENERIC_WRITE, windows.FILE_SHARE_READ, nil, windows.OPEN_EXISTING, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = windows.CloseHandle(h) }()
	if err := os.Chmod(marcado, 0o400); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = os.Chmod(marcado, 0o600) }()
	zona := os.WriteFile(baixado+":Zone.Identifier", []byte("[ZoneTransfer]\r\nZoneId=3\r\nReferrerUrl=https://exemplo.org/\r\n"), 0o600)
	antes, _ := os.Stat(livre)
	l := Look(t.Context(), []string{preso, marcado, baixado, livre})
	for _, f := range l {
		t.Logf("%s: %+v", filepath.Base(f.Path), f)
	}
	if !l[0].Locked || l[0].Denied {
		t.Errorf("preso: %+v", l[0])
	}
	if !l[1].ReadOnly || l[1].Locked {
		t.Errorf("marcado: %+v", l[1])
	}
	if zona == nil && !l[2].Web || l[2].Locked {
		t.Errorf("baixado (%v): %+v", zona, l[2])
	}
	if l[3].Locked || l[3].Denied || l[3].ReadOnly || l[3].Web || l[3].Mark != nil {
		t.Errorf("livre: %+v", l[3])
	}
	if depois, _ := os.Stat(livre); !depois.ModTime().Equal(antes.ModTime()) || depois.Size() != antes.Size() {
		t.Error("conferir não muda o arquivo")
	}
	if os.Getenv("PATCHD_TEST_CORRECOES") == "1" && len(l[0].Programs) == 0 {
		t.Error("o Windows de verdade diz que programa está com o arquivo")
	}
}
