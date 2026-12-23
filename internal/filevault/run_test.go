//go:build !windows

package filevault

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestRodar(t *testing.T) {
	got, err := run(t.Context(), "entrada", "", "/bin/sh", "-c", `echo "$LC_ALL"; cat; echo erro >&2; exit 3`)
	if err == nil || got != "C\nentradaerro\n" {
		t.Errorf("%q %v", got, err)
	}
	arq := filepath.Join(t.TempDir(), "nova")
	if err := os.WriteFile(arq, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	// O agente para no meio: o comando continua, e termina de escrever a chave.
	ctx, cancel := context.WithCancel(t.Context())
	time.AfterFunc(200*time.Millisecond, cancel)
	got, err = run(ctx, "chave", arq, "/bin/sh", "-c", `sleep 1; cat; echo erro >&2; ps -o pgid= -p $$; echo $$`)
	b, _ := os.ReadFile(arq)
	st, serr := os.Stat(arq)
	f := strings.Fields(strings.TrimPrefix(string(b), "chave"))
	if err != nil || got != "erro\n" || serr != nil || st.Mode().Perm() != 0o600 || len(f) != 2 || f[0] != f[1] {
		t.Errorf("%q %v; no arquivo %q, %v", got, err, b, st)
	}
	// O que já tem uma chave não se perde.
	if _, err := run(t.Context(), "", arq, "/bin/sh", "-c", "echo outra"); err == nil {
		t.Error("escreveu por cima")
	}
	if depois, _ := os.ReadFile(arq); string(depois) != string(b) {
		t.Errorf("mudou: %q", depois)
	}
	if _, err := run(ctx, "", "", "/bin/sh", "-c", "sleep 5"); err == nil {
		t.Error("sem o arquivo, o comando para com o agente")
	}
}
