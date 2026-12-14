package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func mapa(m map[string]string) Lookup {
	return func(k string) (string, bool) { v, ok := m[k]; return v, ok }
}

func TestStringEDuration(t *testing.T) {
	if got := String(mapa(map[string]string{"X": "  valor  "}), "X", "p"); got != "valor" {
		t.Errorf("String: %q", got)
	}
	for _, m := range []map[string]string{nil, {"X": "   "}} {
		if got := String(mapa(m), "X", "padrão"); got != "padrão" {
			t.Errorf("String sem valor: %q", got)
		}
	}
	if d, err := Duration(mapa(map[string]string{"X": " 1h30m "}), "X", time.Second); err != nil || d != 90*time.Minute {
		t.Errorf("Duration: %v %v", d, err)
	}
	if d, err := Duration(mapa(nil), "X", time.Second); err != nil || d != time.Second {
		t.Errorf("Duration ausente: %v %v", d, err)
	}
	if d, err := Duration(mapa(map[string]string{"X": "15"}), "X", time.Second); err == nil || d != time.Second || !strings.Contains(err.Error(), "X: duração inválida") {
		t.Errorf("Duration sem unidade: %v %v", d, err)
	}
}

// O segredo vem da variável ou do arquivo (_FILE, os secrets do Docker), nunca dos dois; o
// arquivo vazio é erro (um segredo vazio passaria por "sem segredo"), e a mensagem de erro
// não leva o conteúdo.
func TestSecret(t *testing.T) {
	dir := t.TempDir()
	arq := filepath.Join(dir, "segredo")
	if err := os.WriteFile(arq, []byte("  s3gredo-do-arquivo\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	vazio := filepath.Join(dir, "vazio")
	if err := os.WriteFile(vazio, []byte(" \n"), 0o600); err != nil {
		t.Fatal(err)
	}
	for nome, c := range map[string]struct {
		env  map[string]string
		quer string
		erro string
	}{
		"variável":        {map[string]string{"S": "valor-da-variavel"}, "valor-da-variavel", ""},
		"arquivo":         {map[string]string{"S_FILE": " " + arq + " "}, "s3gredo-do-arquivo", ""},
		"nenhum":          {nil, "", ""},
		"vazios":          {map[string]string{"S": "", "S_FILE": " "}, "", ""},
		"os dois":         {map[string]string{"S": "a", "S_FILE": arq}, "", "apenas um entre S e S_FILE"},
		"arquivo vazio":   {map[string]string{"S_FILE": vazio}, "", "o arquivo está vazio"},
		"arquivo ausente": {map[string]string{"S_FILE": filepath.Join(dir, "nao-existe")}, "", "não foi possível ler"},
	} {
		got, err := Secret(mapa(c.env), "S")
		switch {
		case c.erro == "" && (err != nil || got != c.quer):
			t.Errorf("%s: %q %v", nome, got, err)
		case c.erro != "" && (err == nil || !strings.Contains(err.Error(), c.erro) || got != ""):
			t.Errorf("%s: esperava erro %q, veio %q %v", nome, c.erro, got, err)
		case err != nil && strings.Contains(err.Error(), "s3gredo"):
			t.Errorf("%s: o erro mostra o segredo: %v", nome, err)
		}
	}
}

// OptionalSecret: o arquivo vazio desliga (sem erro); o resto é como o Secret.
func TestOptionalSecret(t *testing.T) {
	dir := t.TempDir()
	vazio, cheio := filepath.Join(dir, "vazio"), filepath.Join(dir, "cheio")
	_ = os.WriteFile(vazio, []byte("\n"), 0o600)
	_ = os.WriteFile(cheio, []byte("segredo\n"), 0o600)
	look := func(m map[string]string) Lookup {
		return func(k string) (string, bool) { v, ok := m[k]; return v, ok }
	}
	if v, err := OptionalSecret(look(map[string]string{"X_FILE": vazio}), "X"); v != "" || err != nil {
		t.Errorf("vazio: %q %v", v, err)
	}
	if v, err := OptionalSecret(look(map[string]string{"X_FILE": cheio}), "X"); v != "segredo" || err != nil {
		t.Errorf("cheio: %q %v", v, err)
	}
	if _, err := OptionalSecret(look(map[string]string{"X_FILE": filepath.Join(dir, "falta")}), "X"); err == nil {
		t.Error("arquivo ausente aceito")
	}
	if _, err := OptionalSecret(look(map[string]string{"X_FILE": vazio, "X": "valor"}), "X"); err == nil {
		t.Error("os dois definidos aceitos")
	}
	if v, err := OptionalSecret(look(nil), "X"); v != "" || err != nil {
		t.Errorf("nenhum: %q %v", v, err)
	}
}
