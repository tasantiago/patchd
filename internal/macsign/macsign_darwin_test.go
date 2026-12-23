package macsign

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

const programa = `package main

import "fmt"

var versao string

func main() { fmt.Println("roda a", versao) }
`

// O macOS confere a assinatura com o codesign dele, aceita a versão nova no lugar da anterior e roda o programa.
func TestIdentidadeDeVerdade(t *testing.T) {
	dir := t.TempDir()
	for nome, texto := range map[string]string{"main.go": programa, "go.mod": "module exemplo.local/ola\n"} {
		if err := os.WriteFile(filepath.Join(dir, nome), []byte(texto), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	codesign := func(args ...string) (string, error) {
		out, err := exec.Command("/usr/bin/codesign", args...).CombinedOutput()
		return string(out), err
	}
	i, outra := quem(t), &Identity{}
	var err error
	if outra, err = New(append([]byte{9}, chaveDeRelease...)); err != nil {
		t.Fatal(err)
	}
	for _, arch := range []string{"amd64", "arm64"} {
		faz := func(versao string, i *Identity) string {
			exe := filepath.Join(dir, versao+"-"+arch)
			cmd := exec.Command("go", "build", "-trimpath", "-ldflags", "-s -w -X main.versao="+versao, "-o", exe, ".")
			cmd.Dir, cmd.Env = dir, append(os.Environ(), "GOARCH="+arch, "CGO_ENABLED=0", "GOFLAGS=")
			if out, err := cmd.CombinedOutput(); err != nil {
				t.Fatalf("go build: %v: %s", err, out)
			}
			data, err := os.ReadFile(exe)
			if err != nil {
				t.Fatal(err)
			}
			if data, err = i.Sign(data, "patchd-agent"); err != nil {
				t.Fatal(err)
			}
			// Um arquivo novo: o macOS guarda o que já conferiu de um que rodou.
			if err := os.Remove(exe); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(exe, data, 0o700); err != nil { // #nosec G306 -- roda
				t.Fatal(err)
			}
			return exe
		}
		v1, v2, v3 := faz("v1", i), faz("v2", i), faz("v3", outra)
		for _, exe := range []string{v1, v2, v3} {
			if out, err := codesign("--verify", "--strict", "--verbose=4", exe); err != nil {
				t.Errorf("%s: %v: %s", filepath.Base(exe), err, out)
			}
		}
		quer := i.Requirement("patchd-agent")
		if out, err := codesign("-d", "-r-", v1); err != nil || !strings.Contains(out, "designated => "+quer) {
			t.Errorf("%s: requisito: %v: %s", arch, err, out)
		}
		if out, _ := codesign("-d", "--verbose=4", v1); !strings.Contains(out, "(runtime)") || !strings.Contains(out, "Authority=patchd-agent") || !strings.Contains(out, "Identifier=patchd-agent") {
			t.Errorf("%s: %s", arch, out)
		}
		// O que o macOS guardou da v1 vale para a v2, e não para a de outra chave.
		if out, err := codesign("--verify", "-R="+quer, v2); err != nil {
			t.Errorf("%s: a v2 não vale como a v1: %v: %s", arch, err, out)
		}
		if out, err := codesign("--verify", "-R="+quer, v3); err == nil {
			t.Errorf("%s: a de outra chave vale como a v1: %s", arch, out)
		}
		if arch != runtime.GOARCH {
			continue
		}
		if out, err := exec.Command(v2).CombinedOutput(); err != nil || string(out) != "roda a v2\n" {
			t.Errorf("%s: %v: %q", arch, err, out)
		}
	}
}
