package macupdate

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/tasantiago/patchd/internal/patch"
	"github.com/tasantiago/patchd/internal/texto"
)

// softwareUpdate roda o softwareupdate e entrega cada linha assim que ela sai (a porcentagem do download).
// Sem entrada, no Apple Silicon ele escreve "Password:" e segue sem ela.
func softwareUpdate(ctx context.Context, stdin string, line func(string), args ...string) error {
	return follow(ctx, FetchTimeout, patch.SoftwareUpdatePath, stdin, line, args...)
}

func follow(ctx context.Context, limit time.Duration, path, stdin string, line func(string), args ...string) error {
	ctx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	r, w := io.Pipe()
	cmd := exec.CommandContext(ctx, path, args...) // #nosec G204 -- caminho fixo; o rótulo é um que a lista da Apple mostrou
	cmd.Env = append(os.Environ(), "LC_ALL=C", "LANG=C")
	cmd.Stdout, cmd.Stderr = w, w
	if stdin != "" {
		cmd.Stdin = strings.NewReader(stdin) // a senha da conta de suporte: nunca nos argumentos
	}
	cmd.WaitDelay = 5 * time.Second
	if err := cmd.Start(); err != nil {
		return err
	}
	read := make(chan struct{})
	go func() {
		defer close(read)
		sc := bufio.NewScanner(r)
		sc.Buffer(nil, 1<<20)
		sc.Split(splitLines)
		for sc.Scan() {
			line(sc.Text())
		}
		_, _ = io.Copy(io.Discard, r) // uma linha enorme não segura o programa
	}()
	err := cmd.Wait()
	_ = w.Close()
	<-read
	if ctx.Err() == context.DeadlineExceeded {
		return fmt.Errorf("passou de %d horas", int(limit/time.Hour))
	}
	if errors.Is(err, exec.ErrWaitDelay) {
		return nil
	}
	return err
}

// splitLines: linhas terminadas por \n ou \r (o progresso reescreve a mesma linha).
func splitLines(data []byte, atEOF bool) (int, []byte, error) {
	for i, b := range data {
		if b == '\n' || b == '\r' {
			return i + 1, data[:i], nil
		}
	}
	if atEOF && len(data) > 0 {
		return len(data), data, nil
	}
	return 0, nil, nil
}

var (
	percentPattern   = regexp.MustCompile(`^Downloading: ([0-9]{1,3})\.[0-9]+%$`)
	localizedPattern = regexp.MustCompile(`NSLocalizedDescription=([^,}]+)`)
)

// output acompanha o que o softwareupdate escreve.
type output struct {
	percent func(int)
	last    int
	trouble string // a linha em que ele diz que não fez
}

// refusals: como começam as linhas em que ele diz que não fez, às vezes saindo com o código 0.
var refusals = []string{"failed", "error", "not enough free", "no such update", "unable to", "installation failed", "could not", "can't", "cannot"}

func (o *output) line(s string) {
	s = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(s), "Password:"))
	if m := percentPattern.FindStringSubmatch(s); m != nil {
		n, _ := strconv.Atoi(m[1])
		if n = min(n, 100); n != o.last && o.percent != nil {
			o.last = n
			o.percent(n)
		}
		return
	}
	low := strings.ToLower(s)
	for _, r := range refusals {
		if strings.HasPrefix(low, r) {
			o.trouble = s
			return
		}
	}
}

// err junta o código de saída e o que o programa disse. O texto comprido da Apple vira a frase dela.
func (o *output) err(run error) error {
	if o.trouble == "" {
		return run
	}
	text := o.trouble
	if m := localizedPattern.FindStringSubmatch(text); m != nil {
		text = strings.TrimSpace(m[1])
	}
	return fmt.Errorf("o macOS respondeu: %s", texto.Clip(text, 300))
}
