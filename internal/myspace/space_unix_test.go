//go:build !windows

package myspace

import (
	"os"
	"path/filepath"
	"testing"
)

// A Lixeira de uma conta de mentira: soma, esvazia e não segue atalho.
func TestLixeira(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_DATA_HOME", "")
	if n, err := trashSize(); n != 0 || err != nil {
		t.Errorf("sem Lixeira: %d %v", n, err)
	}
	if err := emptyTrash(); err != nil {
		t.Errorf("sem Lixeira: %v", err)
	}
	dir := trashDirs(home)[0]
	doc := filepath.Join(home, "documento")
	_ = os.WriteFile(doc, []byte("fica"), 0o600)
	_ = os.MkdirAll(filepath.Join(dir, "pasta"), 0o700)
	_ = os.WriteFile(filepath.Join(dir, "a"), make([]byte, 10), 0o600)
	_ = os.WriteFile(filepath.Join(dir, "pasta", "b"), make([]byte, 5), 0o600)
	_ = os.Symlink(doc, filepath.Join(dir, "atalho"))
	_ = os.Symlink(home, filepath.Join(dir, "atalho-pasta"))
	if n, err := trashSize(); n != 15 || err != nil {
		t.Errorf("%d %v", n, err)
	}
	if err := emptyTrash(); err != nil {
		t.Fatal(err)
	}
	if l, _ := os.ReadDir(dir); len(l) != 0 {
		t.Errorf("sobrou: %v", l)
	}
	if _, err := os.Stat(doc); err != nil {
		t.Error("o atalho levou o documento junto")
	}
}
