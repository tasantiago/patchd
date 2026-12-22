//go:build windows

package bait

import (
	"os"

	"golang.org/x/sys/windows"
)

// own: no Windows, a isca herda a permissão da pasta do usuário, que já o deixa mexer nela.
func own(*os.Root, string, Home) error { return nil }

func hide(path string) {
	p, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return
	}
	if a, err := windows.GetFileAttributes(p); err == nil {
		_ = windows.SetFileAttributes(p, a|windows.FILE_ATTRIBUTE_HIDDEN)
	}
}

func openPlain(root *os.Root, name string) (*os.File, error) { return root.Open(name) }

// OwnerOf: só se confere que a pasta existe.
func OwnerOf(dir string) (uid, gid int, ok bool) {
	i, err := os.Lstat(dir)
	return 0, 0, err == nil && i.IsDir()
}
