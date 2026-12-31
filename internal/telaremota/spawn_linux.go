package telaremota

import (
	"context"
	"errors"
	"os/exec"
	"strings"
	"sync"
	"time"

	"github.com/tasantiago/patchd/internal/askscreen"
	"github.com/tasantiago/patchd/internal/jobs"
	"github.com/tasantiago/patchd/internal/linuxfacts"
	"github.com/tasantiago/patchd/internal/platform"
	"github.com/tasantiago/patchd/internal/protocol"
)

// O lado do serviço, no Linux: a pergunta na sessão gráfica de quem está na máquina (o zenity) e o auxiliar aberto nela, como a pessoa.

// ErrWayland: nele, um programa só vê a tela dos outros se a área de trabalho deixar.
var ErrWayland = errors.New("a sessão usa o Wayland, em que nenhum programa vê a tela dos outros, e só o GNOME a oferece. Para abrir a Tela remota, a pessoa sai da conta e, na tela de entrada, escolhe a opção com Xorg ou X11")

// ErrNoReader: o GNOME deixa, e falta quem leia a imagem.
var ErrNoReader = errors.New("a sessão usa o Wayland, e falta o programa que lê a imagem que o GNOME oferece: instale o “Leitor da tela do GNOME” pela aba Software (os pacotes gstreamer1.0-tools e gstreamer1.0-pipewire; no Fedora e no RHEL, gstreamer1 e pipewire-gstreamer)")

// CanAsk: o computador tem como fazer a pergunta.
func CanAsk() bool { return askscreen.New().Available() }

// UserOnScreen: a conta da sessão que a Tela remota mostraria agora. Se a tela não se deixa ver, o erro leva à pergunta, que explica.
func UserOnScreen() (string, error) {
	s, err := askscreen.New().Session()
	if err != nil {
		return "", err
	}
	if b := linuxfacts.New(nil, nil).ScreenBlock(); b != "" {
		return "", errors.New("a tela não se deixa ver: " + b)
	}
	return s.User, nil
}

// AskOnScreen mostra a pergunta na tela de quem está logado ("Não" como padrão) e espera a resposta por até 1 minuto. Sem resposta: não.
func AskOnScreen(ctx context.Context, p jobs.ScreenParams) (bool, error) {
	a := askscreen.New()
	if _, err := a.Session(); err != nil {
		return false, err
	}
	switch linuxfacts.New(nil, nil).ScreenBlock() { // antes de perguntar: a pessoa aceitaria à toa
	case protocol.ScreenBlockWayland:
		return false, ErrWayland
	case protocol.ScreenBlockReader:
		return false, ErrNoReader
	}
	title, text := question(p)
	ok, _, err := a.Ask(ctx, title, text)
	return ok, err
}

// tail guarda o fim do que o auxiliar escreve no stderr: é o motivo, se ele parar.
type tail struct {
	mu sync.Mutex
	b  []byte
}

func (t *tail) Write(p []byte) (int, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.b = append(t.b, p...)
	t.b = t.b[max(0, len(t.b)-600):]
	return len(p), nil
}

func (t *tail) last() string {
	time.Sleep(200 * time.Millisecond) // o fim do processo e o que ele escreveu chegam por caminhos diferentes
	t.mu.Lock()
	defer t.mu.Unlock()
	lines := strings.Split(strings.TrimSpace(strings.ToValidUTF8(string(t.b), "")), "\n")
	return strings.TrimSpace(lines[len(lines)-1])
}

const helperStop = 3 * time.Second

// OpenHelper abre o auxiliar (o próprio executável do agente, com args) na sessão gráfica, como a pessoa e com o ambiente dela, e fora das
// proteções do serviço, que não vê o /tmp do computador, onde o servidor X atende.
func OpenHelper(exe string, args []string, until time.Time) (Source, error) {
	s, err := askscreen.New().Session()
	if err != nil {
		return nil, err
	}
	name, argv := s.Command(append([]string{exe}, args...)...)
	c := platform.Outside(platform.Unit{Timeout: time.Until(until) + 2*time.Minute}, name, argv...)
	cmd := exec.Command(c.Name, c.Args...) // #nosec G204 -- o próprio agente, pelo runuser
	said := &tail{}
	cmd.Stderr = said
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	h := NewHelperSource(stdin, stdout, func() error {
		_ = stdin.Close()
		done := make(chan struct{})
		go func() { _ = cmd.Wait(); close(done) }()
		select {
		case <-done:
			return nil
		case <-time.After(helperStop):
		}
		if !c.Stop() {
			_ = cmd.Process.Kill()
		}
		<-done
		return nil
	})
	h.why = said.last
	return h, nil
}
