//go:build !windows

package api

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// O script do instalador, rodado de verdade com um agente de mentira: os argumentos chegam inteiros, o código de saída é o dele, e o
// que ele escreveu fica no registro.
func TestScriptDoInstaladorDoMac(t *testing.T) {
	const url = "https://patchd.exemplo:8443/a'b $(x) c"
	for nome, sai := range map[string]string{"deu certo": "0", "não deu": "3"} {
		dir := t.TempDir()
		log := filepath.Join(dir, "log.txt")
		s := macInstallScript(url, "203.0.113.10:8443", true)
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
		quer := "[install]\n[-server]\n[" + url + "]\n[-enroll-token-file]\n[./registro.token]\n[-ca-file]\n[./ca.crt]\n[-relay]\n[203.0.113.10:8443]\nfalhou aqui\n"
		if string(b) != quer || !strings.HasSuffix(string(out), "falhou aqui\n") {
			t.Errorf("%s: %q; na tela %q", nome, b, out)
		}
	}
}
