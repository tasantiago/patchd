package config

import (
	"errors"
	"flag"
	"strings"
	"testing"
	"time"
)

// A ajuda das opções em português: o tipo traduzido, o padrão (texto entre aspas; a booleana
// desligada sem padrão) e a descrição de várias linhas alinhada; e o UsageError deixa o
// errors.Is achar o flag.ErrHelp.
func TestAjudaEmPortugues(t *testing.T) {
	fs := flag.NewFlagSet("patchd-teste", flag.ContinueOnError)
	var out strings.Builder
	fs.SetOutput(&out)
	fs.String("server", "https://patchd.exemplo.local", "o endereço do servidor")
	fs.Duration("interval", time.Hour, "o intervalo do check-in")
	fs.Int("workers", 4, "quantos ao mesmo tempo")
	fs.Bool("debug", false, "mais detalhe no log")
	fs.Bool("tls", true, "exige TLS")
	fs.String("token", "", "o `segredo` de registro\nlido uma vez")
	SetUsage(fs)
	err := fs.Parse([]string{"-h"})
	if !errors.Is(err, flag.ErrHelp) {
		t.Fatalf("parse -h: %v", err)
	}
	got := out.String()
	for _, quer := range []string{
		"Uso de patchd-teste:\n",
		"  -server texto\n    \to endereço do servidor (padrão \"https://patchd.exemplo.local\")\n",
		"  -interval duração\n    \to intervalo do check-in (padrão 1h0m0s)\n",
		"  -workers número\n    \tquantos ao mesmo tempo (padrão 4)\n",
		"  -debug\n    \tmais detalhe no log\n",
		"  -tls\n    \texige TLS (padrão true)\n",
		"  -token segredo\n    \to segredo de registro\n    \tlido uma vez\n",
	} {
		if !strings.Contains(got, quer) {
			t.Errorf("ajuda sem %q:\n%s", quer, got)
		}
	}
	for _, ingles := range []string{"Usage", "default", "string", "duration"} {
		if strings.Contains(got, ingles) {
			t.Errorf("ajuda com %q em inglês:\n%s", ingles, got)
		}
	}
	ue := &UsageError{Err: err}
	if !errors.Is(ue, flag.ErrHelp) || ue.Error() != flag.ErrHelp.Error() {
		t.Errorf("UsageError: %v", ue)
	}
}
