package linuxmedia

import (
	"os/exec"
	"runtime"
	"strings"
	"testing"
)

func TestResumoDaSenha(t *testing.T) {
	// O exemplo da especificação.
	if g := sha512Crypt("Hello world!", "saltstring"); g != "$6$saltstring$svn8UoSVapNtMuq1ukKS4tPQd8iKwSMHWjl/O817G3uBnIFNjnQJuesI68u4OTLiBFdcbYEdFCoEOfaS35inz1" {
		t.Fatalf("%s", g)
	}
	if a, b := HashPassword("x"), HashPassword("x"); a == b || len(a) != 3+16+1+86 {
		t.Errorf("%s %s", a, b)
	}
	openssl, err := exec.LookPath("openssl")
	if err != nil {
		t.Skip("sem o openssl para comparar")
	}
	for _, senha := range []string{"a", "uma-senha-Bem-Comprida-23456789-uma-senha-Bem-Comprida-23456789-uma-senha", "çedilha", strings.Repeat("k", 64)} {
		if runtime.GOOS == "windows" && senha == "çedilha" { // o openssl de lá recebe o acento em outra codificação
			continue
		}
		o, err := exec.Command(openssl, "passwd", "-6", "-salt", "abcdefgh12345678", senha).Output()
		if err != nil {
			t.Skip("este openssl não faz o -6")
		}
		if q, g := strings.TrimSpace(string(o)), sha512Crypt(senha, "abcdefgh12345678"); g != q {
			t.Errorf("%q: %s, quero %s", senha, g, q)
		}
	}
}
