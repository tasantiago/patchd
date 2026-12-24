package platform

import (
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// systemdDeMentira roda o que vem depois do "--", com a entrada e as saídas que recebeu, como o systemd faria.
func systemdDeMentira(t *testing.T) {
	t.Helper()
	p := filepath.Join(t.TempDir(), "systemd-run")
	if err := os.WriteFile(p, []byte("#!/bin/sh\nwhile [ \"$1\" != -- ]; do shift; done; shift; exec \"$@\"\n"), 0o700); err != nil { // #nosec G306 -- um programa de teste
		t.Fatal(err)
	}
	antes := systemdRun
	systemdRun = p
	t.Cleanup(func() { systemdRun = antes })
}

type repasse func(args []string, stdin, stdout, stderr *os.File) int

// passa roda com canos, como o agente, e junta o que saiu. juntas: as duas saídas no mesmo cano.
func passa(t *testing.T, f repasse, entrada string, juntas bool, args ...string) (code int, out, errs string) {
	t.Helper()
	cano := func() (*os.File, *os.File) {
		r, w, err := os.Pipe()
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = r.Close(); _ = w.Close() })
		return r, w
	}
	ir, iw := cano()
	or, ow := cano()
	er, ew := cano()
	le := func(r io.Reader) chan string {
		c := make(chan string, 1)
		go func() { b, _ := io.ReadAll(r); c <- string(b) }()
		return c
	}
	co, ce := le(or), le(er)
	go func() { _, _ = io.WriteString(iw, entrada); _ = iw.Close() }()
	e := ew
	if juntas {
		e = ow
	}
	code = f(args, ir, ow, e)
	_, _ = ow.Close(), ew.Close()
	return code, <-co, <-ce
}

// porSoquetes: o que o programa recebe do systemd quando o agente passa pelo intermediário.
func porSoquetes(t *testing.T, f repasse) repasse {
	return func(args []string, stdin, stdout, stderr *os.File) int {
		in, inThere, err := socketPair()
		if err != nil {
			t.Fatal(err)
		}
		out, outThere, err := socketPair()
		if err != nil {
			t.Fatal(err)
		}
		go func() { _, _ = io.Copy(in, stdin); _ = in.Close() }()
		fim := make(chan struct{})
		go func() { _, _ = io.Copy(stdout, out); close(fim) }()
		code := f(args, inThere, outThere, outThere)
		_, _ = inThere.Close(), outThere.Close()
		<-fim
		return code
	}
}

func TestIntermediario(t *testing.T) {
	systemdDeMentira(t)
	fora := func(args ...string) []string { return append([]string{"--quiet", "--pipe", "--"}, args...) }
	if code, out, errs := passa(t, Relay, "oi\n", false, fora("/bin/sh", "-c", "cat; echo erro >&2; exit 7")...); code != 7 || out != "oi\n" || errs != "erro\n" {
		t.Errorf("%d %q %q", code, out, errs)
	}
	if code, out, _ := passa(t, Relay, "", false, fora("/bin/sh", "-c", "[ -S /dev/stdin ] && [ -S /dev/stdout ] && [ -S /dev/stderr ] && echo soquetes")...); code != 0 || out != "soquetes\n" {
		t.Errorf("nada de canos: %d %q", code, out)
	}
	grande := strings.Repeat("0123456789abcdef", 200_000)
	if code, out, _ := passa(t, Relay, grande, false, fora("/bin/cat")...); code != 0 || out != grande {
		t.Errorf("%d, voltaram %d de %d bytes", code, len(out), len(grande))
	}
	for nome, f := range map[string]struct {
		roda repasse
		args []string
	}{"por fora": {Relay, fora("/bin/sh", "-c", "i=0; while [ $i -lt 300 ]; do echo $i; echo $i >&2; i=$((i+1)); done")},
		"por dentro": {porSoquetes(t, RelayInside), []string{"/bin/sh", "-c", "i=0; while [ $i -lt 300 ]; do echo $i; echo $i >&2; i=$((i+1)); done"}}} {
		_, out, _ := passa(t, f.roda, "", true, f.args...)
		linhas := strings.Fields(out)
		if len(linhas) != 600 || !slices.IsSortedFunc(linhas, func(a, b string) int { return len(a) - len(b) }) || linhas[0] != linhas[1] || linhas[598] != "299" || linhas[599] != "299" {
			t.Errorf("%s: as duas saídas juntas saem fora de ordem: %d linhas, %v", nome, len(linhas), linhas[:min(8, len(linhas))])
		}
	}
	if code, _, errs := passa(t, Relay, "", false, fora("/nao/existe")...); code != 127 || errs == "" {
		t.Errorf("sem o programa: %d %q", code, errs)
	}
	systemdRun = "/nao/existe"
	if code, _, errs := passa(t, Relay, "", false, fora("/bin/true")...); code != exitNoStart || !strings.Contains(errs, "no such file") {
		t.Errorf("sem o systemd-run: %d %q", code, errs)
	}
}

