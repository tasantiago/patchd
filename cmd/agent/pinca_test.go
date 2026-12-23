package main

import (
	"bytes"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/tasantiago/patchd/internal/credential"
)

// A instalação pela Descoberta grava a CA numa pasta que ela mesma apaga no fim: o serviço tem de ficar
// com uma cópia, senão não sobe no próximo boot.
func TestCADeUmaPastaDePassagemFicaNaPastaDeDados(t *testing.T) {
	passagem, dados := t.TempDir(), t.TempDir()
	origem := filepath.Join(passagem, "ca.crt")
	ca := caDeTeste(t)
	if err := os.WriteFile(origem, ca, 0o600); err != nil {
		t.Fatal(err)
	}
	args := []string{"-checkin-interval", "30m", "-ca-file", origem, "-log-level", "debug"}
	cfg := agentConfig{CAFile: origem, DataDir: dados}
	got, mudou, err := pinCA(&cfg, args)
	copia := filepath.Join(dados, credential.ServerCAFile)
	if quer := []string{"-checkin-interval", "30m", "-log-level", "debug", "-ca-file", copia}; err != nil || mudou || !slices.Equal(got, quer) || cfg.CAFile != copia {
		t.Fatalf("%q %v %v (%s)", got, mudou, err, cfg.CAFile)
	}
	if err := os.RemoveAll(passagem); err != nil {
		t.Fatal(err)
	}
	if rt, n, err := agentTransport(cfg.CAFile); err != nil || rt == nil || n != 1 {
		t.Fatalf("depois de a pasta sumir: %d %v", n, err)
	}

	// A atualização do agente roda o install com as opções do serviço: nada muda.
	if again, mudou, err := pinCA(&cfg, got); err != nil || mudou || !slices.Equal(again, got) {
		t.Errorf("de novo: %q %v %v", again, mudou, err)
	}

	// O script de boot com a CA nova no compartilhamento: a cópia é trocada, e o serviço reinicia.
	outra := filepath.Join(t.TempDir(), "ca.crt")
	nova := caDeTeste(t)
	if err := os.WriteFile(outra, nova, 0o600); err != nil {
		t.Fatal(err)
	}
	cfg.CAFile = outra
	if _, mudou, err := pinCA(&cfg, []string{"-ca-file=" + outra}); err != nil || !mudou {
		t.Errorf("CA nova: %v %v", mudou, err)
	}
	if b, _ := os.ReadFile(copia); !bytes.Equal(b, nova) {
		t.Error("a cópia não foi trocada")
	}

	// Um arquivo que não é CA não entra.
	if err := os.WriteFile(outra, []byte("nada"), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg.CAFile = outra
	if _, _, err := pinCA(&cfg, nil); err == nil {
		t.Error("aceitou um arquivo sem certificado")
	}
	if b, _ := os.ReadFile(copia); !bytes.Equal(b, nova) {
		t.Error("o arquivo ruim apagou a cópia boa")
	}
}

func TestCADefinitivaFicaOndeEsta(t *testing.T) {
	if filepath.Separator != '/' {
		t.Skip("caminhos do Unix")
	}
	for p, quer := range map[string]bool{"/etc/patchd/ca.crt": true, "/var/lib/patchd/enrollment-ca.crt": true, "/opt/x/ca.crt": true,
		"/tmp/ca.crt": false, "/home/ana.souza/ca.crt": false, "/etc/../tmp/ca.crt": false, "/etcetera/ca.crt": false} {
		if got := permanentCA("linux", p, "/var/lib/patchd"); got != quer {
			t.Errorf("%s: %v", p, got)
		}
	}
}
