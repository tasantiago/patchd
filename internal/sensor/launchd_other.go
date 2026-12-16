//go:build !windows

package sensor

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

// Os sensores de processo e de serviço do macOS: o ps e o launchd.

// macRun roda um comando de caminho fixo e devolve a saída padrão e o código de saída.
type macRun func(ctx context.Context, name string, args ...string) (out []byte, code int, err error)

func execMacRun(ctx context.Context, name string, args ...string) ([]byte, int, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, name, args...).Output() // #nosec G204 -- caminhos fixos; o rótulo é conferido (jobs.QueryParams)
	var ee *exec.ExitError
	// O morto pelo prazo também é ExitError, com código -1: esse é erro, não resposta.
	if errors.As(err, &ee) && ctx.Err() == nil && ee.ExitCode() >= 0 {
		return out, ee.ExitCode(), nil
	}
	return out, 0, err
}

// psNames lê o "ps -axww -o comm=" do macOS: o comando de cada processo (o caminho com que foi
// iniciado, o argv[0]: um programa que se apresenta com outro nome aparece com ele); fica o
// nome (o de "/Applications/Firefox.app/Contents/MacOS/firefox" é "firefox"), sem o "-" do
// shell de login.
func psNames(out []byte) []Process {
	var list []Process
	sc := bufio.NewScanner(bytes.NewReader(out))
	sc.Buffer(make([]byte, 64<<10), 1<<20)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" {
			continue
		}
		name := strings.TrimPrefix(filepath.Base(line), "-")
		if name != "" && name != "." && name != "/" {
			list = append(list, Process{Name: name})
		}
	}
	return list
}

func macProcesses(run macRun) func() ([]Process, error) {
	return func() ([]Process, error) {
		out, code, err := run(context.Background(), "/bin/ps", "-axww", "-o", "comm=")
		if err != nil {
			return nil, err
		}
		if code != 0 {
			return nil, errors.New("o ps terminou com erro")
		}
		return psNames(out), nil
	}
}

// launchdState lê o "state = ..." do próprio serviço no launchctl print: só no primeiro nível
// do bloco ("system/rótulo = {"); os blocos de dentro (endpoints, sockets, eventos) têm o seu.
func launchdState(out []byte) string {
	sc := bufio.NewScanner(bytes.NewReader(out))
	depth := 0
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if k, v, ok := strings.Cut(line, " = "); ok && k == "state" && depth == 1 {
			return strings.TrimSpace(v)
		}
		depth += strings.Count(line, "{") - strings.Count(line, "}")
	}
	return ""
}

// launchdDisabled lê o launchctl print-disabled: "rótulo" => disabled (ou true, nos macOS
// antigos). known: o rótulo está na lista.
func launchdDisabled(out []byte, label string) (disabled, known bool) {
	sc := bufio.NewScanner(bytes.NewReader(out))
	for sc.Scan() {
		k, v, ok := strings.Cut(strings.TrimSpace(sc.Text()), "=>")
		if !ok || strings.Trim(strings.TrimSpace(k), `"`) != label {
			continue
		}
		v = strings.TrimSpace(v)
		return v == "disabled" || v == "true", true
	}
	return false, false
}

// launchdService: o estado do serviço do launchd no domínio do sistema (o rótulo, como
// com.openssh.sshd). O desativado não carrega (o print não o acha); a lista dos desativados
// separa o desativado do que não existe. Essa lista guarda também o rótulo de um serviço já
// desinstalado: por isso o não carregado sai como "não carregado", não como "parado".
func launchdService(run macRun) func(ctx context.Context, label string) (string, string, bool, error) {
	return func(ctx context.Context, label string) (state, start string, found bool, err error) {
		dis, code, err := run(ctx, "/bin/launchctl", "print-disabled", "system")
		switch {
		case err != nil:
			return "", "", false, err
		case code != 0:
			return "", "", false, fmt.Errorf("launchctl print-disabled saiu com %d", code)
		}
		disabled, known := launchdDisabled(dis, label)
		start = "habilitado"
		if disabled {
			start = "desativado"
		}
		out, code, err := run(ctx, "/bin/launchctl", "print", "system/"+label)
		switch {
		case err != nil:
			return "", "", false, err
		case code != 0 && known && disabled:
			return "não carregado", start, true, nil // desativado (ou desinstalado depois de desativado)
		case code != 0:
			return "", "", false, nil // 113: não há esse serviço carregado nem desativado
		}
		raw := launchdState(out)
		state = map[string]string{"running": "rodando", "not running": "parado", "waiting": "aguardando",
			"spawn scheduled": "iniciando", "exited": "parado"}[raw]
		if state == "" {
			state = raw
		}
		return state, start, true, nil
	}
}