// Dentro da unidade, o programa recebe canos: um script que escreve em /dev/stderr não abre um soquete.
func TestIntermediarioPorDentro(t *testing.T) {
	dentro := porSoquetes(t, RelayInside)
	const script = `cat > /dev/stdout; echo erro > /dev/stderr; [ -p /dev/stdout ] && echo cano; exit 5`
	if code, out, _ := passa(t, dentro, "oi\n", true, "/bin/sh", "-c", script); code != 5 || out != "oi\nerro\ncano\n" {
		t.Errorf("%d %q", code, out)
	}
	for nome, x := range map[string]struct {
		args []string
		code int
	}{"não existe": {[]string{"/nao/existe"}, exitNoStart}, "nada": {nil, exitNoStart}, "morto": {[]string{"/bin/sh", "-c", "kill -9 $$"}, exitSignal + 9}, "bem": {[]string{"/bin/true"}, 0}} {
		if code, _, _ := passa(t, dentro, "", true, x.args...); code != x.code {
			t.Errorf("%s: %d; quero %d", nome, code, x.code)
		}
	}
}

// Um processo que fica para trás com a saída aberta não prende o agente.
func TestIntermediarioComProcessoParaTras(t *testing.T) {
	systemdDeMentira(t)
	for nome, f := range map[string]struct {
		roda repasse
		args []string
	}{"por fora": {Relay, []string{"--", "/bin/sh", "-c", "sleep 25 & echo pronto"}}, "por dentro": {porSoquetes(t, RelayInside), []string{"/bin/sh", "-c", "sleep 25 & echo pronto"}}} {
		inicio := time.Now()
		code, out, _ := passa(t, f.roda, "", false, f.args...)
		if code != 0 || out != "pronto\n" || time.Since(inicio) > 15*time.Second {
			t.Errorf("%s: %d %q em %s", nome, code, out, time.Since(inicio))
		}
	}
}

// Com o SELinux, o comando passa pelo próprio agente, duas vezes: uma de cada lado do systemd.
func TestOutsideComSELinux(t *testing.T) {
	c := outside(Unit{Timeout: time.Minute}, "patchd-fora-1-3", "/usr/local/sbin/patchd-agent", "/bin/sh", []string{"-c", "echo $HOME"})
	i := slices.Index(c.Args, "--")
	if c.Name != "/usr/local/sbin/patchd-agent" || c.Args[0] != "fora" || !slices.Contains(c.Args[:i], "--pipe") || c.unit != "patchd-fora-1-3" ||
		!slices.Equal(c.Args[i+1:], []string{"/usr/local/sbin/patchd-agent", "fora-dentro", "/bin/sh", "-c", "echo $$HOME"}) {
		t.Errorf("%+v", c)
	}
	t.Setenv("PATCHD_SERVICE_MANAGER", "")
	if n, a := SystemdRun("--pipe", "--", "/bin/true"); n != systemdRunPath || len(a) != 3 {
		t.Errorf("fora do serviço: %s %q", n, a)
	}
	if self := relayNeeded(); self != "" {
		t.Errorf("fora do serviço: %s", self)
	}
}
