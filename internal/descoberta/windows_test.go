package descoberta

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"strings"
	"testing"

	"github.com/tasantiago/patchd/internal/credential"
)

func TestWindowsInstallRejectsInvalidPayload(t *testing.T) {
	for _, in := range []WindowsInstall{
		{IP: "192.0.2.1", Username: "conta", Password: "senha"},                       // sem instalador
		{IP: "localhost", Username: "conta", Password: "senha", Package: []byte("x")}, // só IP: o nome poderia levar a outro lugar
		{IP: "2001:db8::1", Username: "conta", Password: "senha", Package: []byte("x")},
		{IP: "192.0.2.1", Username: "conta", Package: []byte("x")},
	} {
		if err := InstallWindows(context.Background(), in); err == nil || !strings.Contains(err.Error(), "inválida") {
			t.Fatalf("aceitou uma instalação incompleta: %+v: %v", in, err)
		}
	}
}

// O comando passa pelo cmd da estação, entre aspas, e quem olha os processos o vê: ele cabe numa linha, não leva segredo e não se esconde.
func TestComandoDaEstacao(t *testing.T) {
	pkg := []byte("o instalador, com patchd_enr_segredo dentro")
	sum := sha256.Sum256(pkg)
	cmd := WindowsCommand(pkg)
	if len(cmd) > 4000 || strings.ContainsAny(cmd, "%\r\n\t") || strings.Count(cmd, `"`) != 2 || !strings.HasSuffix(cmd, `exit $code"`) {
		t.Errorf("o cmd não leva este comando inteiro: %d caracteres\n%s", len(cmd), cmd)
	}
	for _, r := range cmd {
		if r > 126 {
			t.Fatalf("a página de código da estação trocaria o %q", r)
		}
	}
	for _, quer := range []string{hex.EncodeToString(sum[:]), "-ExecutionPolicy RemoteSigned", "msiexec.exe /i $msi /qn", `patchd\` + credential.FileName, "$code = 3"} {
		if !strings.Contains(cmd, quer) {
			t.Errorf("faltou %q em\n%s", quer, cmd)
		}
	}
	for _, ruim := range []string{"segredo", "encoded", "base64", "bypass", "hidden", " iex", "invoke-expression", "download"} {
		if strings.Contains(strings.ToLower(cmd), ruim) {
			t.Errorf("%q no comando da estação", ruim)
		}
	}
	if exitNotEnrolled != 3 {
		t.Error("o código de quem não se registrou mudou no Go, e não no script")
	}
}

func TestSpecContains(t *testing.T) {
	s, err := ParseSpec("192.0.2.10-20")
	if err != nil {
		t.Fatal(err)
	}
	for ip, want := range map[string]bool{"192.0.2.10": true, "192.0.2.20": true, "192.0.2.9": false, "192.0.2.21": false, "::1": false, "invalid": false} {
		if got := s.Contains(ip); got != want {
			t.Errorf("%s: %t", ip, got)
		}
	}
}
