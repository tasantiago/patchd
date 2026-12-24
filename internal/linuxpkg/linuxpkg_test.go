package linuxpkg

import (
	"bytes"
	"crypto/rand"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func pacote(t *testing.T) Package {
	t.Helper()
	programa := make([]byte, 300_001) // ímpar, e que não comprime: o alinhamento conta
	if _, err := rand.Read(programa); err != nil {
		t.Fatal(err)
	}
	return Package{Name: "patchd-agente", Version: "0.90.0", Build: "20261224073100", Arch: "amd64", Title: "Agente da equipe de TI", About: "Registra este computador.\n\nMantém o sistema atualizado.",
		Dir: "/usr/lib/patchd-instalador", At: time.Date(2026, 12, 24, 7, 31, 0, 0, time.UTC),
		Install: "#!/bin/sh\necho instalou\n", Remove: "#!/bin/sh\necho saiu\n",
		Files: []File{{Name: "patchd-agent", Mode: 0o755, Data: programa}, {Name: "registro.token", Mode: 0o600, Data: []byte("segredo"), Goes: true}, {Name: "ca.crt", Mode: 0o644, Data: []byte("-----BEGIN\n")}}}
}

// roda um programa que o computador talvez não tenha: sem ele, o teste pula.
func roda(t *testing.T, nome string, args ...string) string {
	t.Helper()
	bin, err := exec.LookPath(nome)
	if err != nil {
		t.Skip("sem o " + nome)
	}
	cmd := exec.Command(bin, args...) // #nosec G204 -- só nos testes, com argumentos daqui
	cmd.Env = append(os.Environ(), "LC_ALL=C.UTF-8")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("%s %q: %v\n%s", nome, args, err, out)
	}
	return string(out)
}

func confere(t *testing.T, onde, texto string, quer ...string) {
	t.Helper()
	for _, q := range quer {
		if !strings.Contains(texto, q) {
			t.Errorf("%s, faltou %q em:\n%s", onde, q, texto)
		}
	}
}

func TestDebPeloDpkg(t *testing.T) {
	p := pacote(t)
	dir := t.TempDir()
	arq := filepath.Join(dir, p.DebName())
	if p.DebName() != "patchd-agente_0.90.0_amd64.deb" {
		t.Error(p.DebName())
	}
	var b bytes.Buffer
	if err := p.WriteDeb(&b); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(arq, b.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	confere(t, "os dados", roda(t, "dpkg-deb", "-I", arq), "Package: patchd-agente", "Version: 0.90.0+20261224073100", "Architecture: amd64", "Installed-Size: 293", "Description: Agente da equipe de TI", " .\n  Mantém o sistema", "postinst", "prerm")
	lista := roda(t, "dpkg-deb", "-c", arq)
	confere(t, "a lista", lista, "-rwxr-xr-x root/root    300001", "-rw------- root/root         7", "./usr/lib/patchd-instalador/registro.token", "drwxr-xr-x root/root", "./usr/lib/patchd-instalador/\n")
	fora := filepath.Join(dir, "fora")
	roda(t, "dpkg-deb", "-x", arq, fora)
	if got, err := os.ReadFile(filepath.Join(fora, p.Dir, "patchd-agent")); err != nil || !bytes.Equal(got, p.Files[0].Data) { // #nosec G304 -- pasta do teste
		t.Errorf("o programa não saiu igual: %d bytes, %v", len(got), err)
	}
	if s := roda(t, "dpkg-deb", "-I", arq, "postinst"); s != p.Install {
		t.Errorf("%q", s)
	}
}

func TestRPMPeloRpm(t *testing.T) {
	p := pacote(t)
	p.Arch = "arm64"
	if p.RPMName() != "patchd-agente-0.90.0.aarch64.rpm" {
		t.Error(p.RPMName())
	}
	p.Arch = "amd64"
	dir := t.TempDir()
	arq := filepath.Join(dir, p.RPMName())
	var b bytes.Buffer
	if err := p.WriteRPM(&b); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(arq, b.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	confere(t, "a conferência", roda(t, "rpm", "-Kv", "--nosignature", arq), "Header SHA256 digest: OK", "Payload SHA256 digest: OK")
	confere(t, "os dados", roda(t, "rpm", "-qpi", "--nosignature", arq), "patchd-agente", "0.90.0", "20261224073100", "x86_64", "Agente da equipe de TI", "Mantém o sistema atualizado.")
	confere(t, "os scripts", roda(t, "rpm", "-qp", "--nosignature", "--scripts", arq), "postinstall scriptlet (using /bin/sh)", "echo instalou", "preuninstall scriptlet (using /bin/sh)", "echo saiu")
	confere(t, "a lista", roda(t, "rpm", "-qplv", "--nosignature", arq), "drwxr-xr-x", "/usr/lib/patchd-instalador\n", "-rwxr-xr-x", "300001", "-rw-------", "/usr/lib/patchd-instalador/registro.token")
	confere(t, "o que pede", roda(t, "rpm", "-qpR", "--nosignature", arq), "/bin/sh", "rpmlib(PayloadFilesHavePrefix) <= 4.0-1", "systemd")
	cpio := filepath.Join(dir, "conteudo.cpio")
	out, err := exec.Command("rpm2cpio", arq).Output() // #nosec G204 -- só nos testes
	if err != nil {
		t.Skip("sem o rpm2cpio:", err)
	}
	if err := os.WriteFile(cpio, out, 0o600); err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(out, p.Files[0].Data) || !bytes.Contains(out, []byte("segredo")) {
		t.Error("o conteúdo não saiu igual")
	}
}

func TestPacoteInvalidoNaoSai(t *testing.T) {
	for nome, muda := range map[string]func(*Package){
		"nome":          func(p *Package) { p.Name = "Agente TI" },
		"versão":        func(p *Package) { p.Version = "0.90.0-rc1" },
		"número":        func(p *Package) { p.Build = "a" },
		"processador":   func(p *Package) { p.Arch = "386" },
		"título":        func(p *Package) { p.Title = "uma\nDepends: outro" },
		"script":        func(p *Package) { p.Install = "echo" },
		"pasta":         func(p *Package) { p.Dir = "/usr/../etc" },
		"pasta de fora": func(p *Package) { p.Dir = "/etc" },
		"arquivo":       func(p *Package) { p.Files[0].Name = "../x" },
	} {
		p := pacote(t)
		muda(&p)
		var b bytes.Buffer
		if err := p.WriteDeb(&b); err == nil || b.Len() != 0 {
			t.Errorf("%s: o .deb saiu", nome)
		}
		if err := p.WriteRPM(&b); err == nil || b.Len() != 0 {
			t.Errorf("%s: o .rpm saiu", nome)
		}
	}
}
