package macpkg

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// O Mac de verdade abre o pacote; como root, num descartável, também o instala.
func TestPacoteDeVerdade(t *testing.T) {
	dir := t.TempDir()
	marca := filepath.Join(dir, "instalado.txt")
	p := Package{ID: "com.exemplo.teste-patchd-pkg", Version: "1.2.3", Title: "Teste do patchd", Welcome: "Teste.", At: time.Now(),
		Script: "#!/bin/sh\ncd \"$(dirname \"$0\")\" || exit 1\n{ id -u; cat segredo; stat -f '%Lp %u' segredo; ./programa; uname -m; sysctl -n sysctl.proc_translated 2>/dev/null; } > '" + marca + "' 2>&1\nexit 0\n",
		Files:  []File{{Name: "segredo", Size: 4, Data: strings.NewReader("tok\n")}, {Name: "programa", Exec: true, Size: 21, Data: strings.NewReader("#!/bin/sh\necho rodou\n")}}}
	pkg := filepath.Join(dir, "teste.pkg")
	f, err := os.Create(pkg)
	if err != nil {
		t.Fatal(err)
	}
	if err := p.Write(f); err != nil {
		t.Fatal(err)
	}
	_ = f.Close()
	roda := func(nome string, args ...string) string {
		out, err := exec.Command(nome, args...).CombinedOutput()
		t.Logf("%s %s: %v\n%s", nome, strings.Join(args, " "), err, out)
		if err != nil && !strings.Contains(string(out), "no signature") {
			t.Errorf("%s: %v", nome, err)
		}
		return string(out)
	}
	aberto := filepath.Join(dir, "aberto")
	roda("/usr/sbin/pkgutil", "--expand-full", pkg, aberto)
	if b, err := os.ReadFile(filepath.Join(aberto, "instalador.pkg", "Scripts", "programa")); err != nil || !strings.HasPrefix(string(b), "#!/bin/sh") {
		t.Errorf("o macOS não abriu os scripts: %v %q", err, b)
	}
	roda("/usr/sbin/pkgutil", "--check-signature", pkg)
	if out := roda("/usr/sbin/installer", "-pkginfo", "-pkg", pkg); !strings.Contains(out, "Teste do patchd") {
		t.Errorf("o Instalador não leu o título: %q", out)
	}
	if os.Geteuid() != 0 || os.Getenv("PATCHD_TEST_CORRECOES") != "1" {
		t.Skip("instalar precisa de root e de um Mac descartável (PATCHD_TEST_CORRECOES=1)")
	}
	// Baixado por um navegador, o arquivo leva a marca da quarentena: pelo Terminal, instala assim mesmo.
	roda("/usr/bin/xattr", "-w", "com.apple.quarantine", "0083;00000000;Safari;", pkg)
	roda("/usr/sbin/installer", "-pkg", pkg, "-target", "/")
	b, err := os.ReadFile(marca)
	linhas := strings.Split(strings.TrimSpace(string(b)), "\n")
	if err != nil || len(linhas) < 5 || strings.Join(linhas[:4], "|") != "0|tok|600 0|rodou" || len(linhas) > 5 && linhas[5] != "0" {
		t.Errorf("o script do pacote: %v %q", err, linhas)
	}
}
