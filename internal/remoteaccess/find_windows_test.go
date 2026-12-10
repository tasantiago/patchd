//go:build windows

package remoteaccess

import (
	"os"
	"path/filepath"
	"testing"
)

func TestRustDeskSoDentroDeProgramFiles(t *testing.T) {
	pf := os.Getenv("ProgramFiles")
	if pf == "" {
		t.Skip("sem ProgramFiles")
	}
	for p, ok := range map[string]bool{
		filepath.Join(pf, "RustDesk", "rustdesk.exe"):   true,
		`C:\Users\Public\RustDesk\rustdesk.exe`:         false,
		pf + `RustDesk\rustdesk.exe`:                    false, // "C:\Program FilesRustDesk"
		filepath.Join(pf, "..", "Temp", "rustdesk.exe"): false,
	} {
		if underProgramFiles(p) != ok {
			t.Errorf("%s: esperado %v", p, ok)
		}
	}
}
