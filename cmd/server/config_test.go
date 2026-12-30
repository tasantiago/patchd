package main

import (
	"io"
	"testing"
)

// A linha de comando vale também para o que o servidor lê pelos parâmetros da tela.
func TestOpcaoDaLinhaDeComandoChegaAosParametros(t *testing.T) {
	env := lookMap(map[string]string{"PATCHD_CATALOG_INTERVAL": "12h", "PATCHD_PANEL_TITLE": "Exemplo"})
	cfg, err := loadServerConfig([]string{"-catalog-interval", "0"}, env, io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	look := cfg.lookup(env)
	if v, _ := look("PATCHD_CATALOG_INTERVAL"); v != "0" {
		t.Errorf("o intervalo do catálogo é %q, e não o da linha de comando", v)
	}
	if v, _ := look("PATCHD_PANEL_TITLE"); v != "Exemplo" {
		t.Errorf("sem a opção, vale o ambiente: %q", v)
	}
}
