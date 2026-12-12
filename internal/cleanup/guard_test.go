//go:build !windows

package cleanup

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/jobs"
)

// O item "restos do patchd" só varre pacotes, tmp e bundles: a credencial e o estado do
// agente, na raiz da pasta de dados, ficam mesmo velhos; uma "pacotes" que é link para fora
// não é seguida.
func TestRestosDoPatchdNaoTocaNaCredencial(t *testing.T) {
	base := t.TempDir()
	dados := filepath.Join(base, "dados")
	fora := filepath.Join(base, "fora")
	for _, d := range []string{filepath.Join(dados, "tmp"), fora} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	velho := time.Now().Add(-30 * 24 * time.Hour)
	for _, p := range []string{filepath.Join(dados, "credential.json"), filepath.Join(dados, "state.json"), filepath.Join(fora, "alvo.bin"),
		filepath.Join(dados, "tmp", "velho.tmp")} {
		if err := os.WriteFile(p, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
		_ = os.Chtimes(p, velho, velho)
	}
	if err := os.Symlink(fora, filepath.Join(dados, "pacotes")); err != nil {
		t.Fatal(err)
	}
	c := New(dados, nil)
	c.free = func() int64 { return -1 }
	if _, err := c.Clean(context.Background(), jobs.CleanupParams{Items: []string{jobs.CleanupPatchd}}); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{filepath.Join(dados, "credential.json"), filepath.Join(dados, "state.json"), filepath.Join(fora, "alvo.bin")} {
		if _, err := os.Stat(p); err != nil {
			t.Errorf("%s saiu: %v", filepath.Base(p), err)
		}
	}
	if _, err := os.Stat(filepath.Join(dados, "tmp", "velho.tmp")); !os.IsNotExist(err) {
		t.Error("o temporário velho ficou")
	}
}

// Os caminhos de proteção da varredura: a raiz que é link não é limpa (e diz por quê); o que
// não é arquivo comum (um fifo) e o que o sistema não deixa apagar contam como pulados.
func TestVarreduraPulaOQueNaoPodeApagar(t *testing.T) {
	base := t.TempDir()
	alvo := filepath.Join(base, "alvo")
	if err := os.MkdirAll(alvo, 0o700); err != nil {
		t.Fatal(err)
	}
	velho := time.Now().Add(-72 * time.Hour)
	for _, n := range []string{"a.tmp", "b.tmp"} {
		p := filepath.Join(alvo, n)
		_ = os.WriteFile(p, []byte("12345"), 0o600)
		_ = os.Chtimes(p, velho, velho)
	}
	if err := syscall.Mkfifo(filepath.Join(alvo, "cano"), 0o600); err != nil {
		t.Skip("sem mkfifo:", err)
	}
	_ = os.Chtimes(filepath.Join(alvo, "cano"), velho, velho)
	c := New(base, nil)

	link := filepath.Join(base, "link")
	_ = os.Symlink(alvo, link)
	var rep itemReport
	c.sweep(&rep, link, func(string) error { t.Fatal("apagou pela raiz que é link"); return nil })
	if !strings.Contains(rep.note, "é um link") || rep.files != 0 {
		t.Fatalf("raiz link: %+v", rep)
	}

	rep = itemReport{}
	var apagados []string
	c.sweep(&rep, alvo, func(p string) error {
		if filepath.Base(p) == "b.tmp" {
			return errors.New("em uso")
		}
		apagados = append(apagados, filepath.Base(p))
		return nil
	})
	if rep.files != 1 || rep.freed != 5 || rep.skipped != 2 || len(apagados) != 1 || apagados[0] != "a.tmp" {
		t.Fatalf("pulados: %+v %v", rep, apagados)
	}
}
