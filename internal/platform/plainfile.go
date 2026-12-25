package platform

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
)

// Ler na pasta de outra pessoa. O agente é o sistema, e quem manda na pasta é a conta dela: no lugar do arquivo pode haver um cano (mkfifo),
// que prenderia a leitura para sempre, ou um atalho posto entre a conferência e a abertura. Estas funções não esperam por ninguém e só
// devolvem um arquivo comum.

// ErrNotPlain: há outra coisa no lugar do arquivo ou da pasta.
var ErrNotPlain = errors.New("não é um arquivo comum")

// OpenPlain abre um arquivo comum só para leitura, sem seguir atalho no fim do caminho.
func OpenPlain(path string) (*os.File, error) {
	before, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if !before.Mode().IsRegular() {
		return nil, fmt.Errorf("%s: %w", path, ErrNotPlain)
	}
	f, err := os.OpenFile(path, os.O_RDONLY|noWait|noFollow, 0) // #nosec G304 G703 -- quem chama escolhe o caminho; só leitura, e só arquivo comum
	if err != nil {
		return nil, err
	}
	return same(f, before, path)
}

// OpenPlainIn é o OpenPlain dentro de root: um atalho só vale se não sair dela.
func OpenPlainIn(root *os.Root, name string) (*os.File, error) {
	f, err := root.OpenFile(name, os.O_RDONLY|noWait, 0)
	if err != nil {
		return nil, err
	}
	return check(f, name, fs.FileMode.IsRegular)
}

// OpenDirIn abre uma pasta dentro de root.
func OpenDirIn(root *os.Root, name string) (*os.File, error) {
	f, err := root.OpenFile(name, os.O_RDONLY|noWait, 0)
	if err != nil {
		return nil, err
	}
	return check(f, name, fs.FileMode.IsDir)
}

func check(f *os.File, name string, want func(fs.FileMode) bool) (*os.File, error) {
	fi, err := f.Stat()
	if err == nil && !want(fi.Mode()) {
		err = fmt.Errorf("%s: %w", name, ErrNotPlain)
	}
	if err != nil {
		_ = f.Close()
		return nil, err
	}
	return f, nil
}

// same: o que se abriu é o que se conferiu.
func same(f *os.File, before fs.FileInfo, name string) (*os.File, error) {
	fi, err := f.Stat()
	if err == nil && (!fi.Mode().IsRegular() || !os.SameFile(before, fi)) {
		err = fmt.Errorf("%s: %w", name, ErrNotPlain)
	}
	if err != nil {
		_ = f.Close()
		return nil, err
	}
	return f, nil
}
