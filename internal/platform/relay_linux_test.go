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

// Dentro da unidade, quem roda é o próprio agente: aqui, este programa de teste.
func init() {
	if len(os.Args) > 1 && os.Args[1] == relayInsideCommand {
		os.Exit(RelayInside(os.Args[2:]))
	}
}

// systemdDeMentira roda o que vem depois do "--" sem entrada nem saída, como o systemd faz numa unidade; com o --pipe, recusa como o SELinux do RHEL 8.
func systemdDeMentira(t *testing.T) {
	t.Helper()
	p := filepath.Join(t.TempDir(), "systemd-run")
	const script = `#!/bin/sh
while [ "$1" != -- ]; do
	if [ "$1" = --pipe ]; then echo "Failed to start transient service unit: Connection reset by peer" >&2; exit 1; fi
	shift
done
shift
"$@" < /dev/null > "$0.saida" 2> "$0.erros"
`
	if err := os.WriteFile(p, []byte(script), 0o700); err != nil { // #nosec G306 -- um programa de teste
		t.Fatal(err)
	}
	antes, pasta := systemdRun, relayDir
	systemdRun, relayDir = p, t.TempDir()
	t.Cleanup(func() {
		if sobra, _ := os.ReadDir(relayDir); len(sobra) > 0 {
			t.Errorf("sobrou em %s: %v", relayDir, sobra)
		}
		systemdRun, relayDir = antes, pasta
	})
}

// passa roda com canos, como o agente, e junta o que saiu. juntas: as duas saídas no mesmo cano.
func passa(t *testing.T, entrada string, juntas bool, args ...string) (code int, out, errs string) {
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
	code = Relay(append([]string{"--quiet", "--wait", "--pipe", "--"}, args...), ir, ow, e)
	_, _ = ow.Close(), ew.Close()
	return code, <-co, <-ce
}

func TestIntermediario(t *testing.T) {
	systemdDeMentira(t)
	if code, out, errs := passa(t, "oi\n", false, "/bin/sh", "-c", "cat; echo erro >&2; exit 7"); code != 7 || out != "oi\n" || errs != "erro\n" {
		t.Errorf("%d %q %q", code, out, errs)
	}
	// Os canos são os do agente: um script que escreve em /dev/stderr abre o dele.
	if code, out, _ := passa(t, "oi\n", true, "/bin/sh", "-c", `cat > /dev/stdout; echo erro > /dev/stderr; [ -p /dev/stdin ] && [ -p /dev/stdout ] && [ -p /dev/stderr ] && echo canos; exit 5`); code != 5 || out != "oi\nerro\ncanos\n" {
		t.Errorf("%d %q", code, out)
	}
	grande := strings.Repeat("0123456789abcdef", 200_000)
	if code, out, _ := passa(t, grande, false, "/bin/cat"); code != 0 || out != grande {
		t.Errorf("%d, voltaram %d de %d bytes", code, len(out), len(grande))
	}
	_, out, _ := passa(t, "", true, "/bin/sh", "-c", "i=0; while [ $i -lt 300 ]; do echo $i; echo $i >&2; i=$((i+1)); done")
	if linhas := strings.Fields(out); len(linhas) != 600 || linhas[0] != "0" || linhas[1] != "0" || linhas[598] != "299" || !slices.IsSortedFunc(linhas, func(a, b string) int { return len(a) - len(b) }) {
		t.Errorf("as duas saídas juntas saem fora de ordem: %d linhas", len(linhas))
	}
	// Os argumentos chegam como saíram, e o ambiente também.
	t.Setenv("PATCHD_TESTE", "um valor")
	if _, out, _ := passa(t, "", false, "/bin/sh", "-c", `echo "$0|$1|$PATCHD_TESTE"`, "com espaço", "--pipe"); out != "com espaço|--pipe|um valor\n" {
		t.Errorf("%q", out)
	}
}

