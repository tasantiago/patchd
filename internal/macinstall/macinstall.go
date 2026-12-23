// Package macinstall executa, no agente do macOS, o job thirdparty com o instalador
// "installomator": baixa o Installomator.sh do servidor, confere o SHA-256 e o tamanho do job
// assinado e o roda como root com o rótulo do programa.
//
// O Installomator baixa do fabricante, confere o Team ID da assinatura da Apple e instala. O
// patchd o chama sempre do mesmo jeito: sem aviso na tela (NOTIFY=silent), sem fechar programa
// aberto de ninguém (BLOCKING_PROCESS_ACTION=silent_fail: com o programa aberto, sai e o job
// volta adiado, como no Windows), nem pela ferramenta de atualização do fabricante (updateTool
// vazio: ela ignora o programa aberto), e sem reabrir nada. Quem confere se há uma apresentação
// é o agente (presenting.go). A saída inteira vai para logs/installomator-job-N.log.
package macinstall

import (
	"bytes"
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/tasantiago/patchd/internal/jobs"
	"github.com/tasantiago/patchd/internal/protocol"
)

// Timeout: o prazo de uma instalação (o download vem do fabricante, pela rede da máquina).
const Timeout = 60 * time.Minute

// maxOutput: o que fica da saída na memória (o log tem tudo).
const maxOutput = 64 << 10

// Executor instala pelo Installomator.
type Executor struct {
	// Download baixa do servidor (agent.Client.Download).
	Download func(ctx context.Context, path string, w io.Writer, limit int64) (int64, error)
	Dir      string // onde o script fica (pasta de dados do agente, só root)
	LogDir   string
	Shell    string // /bin/zsh (o Installomator é zsh)
	// Run executa e devolve a saída (stdout e stderr juntos) e o código de saída; nil: exec.
	Run     runner
	Timeout time.Duration
	Root    string // "/"; os testes usam uma pasta (language.go)
	// Closer: a campanha pode pedir para fechar o programa aberto, com aviso (close.go). nil: ele só adia.
	Closer *Closer

	mu    sync.Mutex
	waits map[string]wait // por programa (presenting.go)
	now   func() time.Time
}

type runner = func(ctx context.Context, name string, args []string, log io.Writer) (out []byte, code int, err error)

// args: as variáveis fixas do Installomator, depois do rótulo.
var args = []string{"DEBUG=0", "NOTIFY=silent", "BLOCKING_PROCESS_ACTION=silent_fail", "REOPEN=no", "INTERRUPT_DND=yes",
	"LOGO=appstore", "IGNORE_APP_STORE_APPS=no", "SYSTEMOWNER=0", "updateTool="}

