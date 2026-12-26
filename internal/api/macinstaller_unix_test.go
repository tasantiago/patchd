//go:build !windows

package api

import (
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"testing/iotest"
)

// O script do instalador, rodado de verdade com um agente de mentira: os argumentos chegam inteiros, o código de saída é o dele, e o
// que ele escreveu fica no registro.
func TestScriptDoInstaladorDoMac(t *testing.T) {
	const url = "https://patchd.exemplo:8443/a'b $(x) c"
	for nome, sai := range map[string]string{"deu certo": "0", "não deu": "3"} {
		dir := filepath.Join(t.TempDir(), "pasta com espaço")
		_ = os.Mkdir(dir, 0o700)
		log := filepath.Join(t.TempDir(), "log.txt")
		s := macInstallScript(url, "203.0.113.10:8443", true, true)
		if n := strings.Count(s, "/Library/Logs/patchd-instalacao.log"); n != 1 {
			t.Fatalf("o registro aparece %d vezes", n)
		}
		s = strings.Replace(s, "/Library/Logs/patchd-instalacao.log", log, 1)
		s = strings.Replace(s, "/usr/sbin/sysctl", "false", 1) // o Mac com Intel não conhece a chave
		_ = os.WriteFile(filepath.Join(dir, "postinstall"), []byte(s), 0o700)
		_ = os.WriteFile(filepath.Join(dir, "patchd-agent-darwin-amd64"), []byte("#!/bin/sh\nfor a in \"$@\"; do echo \"[$a]\"; done\necho falhou aqui >&2\nexit "+sai+"\n"), 0o700)
		cmd := exec.Command("/bin/sh", filepath.Join(dir, "postinstall"))
		cmd.Dir = "/"
		out, err := cmd.CombinedOutput()
		if got := cmd.ProcessState.ExitCode(); (sai == "0") != (err == nil) || sai != "0" && got != 3 {
			t.Errorf("%s: saiu com %d", nome, got)
		}
		b, _ := os.ReadFile(log)
		// Os arquivos vão com o caminho completo: o agente recusa a CA de outro jeito.
		quer := "[install]\n[-server]\n[" + url + "]\n[-enroll-token-file]\n[" + dir + "/registro.token]\n[-ca-file]\n[" + dir + "/ca.crt]\n[-relay]\n[203.0.113.10:8443]\n[-wait-enroll]\nfalhou aqui\n"
		if string(b) != quer || !strings.HasSuffix(string(out), "falhou aqui\n") {
			t.Errorf("%s: %q; na tela %q", nome, b, out)
		}
	}
}

// O texto que diz se o agente publicado conhece uma opção é achado em qualquer lugar do arquivo, também cortado entre duas leituras.
func TestContainsText(t *testing.T) {
	const texto = "wait-enroll"
	for _, antes := range []int{0, 1, 1<<20 - 11, 1<<20 - 5, 1<<20 - 1, 1 << 20, 1<<20 + 1, 3<<20 - 7} {
		corpo := strings.Repeat("x", antes) + texto + "yy"
		for nome, r := range map[string]io.Reader{"inteiro": strings.NewReader(corpo), "aos pedaços": iotest.HalfReader(strings.NewReader(corpo))} {
			if ok, err := containsText(r, texto); !ok || err != nil {
				t.Errorf("depois de %d bytes, %s: %t %v", antes, nome, ok, err)
			}
		}
	}
	for nome, corpo := range map[string]string{"vazio": "", "pela metade": strings.Repeat("x", 1<<20-5) + "wait-enrol", "outro": strings.Repeat("wait-enrol ", 200_000)} {
		if ok, err := containsText(strings.NewReader(corpo), texto); ok || err != nil {
			t.Errorf("%s: %t %v", nome, ok, err)
		}
	}
	if ok, err := containsText(iotest.ErrReader(io.ErrClosedPipe), texto); ok || !errors.Is(err, io.ErrClosedPipe) {
		t.Errorf("a leitura que falha: %t %v", ok, err)
	}
}
