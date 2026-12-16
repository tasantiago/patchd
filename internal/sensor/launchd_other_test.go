//go:build !windows

package sensor

import (
	"context"
	"errors"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/jobs"
)

// macFalso responde como o macOS: a saída e o código de cada comando.
type macFalso struct {
	resp map[string]struct {
		out  string
		code int
	}
	err    error
	vistos []string
}

func (m *macFalso) run(_ context.Context, name string, args ...string) ([]byte, int, error) {
	cmd := strings.Join(append([]string{name}, args...), " ")
	m.vistos = append(m.vistos, cmd)
	if m.err != nil {
		return nil, 0, m.err
	}
	r, ok := m.resp[cmd]
	if !ok {
		return []byte(""), 113, nil
	}
	return []byte(r.out), r.code, nil
}

func novoMac(resp map[string]string) *macFalso {
	m := &macFalso{resp: map[string]struct {
		out  string
		code int
	}{}}
	for k, v := range resp {
		m.resp[k] = struct {
			out  string
			code int
		}{v, 0}
	}
	return m
}

const psDoMac = `/sbin/launchd
/usr/libexec/logd
/Applications/Firefox.app/Contents/MacOS/firefox
/Applications/Google Chrome.app/Contents/MacOS/Google Chrome
-zsh
/Applications/Firefox.app/Contents/MacOS/firefox

`

const desativadosDoMac = `disabled services = {
	"com.apple.ftpd" => disabled
	"com.openssh.sshd" => disabled
	"com.apple.smbd" => enabled
	"com.exemplo.desinstalado" => enabled
}
login item associations = {
}
`

const cupsdDoMac = `system/org.cups.cupsd = {
	active count = 1
	path = /System/Library/LaunchDaemons/org.cups.cupsd.plist
	type = LaunchDaemon
	endpoints = {
		"org.cups.cupsd" = {
			state = active
		}
	}
	state = running

	program = /usr/sbin/cupsd
	pid = 412
}
`

func TestProcessoNoMac(t *testing.T) {
	m := novoMac(map[string]string{"/bin/ps -axww -o comm=": psDoMac})
	s := Sensors{Processes: macProcesses(m.run), OS: "darwin"}
	if a := s.process("firefox"); a.Value != "rodando" || a.Extra != "2 processo(s)" {
		t.Fatalf("firefox: %+v", a)
	}
	if a := s.process("Google Chrome"); a.Value != "rodando" {
		t.Fatalf("o nome com espaço, do app: %+v", a)
	}
	if a := s.process("zsh"); a.Value != "rodando" {
		t.Fatalf("o shell de login (-zsh): %+v", a)
	}
	if a := s.process("Firefox"); a.Value != "não está rodando" {
		t.Fatalf("no Mac o nome do processo é exato: %+v", a)
	}
	got := psNames([]byte(psDoMac))
	if len(got) != 6 || slices.ContainsFunc(got, func(p Process) bool { return strings.Contains(p.Name, "/") }) {
		t.Fatalf("psNames: %+v", got)
	}

	falha := &macFalso{err: errors.New("sem ps")}
	if a := (Sensors{Processes: macProcesses(falha.run)}).process("firefox"); a.Value != "erro ao listar" {
		t.Fatalf("erro do ps: %+v", a)
	}
}

func TestServicoNoMac(t *testing.T) {
	m := novoMac(map[string]string{
		"/bin/launchctl print-disabled system":       desativadosDoMac,
		"/bin/launchctl print system/org.cups.cupsd": cupsdDoMac,
		"/bin/launchctl print system/com.apple.smbd": "system/com.apple.smbd = {\n\tstate = not running\n}\n",
	})
	s := Sensors{Service: launchdService(m.run), OS: "darwin"}
	ctx := context.Background()
	casos := []struct {
		label string
		want  jobs.QueryAnswer
	}{
		{"org.cups.cupsd", jobs.QueryAnswer{Value: "rodando", Extra: "habilitado"}},
		{"com.apple.smbd", jobs.QueryAnswer{Value: "parado", Extra: "habilitado"}},
		// desativado: o print não acha, mas a lista dos desativados diz que existe
		{"com.openssh.sshd", jobs.QueryAnswer{Value: "não carregado", Extra: "desativado"}},
		{"com.exemplo.naoexiste", jobs.QueryAnswer{Value: "não existe"}},
		// na lista como habilitado, mas não carregado: sobra de um serviço desinstalado
		{"com.exemplo.desinstalado", jobs.QueryAnswer{Value: "não existe"}},
	}
	for _, c := range casos {
		if a := s.service(ctx, c.label); a.Value != c.want.Value || a.Extra != c.want.Extra {
			t.Errorf("%s: %+v, queria %+v", c.label, a, c.want)
		}
	}
	for _, v := range m.vistos {
		if !strings.HasPrefix(v, "/bin/launchctl print") {
			t.Fatalf("comando inesperado: %q", v)
		}
	}

	if d, k := launchdDisabled([]byte("\"com.exemplo.antigo\" => true\n"), "com.exemplo.antigo"); !d || !k {
		t.Fatal("macOS antigo: => true é desativado")
	}
	if d, k := launchdDisabled([]byte(desativadosDoMac), "com.apple"); d || k {
		t.Fatal("o rótulo é comparado inteiro")
	}

	falha := &macFalso{err: errors.New("sem launchctl")}
	if a := (Sensors{Service: launchdService(falha.run)}).service(ctx, "org.cups.cupsd"); a.Value != "erro ao consultar" {
		t.Fatalf("erro do launchctl: %+v", a)
	}
	// A lista dos desativados que falhou não vira "não existe".
	semLista := novoMac(nil)
	semLista.resp["/bin/launchctl print-disabled system"] = struct {
		out  string
		code int
	}{"", 1}
	if a := (Sensors{Service: launchdService(semLista.run)}).service(ctx, "com.openssh.sshd"); a.Value != "erro ao consultar" {
		t.Fatalf("print-disabled com erro: %+v", a)
	}
}

// O comando morto pelo prazo é erro, não um código de saída.
func TestComandoDoMacNoPrazo(t *testing.T) {
	if _, err := os.Stat("/bin/sleep"); err != nil {
		t.Skip("sem /bin/sleep")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	if _, code, err := execMacRun(ctx, "/bin/sleep", "5"); err == nil {
		t.Fatalf("prazo virou código %d", code)
	}
	if _, code, err := execMacRun(context.Background(), "/bin/sh", "-c", "exit 113"); err != nil || code != 113 {
		t.Fatalf("saída 113: %d %v", code, err)
	}
}
