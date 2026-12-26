//go:build !windows

package myspace

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"

	"golang.org/x/sys/unix"
)

func diskSpace(dir string) (free, total uint64, err error) {
	var st unix.Statfs_t
	if err := unix.Statfs(dir, &st); err != nil {
		return 0, 0, err
	}
	b := uint64(st.Bsize) // #nosec G115 -- o tamanho do bloco é positivo
	return st.Bavail * b, st.Blocks * b, nil
}

// trashDirs: a Lixeira da conta: ~/.Trash no Mac; no Linux, files e info do padrão do freedesktop.
func trashDirs(home string) []string {
	if runtime.GOOS == "darwin" {
		return []string{filepath.Join(home, ".Trash")}
	}
	data := os.Getenv("XDG_DATA_HOME")
	if !filepath.IsAbs(data) {
		data = filepath.Join(home, ".local", "share")
	}
	return []string{filepath.Join(data, "Trash", "files"), filepath.Join(data, "Trash", "info")}
}

func trashSize() (int64, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return 0, err
	}
	var n int64
	for _, dir := range trashDirs(home) {
		if _, err := os.ReadDir(dir); errors.Is(err, fs.ErrNotExist) {
			continue
		} else if err != nil {
			return 0, err // o Mac só deixa ler a Lixeira com o acesso total ao disco
		}
		_ = filepath.WalkDir(dir, func(_ string, d fs.DirEntry, err error) error {
			if err == nil && d.Type().IsRegular() {
				if i, err := d.Info(); err == nil {
					n += i.Size()
				}
			}
			return nil
		})
	}
	return n, nil
}

func emptyTrash() error {
	home, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	var errs []error
	for _, dir := range trashDirs(home) {
		root, err := os.OpenRoot(dir)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		} else if err != nil {
			errs = append(errs, err)
			continue
		}
		list, err := fs.ReadDir(root.FS(), ".")
		errs = append(errs, err)
		for _, e := range list {
			errs = append(errs, root.RemoveAll(e.Name()))
		}
		_ = root.Close()
	}
	return errors.Join(errs...)
}

// RemoteOnly: aqui não há arquivo só na nuvem.
func RemoteOnly(fs.FileInfo) bool { return false }
