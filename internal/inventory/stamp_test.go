package inventory

import (
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// P4: o carimbo muda quando o arquivo do banco de pacotes muda (data ou tamanho) e fica vazio
// sem nenhum arquivo.
func TestCarimboDoBancoDePacotes(t *testing.T) {
	dir := t.TempDir()
	status := filepath.Join(dir, "status")
	stat := func(p string) (os.FileInfo, error) {
		if p == packageDBFiles[0] {
			return os.Stat(status)
		}
		return nil, fs.ErrNotExist
	}
	if s := packageDBStamp(stat); s != "" {
		t.Fatalf("sem arquivo: %q", s)
	}
	if err := os.WriteFile(status, []byte("Package: vim\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	a := packageDBStamp(stat)
	if !strings.HasPrefix(a, "/var/lib/dpkg/status:") || packageDBStamp(stat) != a {
		t.Fatalf("carimbo: %q", a)
	}
	if err := os.WriteFile(status, []byte("Package: vim\nPackage: curl\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	_ = os.Chtimes(status, time.Now().Add(time.Minute), time.Now().Add(time.Minute))
	if b := packageDBStamp(stat); b == a {
		t.Fatalf("o arquivo mudou e o carimbo não: %q", b)
	}
}
