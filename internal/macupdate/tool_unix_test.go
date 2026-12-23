//go:build !windows

package macupdate

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// O programa que o agente acompanha, no lugar do softwareupdate: um script que escreve como ele.
func programa(t *testing.T, texto string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "programa")
	if err := os.WriteFile(p, []byte("#!/bin/sh\n"+texto), 0o700); err != nil { // #nosec G306 -- roda
		t.Fatal(err)
	}
	return p
}

func TestAcompanhaOPrograma(t *testing.T) {
	var linhas []string
	var quando []time.Time
	junta := func(s string) { linhas, quando = append(linhas, s), append(quando, time.Now()) }

	// A porcentagem reescreve a mesma linha, sem quebra: cada uma chega na hora, e não no fim. A senha entra pela entrada, a saída
	// de erro vem junto, e a última linha não precisa terminar.
	p := programa(t, `read senha; printf 'Downloading: 1.00%%\r'; sleep 1; printf 'Downloading: 2.00%%\r'; echo "argumentos: $*" >&2; printf 'senha com %s letras, idioma %s' "${#senha}" "$LC_ALL"`)
	if err := follow(t.Context(), time.Minute, p, "segredo 1\n", junta, "--download", "macOS 26"); err != nil {
		t.Fatal(err)
	}
	if quer := []string{"Downloading: 1.00%", "Downloading: 2.00%", "argumentos: --download macOS 26", "senha com 9 letras, idioma C"}; !slices.Equal(linhas, quer) {
		t.Fatalf("%q", linhas)
	}
	if d := quando[1].Sub(quando[0]); d < 700*time.Millisecond {
		t.Errorf("a segunda porcentagem chegou %s depois da primeira: vieram juntas", d)
	}

	// O código de saída chega a quem chamou, depois da última linha.
	linhas = nil
	if err := follow(t.Context(), time.Minute, programa(t, "echo No such update; exit 2"), "", junta); err == nil || !strings.Contains(err.Error(), "exit status 2") || !slices.Equal(linhas, []string{"No such update"}) {
		t.Errorf("%v %q", err, linhas)
	}

	// Uma linha maior que o limite não segura o programa.
	linhas = nil
	if err := follow(t.Context(), time.Minute, programa(t, `awk 'BEGIN { for (i = 0; i < 300000; i++) printf "0123456789" }'; echo; echo fim`), "", junta); err != nil {
		t.Errorf("linha enorme: %v", err)
	}

	// O prazo encerra o programa, e diz que foi o prazo.
	ini := time.Now()
	if err := follow(t.Context(), 300*time.Millisecond, programa(t, "exec sleep 30"), "", junta); err == nil || !strings.Contains(err.Error(), "passou de") || time.Since(ini) > 10*time.Second {
		t.Errorf("prazo: %v em %s", err, time.Since(ini))
	}
	// Quem chamou desistiu: não é o prazo.
	ctx, cancel := context.WithCancel(t.Context())
	time.AfterFunc(200*time.Millisecond, cancel)
	if err := follow(ctx, time.Minute, programa(t, "exec sleep 30"), "", junta); err == nil || strings.Contains(err.Error(), "passou de") {
		t.Errorf("cancelado: %v", err)
	}
	if err := follow(t.Context(), time.Minute, "/nao/existe", "", junta); err == nil {
		t.Error("um programa que não existe não deu erro")
	}
}