func TestIntermediarioQuandoNaoDa(t *testing.T) {
	systemdDeMentira(t)
	if code, _, errs := passa(t, "", false, "/nao/existe"); code != exitNoStart || !strings.Contains(errs, "no such file") {
		t.Errorf("sem o programa: %d %q", code, errs)
	}
	if code, _, _ := passa(t, "", false, "/bin/sh", "-c", "kill -9 $$"); code == 0 {
		t.Error("morto por um sinal, e disse que foi bem")
	}
	quebrado := filepath.Join(t.TempDir(), "systemd-run")
	if err := os.WriteFile(quebrado, []byte("#!/bin/sh\necho 'Failed to connect to bus' >&2; exit 1\n"), 0o700); err != nil { // #nosec G306 -- um programa de teste
		t.Fatal(err)
	}
	bom := systemdRun
	systemdRun = quebrado // a unidade nem começa: ninguém chama pelo soquete, e o agente não fica esperando
	if code, _, errs := passa(t, "", false, "/bin/true"); code != 1 || errs != "Failed to connect to bus\n" {
		t.Errorf("sem o barramento: %d %q", code, errs)
	}
	systemdRun = "/nao/existe"
	if code, _, errs := passa(t, "", false, "/bin/true"); code != exitNoStart || !strings.Contains(errs, "no such file") {
		t.Errorf("sem o systemd-run: %d %q", code, errs)
	}
	systemdRun, relayDir = bom, "/nao/existe"
	if code, _, errs := passa(t, "", false, "/bin/true"); code != exitNoStart || errs == "" {
		t.Errorf("sem a pasta: %d %q", code, errs)
	}
	relayDir = t.TempDir()
	for nome, args := range map[string][]string{"nada": nil, "sem o programa": {"/nao/existe/s"}, "sem o soquete": {"/nao/existe/s", "/bin/true"}} {
		if code := RelayInside(args); code != exitNoStart {
			t.Errorf("%s: %d", nome, code)
		}
	}
}

// Um processo que fica para trás com a saída aberta não prende o intermediário: quem encerra a unidade é o systemd.
func TestIntermediarioComProcessoParaTras(t *testing.T) {
	systemdDeMentira(t)
	inicio := time.Now()
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = r.Close(); _ = w.Close() }()
	code := Relay([]string{"--", "/bin/sh", "-c", "sleep 25 & echo pronto"}, r, w, w)
	b := make([]byte, 32)
	if n, _ := r.Read(b); code != 0 || string(b[:n]) != "pronto\n" || time.Since(inicio) > 15*time.Second {
		t.Errorf("%d %q em %s", code, b[:n], time.Since(inicio))
	}
}

// Com o SELinux, o comando passa pelo próprio agente, e nada vai pelo barramento.
func TestOutsideComSELinux(t *testing.T) {
	c := outside(Unit{Timeout: time.Minute}, "patchd-fora-1-3", "/usr/local/sbin/patchd-agent", "/bin/sh", []string{"-c", "echo $HOME"})
	i := slices.Index(c.Args, "--")
	if c.Name != "/usr/local/sbin/patchd-agent" || c.Args[0] != "fora" || c.unit != "patchd-fora-1-3" || !slices.Equal(c.Args[i+1:], []string{"/bin/sh", "-c", "echo $$HOME"}) {
		t.Errorf("%+v", c)
	}
	antes := slices.Clone(c.Args)
	a := throughAgent(c.Args[1:], c.Name, "/run/patchd-fora-9/s")
	i = slices.Index(a, "--")
	if slices.Contains(a[:i], "--pipe") || !slices.Contains(a[:i], "--wait") || !slices.Contains(a[:i], "--unit=patchd-fora-1-3") ||
		!slices.Equal(a[i+1:], []string{c.Name, "fora-dentro", "/run/patchd-fora-9/s", "/bin/sh", "-c", "echo $$HOME"}) || !slices.Equal(antes, c.Args) {
		t.Errorf("%q", a)
	}
	if a := throughAgent([]string{"--pipe"}, "x", "s"); len(a) != 1 {
		t.Errorf("sem o programa: %q", a)
	}
	t.Setenv("PATCHD_SERVICE_MANAGER", "")
	if n, a := SystemdRun("--pipe", "--", "/bin/true"); n != systemdRunPath || len(a) != 3 {
		t.Errorf("fora do serviço: %s %q", n, a)
	}
	if self := relayNeeded(); self != "" {
		t.Errorf("fora do serviço: %s", self)
	}
}
