// Package x11test abre um servidor X de verdade para os testes: o Xvfb, que não precisa de tela.
package x11test

import (
	"bufio"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// field é um campo do arquivo do cookie: o tamanho e o texto.
func field(s string) string {
	return string([]byte{byte(len(s) >> 8), byte(len(s))}) + s // #nosec G115 -- textos curtos, escritos aqui
}

const kind = "MIT-MAGIC-COOKIE-1"

// Layout troca a disposição do teclado, com o setxkbmap de verdade: "-layout", "br". Sem ele no computador, o teste não roda. O setxkbmap só usa o
// cookie que tem o nome deste computador, ou o de qualquer um.
func Layout(t testing.TB, display string, args ...string) {
	t.Helper()
	bin, err := exec.LookPath("setxkbmap")
	if err != nil {
		t.Skip("sem o setxkbmap")
	}
	any := filepath.Join(t.TempDir(), "auth")
	if err := os.WriteFile(any, []byte("\xff\xff"+field("")+field("")+field(kind)+field("cookie-de-teste-")), 0o600); err != nil {
		t.Fatal(err)
	}
	// #nosec G204 -- só nos testes: o setxkbmap deste computador
	cmd := exec.Command(bin, append([]string{"-display", display}, args...)...)
	cmd.Env = append(os.Environ(), "XAUTHORITY="+any)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("o setxkbmap não trocou: %v %s", err, out)
	}
}

// Start abre o servidor com uma tela do tamanho dado ("1280x720x24"), protegida por um cookie, até o fim do teste. Sem o Xvfb no computador, o
// teste não roda. No arquivo do cookie há também o de outra tela e o de outro tipo.
func Start(t testing.TB, size string) (display, xauthority string) {
	t.Helper()
	bin, err := exec.LookPath("Xvfb")
	if err != nil {
		t.Skip("sem o Xvfb")
	}
	xauthority = filepath.Join(t.TempDir(), "auth")
	text := "\x01\x00" + field("outro") + field("99") + field(kind) + field("cookie-de-outra-") +
		"\x01\x00" + field("note") + field("") + field("XDM-AUTHORIZATION-1") + field("0123456789abcdef") +
		"\x01\x00" + field("note") + field("") + field(kind) + field("cookie-de-teste-")
	if err := os.WriteFile(xauthority, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	// #nosec G204 -- só nos testes: o Xvfb deste computador, com argumentos escritos aqui
	cmd := exec.Command(bin, "-displayfd", "3", "-screen", "0", size, "-auth", xauthority, "-nolisten", "tcp", "-noreset")
	cmd.ExtraFiles = []*os.File{w}
	if err := cmd.Start(); err != nil {
		t.Skip("o Xvfb não abriu:", err)
	}
	_ = w.Close()
	t.Cleanup(func() { _ = cmd.Process.Kill(); _ = cmd.Wait() })
	line := make(chan string, 1)
	go func() { s, _ := bufio.NewReader(r).ReadString('\n'); line <- s }()
	select {
	case s := <-line:
		if s = strings.TrimSpace(s); s != "" {
			return ":" + s, xauthority
		}
		t.Skip("o Xvfb não disse a tela")
	case <-time.After(20 * time.Second):
		t.Skip("o Xvfb demorou")
	}
	return "", ""
}
