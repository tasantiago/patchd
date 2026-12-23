package platform

import (
	"os"
	"path/filepath"
	"testing"

	"golang.org/x/sys/windows"
)

func TestWritableByUsers(t *testing.T) {
	sys, err := windows.GetSystemDirectory()
	if err != nil {
		t.Fatal(err)
	}
	if who, err := WritableByUsers(filepath.Join(sys, "msiexec.exe")); who != "" || err != nil {
		t.Errorf("o msiexec do sistema: %q %v", who, err)
	}
	dir := t.TempDir()
	exe := filepath.Join(dir, "unins000.exe")
	if err := os.WriteFile(exe, []byte("MZ"), 0o600); err != nil {
		t.Fatal(err)
	}
	aplica := func(path, sddl string) {
		t.Helper()
		sd, err := windows.SecurityDescriptorFromString(sddl)
		if err != nil {
			t.Fatal(err)
		}
		dacl, _, err := sd.DACL()
		if err != nil {
			t.Fatal(err)
		}
		if err := windows.SetNamedSecurityInfo(path, windows.SE_FILE_OBJECT, windows.DACL_SECURITY_INFORMATION|windows.PROTECTED_DACL_SECURITY_INFORMATION, nil, nil, dacl, nil); err != nil {
			t.Fatal(err)
		}
	}
	const so = "D:P(A;OICI;FA;;;SY)(A;OICI;FA;;;BA)(A;OICI;FA;;;OW)"
	for nome, c := range map[string]struct {
		arquivo, pasta string
		quer           bool
	}{
		"só administradores":                     {so, so, false},
		"usuários leem":                          {so + "(A;;FRFX;;;BU)", so + "(A;OICI;FRFX;;;BU)", false},
		"usuários trocam o arquivo":              {so + "(A;;0x1301bf;;;BU)", so, true},
		"autenticados escrevem na pasta":         {so, so + "(A;OICI;0x1301bf;;;AU)", true},
		"todos mudam as permissões":              {so + "(A;;WD;;;WD)", so, true},
		"interativos apagam o que está na pasta": {so, so + "(A;;0x40;;;IU)", true},
		"só para o que for criado dentro":        {so, so + "(A;OICIIO;0x1301bf;;;AU)", false},
	} {
		aplica(exe, c.arquivo)
		aplica(dir, c.pasta)
		who, err := WritableByUsers(exe)
		if err != nil || (who != "") != c.quer {
			t.Errorf("%s: %q %v", nome, who, err)
		}
	}
	// Numa pasta de cima: pôr um arquivo nela não troca nada; apagar o que está nela, sim.
	sub := filepath.Join(dir, "app")
	if err := os.Mkdir(sub, 0o700); err != nil {
		t.Fatal(err)
	}
	fundo := filepath.Join(sub, "unins000.exe")
	if err := os.WriteFile(fundo, []byte("MZ"), 0o600); err != nil {
		t.Fatal(err)
	}
	aplica(fundo, so)
	aplica(sub, so)
	for sddl, quer := range map[string]bool{so + "(A;;0x2;;;BU)": false, so + "(A;;0x40;;;BU)": true, so + "(A;;SD;;;BU)": true} {
		aplica(dir, sddl)
		if who, err := WritableByUsers(fundo); err != nil || (who != "") != quer {
			t.Errorf("pasta de cima com %s: %q %v", sddl, who, err)
		}
	}
	aplica(dir, so)
	if _, err := WritableByUsers(filepath.Join(dir, "nao-existe.exe")); err == nil {
		t.Error("arquivo que não existe: sem erro")
	}
}
