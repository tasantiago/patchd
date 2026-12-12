package credential

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// O servidor da credencial: o endereço atual ou o anterior (depois de um job server_url), sem
// diferença de maiúsculas nem da barra no fim; vazio nunca bate (nem com um anterior vazio).
func TestServidorDaCredencial(t *testing.T) {
	c := Credential{ServerURL: "https://patchd.exemplo.local:8443/"}
	for url, quer := range map[string]bool{"https://patchd.exemplo.local:8443": true, " HTTPS://PATCHD.EXEMPLO.LOCAL:8443// ": true,
		"https://outro.exemplo.local:8443": false, "": false, "   ": false} {
		if c.Matches(url) != quer {
			t.Errorf("%q: esperado %v", url, quer)
		}
	}
	c.PreviousServerURL = "https://antigo.exemplo.local:8443"
	if !c.Matches("https://antigo.exemplo.local:8443/") || !c.Matches("https://patchd.exemplo.local:8443") {
		t.Error("o anterior ou o atual não bateu")
	}
}

// O segredo regravado: troca o conteúdo inteiro, fica só para o dono (Unix) e não sobra
// arquivo temporário; se a gravação final falha, o temporário sai também.
func TestSegredoRegravadoSemSobras(t *testing.T) {
	dir := t.TempDir()
	for _, v := range []string{"primeira versão longa\n", "segunda\n"} {
		if err := SaveSecret(dir, FileName, []byte(v)); err != nil {
			t.Fatal(err)
		}
	}
	p := filepath.Join(dir, FileName)
	if b, _ := os.ReadFile(p); string(b) != "segunda\n" {
		t.Fatalf("conteúdo: %q", b)
	}
	if runtime.GOOS != "windows" {
		if info, err := os.Stat(p); err != nil || info.Mode().Perm() != 0o600 {
			t.Fatalf("permissão: %v %v", info.Mode(), err)
		}
	}
	sobras := func() []string {
		var out []string
		es, _ := os.ReadDir(dir)
		for _, e := range es {
			if strings.HasPrefix(e.Name(), ".segredo-") {
				out = append(out, e.Name())
			}
		}
		return out
	}
	if s := sobras(); len(s) != 0 {
		t.Fatalf("sobrou temporário: %v", s)
	}
	// O destino é uma pasta (com conteúdo): o rename falha, e o temporário não fica.
	if err := os.MkdirAll(filepath.Join(dir, BoxKeyFile, "dentro"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := SaveSecret(dir, BoxKeyFile, []byte("chave")); err == nil {
		t.Fatal("gravou por cima de uma pasta")
	}
	if s := sobras(); len(s) != 0 {
		t.Fatalf("sobrou temporário depois da falha: %v", s)
	}
}