// Install executa o job. O erro segue as convenções do agente: jobs.ErrRefused (recusado),
// jobs.ErrNotStarted (nada rodou), jobs.ErrRetry (adiado).
func (e *Executor) Install(ctx context.Context, jobID int64, p jobs.ThirdPartyParams) (string, error) {
	if p.Installer != jobs.InstallerInstallomator {
		return "", fmt.Errorf("%w: no macOS o patchd instala pelo Installomator, não pelo instalador %q", jobs.ErrRefused, p.Installer)
	}
	if err := p.Validate(); err != nil {
		return "", fmt.Errorf("%w: %v", jobs.ErrRefused, err)
	}
	label := p.Args[0]
	run := e.Run
	if run == nil {
		run = execRun
	}
	if e.busy(ctx, p.App, run) {
		return "", fmt.Errorf("%w: %w", jobs.ErrRetry, jobs.ErrBusy)
	}
	script, err := e.fetch(ctx, p)
	if err != nil {
		return "", err
	}
	note := ""
	if exe := openApp(ctx, script, label, run); exe != "" {
		open := fmt.Errorf("%w: %w", jobs.ErrRetry, &jobs.OpenError{Names: []string{exe}})
		if p.Close == nil || e.Closer == nil {
			return "", open
		}
		var reopen func()
		note, reopen, err = e.close(ctx, exe, p.Close.NoticeMinutes, run)
		defer reopen()
		if err != nil {
			return "", fmt.Errorf("%w: %w", open, err)
		}
	}
	timeout := e.Timeout
	if timeout <= 0 {
		timeout = Timeout
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	var logw io.Writer = io.Discard
	if e.LogDir != "" {
		if err := os.MkdirAll(e.LogDir, 0o700); err == nil {
			f, err := os.OpenFile(filepath.Join(e.LogDir, fmt.Sprintf("installomator-job-%d.log", jobID)), os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
			if err == nil {
				defer f.Close()
				logw = f
			}
		}
	}
	out, code, err := run(ctx, e.Shell, slices.Concat([]string{script, label}, args, keepLanguage(cmp.Or(e.Root, "/"), label)), logw)
	if ctx.Err() == context.DeadlineExceeded {
		return note + lastLine(out), fmt.Errorf("o Installomator passou de %s", timeout)
	}
	if err != nil && code < 0 {
		return note, fmt.Errorf("%w: o Installomator não rodou: %v", jobs.ErrNotStarted, err)
	}
	detail, err := result(label, code, out)
	return note + detail, err
}

// result traduz o código de saída do Installomator (a lista do próprio script).
func result(label string, code int, out []byte) (string, error) {
	last := lastLine(out)
	switch code {
	case 0:
		return "Installomator " + label + ": " + last, nil
	case 1:
		if bytes.Contains(out, []byte("need to provide")) {
			return last, fmt.Errorf("%w: o Installomator não achou o programa no site do fabricante (o endereço mudou, ou a rede deste Mac não chega a ele)", jobs.ErrNotStarted)
		}
		return last, fmt.Errorf("%w: esta versão do Installomator não conhece o rótulo %q", jobs.ErrRefused, label)
	case 10, 11, 12:
		return last, fmt.Errorf("%w: %w", jobs.ErrRetry, &jobs.OpenError{Names: openNames(out)})
	case 14: // o GitHub limita os pedidos por endereço: muitos Macs atrás do mesmo esgotam a cota da hora
		return last, fmt.Errorf("%w: o GitHub não disse qual é a versão mais nova (ele limita os pedidos por hora de cada rede)", jobs.ErrRetry)
	case 24, 25:
		return last, fmt.Errorf("%w: %w", jobs.ErrRetry, jobs.ErrBusy)
	case 2, 77:
		return last, fmt.Errorf("%w: o Installomator não conseguiu baixar do fabricante (código %d)", jobs.ErrNotStarted, code)
	case 5:
		return last, fmt.Errorf("o Team ID da assinatura do arquivo baixado não é o esperado: o Installomator recusou instalar")
	case 7:
		if bytes.Contains(out, []byte("Operation not permitted")) {
			return last, errors.New("o macOS não deixou trocar o programa: dê ao agente do patchd o Acesso Total ao Disco (docs/macos.md)")
		}
		return last, errors.New("o Installomator não conseguiu copiar o programa para a pasta Aplicativos")
	case 15:
		return last, fmt.Errorf("%w: o macOS desta máquina é antigo demais para o programa", jobs.ErrRefused)
	case 23:
		return last, fmt.Errorf("%w: o programa veio da App Store, que cuida da atualização dele", jobs.ErrRefused)
	}
	return last, fmt.Errorf("o Installomator saiu com o código %d", code)
}

// fetch baixa o script para a pasta do agente e confere o SHA-256 e o tamanho do job.
func (e *Executor) fetch(ctx context.Context, p jobs.ThirdPartyParams) (string, error) {
	if err := os.MkdirAll(e.Dir, 0o700); err != nil {
		return "", fmt.Errorf("%w: pasta do Installomator: %v", jobs.ErrNotStarted, err)
	}
	final := filepath.Join(e.Dir, p.SHA256+".sh")
	if ok, _ := matches(final, p.SHA256, p.Size); ok {
		return final, nil
	}
	tmp, err := os.CreateTemp(e.Dir, ".baixando-*")
	if err != nil {
		return "", fmt.Errorf("%w: %v", jobs.ErrNotStarted, err)
	}
	defer os.Remove(tmp.Name()) // sem efeito depois do Rename
	h := sha256.New()
	n, err := e.Download(ctx, protocol.PackagesPath+p.SHA256+".sh", io.MultiWriter(tmp, h), p.Size)
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		err = fmt.Errorf("%w: download do Installomator: %v", jobs.ErrNotStarted, err)
		if jobs.Transient(err) {
			err = fmt.Errorf("%w: %w", jobs.ErrRetry, err)
		}
		return "", err
	}
	if got := hex.EncodeToString(h.Sum(nil)); n != p.Size || got != p.SHA256 {
		return "", fmt.Errorf("%w: o Installomator baixado (%d bytes, SHA-256 %s…) não é o do job", jobs.ErrRefused, n, got[:12])
	}
	if err := os.Chmod(tmp.Name(), 0o400); err != nil { // o zsh só lê: nem escrita, nem execução
		return "", fmt.Errorf("%w: %v", jobs.ErrNotStarted, err)
	}
	if err := os.Rename(tmp.Name(), final); err != nil {
		return "", fmt.Errorf("%w: %v", jobs.ErrNotStarted, err)
	}
	return final, nil
}

// matches: o arquivo existe com o tamanho e o SHA-256.
func matches(path, sha string, size int64) (bool, error) {
	f, err := os.Open(path) // #nosec G304 -- caminho montado do SHA-256 conferido, na pasta do agente
	if err != nil {
		return false, err
	}
	defer f.Close()
	h := sha256.New()
	n, err := io.Copy(h, io.LimitReader(f, size+1))
	return err == nil && n == size && hex.EncodeToString(h.Sum(nil)) == sha, err
}

// lastLine: a última linha útil da saída (sem o carimbo de data do Installomator), para o
// detalhe do job.
func lastLine(out []byte) string {
	lines := strings.Split(strings.TrimSpace(string(out)), "\n")
	for i := len(lines) - 1; i >= 0; i-- {
		l := strings.TrimSpace(lines[i])
		if l == "" || strings.Contains(l, "####") { // o Installomator fecha a saída com uma linha de enfeite
			continue
		}
		// "2026-11-16 10:00:01 : REQ   : googlechromepkg : All done!" → "All done!"
		if parts := strings.Split(l, " : "); len(parts) >= 3 {
			l = strings.TrimSpace(parts[len(parts)-1])
		}
		if r := []rune(l); len(r) > 300 {
			l = string(r[:300]) + "…"
		}
		return l
	}
	return ""
}

// capped guarda só o fim da saída.
type capped struct{ bytes.Buffer }

func (c *capped) Write(p []byte) (int, error) {
	n := len(p)
	c.Buffer.Write(p)
	if c.Len() > maxOutput {
		rest := c.Bytes()[c.Len()-maxOutput:]
		c.Reset()
		c.Buffer.Write(rest)
	}
	return n, nil
}

// lingerWait: quanto se espera a saída fechar depois de o comando terminar (os testes encurtam).
var lingerWait = 10 * time.Second

// execRun roda o comando sem entrada, com a saída para o log e o fim dela na memória. code -1:
// não chegou a rodar.
func execRun(ctx context.Context, name string, argv []string, log io.Writer) ([]byte, int, error) {
	if !filepath.IsAbs(name) {
		return nil, -1, fmt.Errorf("comando %q: use o caminho absoluto", name)
	}
	var out capped
	// #nosec G204 -- o shell é fixo (/bin/zsh); o script tem o SHA-256 do job assinado e o rótulo foi conferido
	cmd := exec.CommandContext(ctx, name, argv...)
	cmd.Stdout = io.MultiWriter(&out, log)
	cmd.Stderr = cmd.Stdout
	cmd.Dir = "/"
	cmd.WaitDelay = lingerWait
	err := cmd.Run()
	var exit *exec.ExitError
	switch {
	case errors.As(err, &exit):
		return out.Bytes(), exit.ExitCode(), nil
	case errors.Is(err, exec.ErrWaitDelay): // terminou bem; o aplicativo que ele reabriu ficou com a saída
	case err != nil:
		return out.Bytes(), -1, err
	}
	return out.Bytes(), 0, nil
}
