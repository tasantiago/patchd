//go:build linux || darwin

package main

import (
	"os"
	"path/filepath"
	"testing"
)

// writeRootFile: cria a pasta, grava com as permissões pedidas, troca o arquivo de uma vez e
// não deixa o temporário para trás. Precisa de root (o chown para root).
func TestGravacaoDeArquivoDeRoot(t *testing.T) {
	if os.Geteuid() != 0 {
		t.Skip("precisa de root (chown)")
	}
	dir := filepath.Join(t.TempDir(), "sub", "pasta")
	path := filepath.Join(dir, "patchd.service")
	if err := writeRootFile(path, []byte("um"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := writeRootFile(path, []byte("dois"), 0o600); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(path)
	info, _ := os.Stat(path)
	if string(b) != "dois" || info.Mode().Perm() != 0o600 {
		t.Errorf("conteúdo %q, permissão %v", b, info.Mode().Perm())
	}
	if l, _ := os.ReadDir(dir); len(l) != 1 {
		t.Errorf("sobrou temporário: %d arquivos", len(l))
	}
	if err := removeIfExists(path); err != nil {
		t.Fatal(err)
	}
	if err := removeIfExists(path); err != nil {
		t.Errorf("remover o que não existe: %v", err)
	}
}
