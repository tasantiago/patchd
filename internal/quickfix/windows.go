package quickfix

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/tasantiago/patchd/internal/jobs"
)

// As correções do Windows. O gerenciador de serviços é uma interface: a lógica (a ordem, o que
// fazer quando algo não para ou não sobe) é testada em qualquer sistema.

// services é o que as correções pedem ao gerenciador de serviços do Windows.
type services interface {
	// Status: o serviço existe? está rodando? inicia sozinho?
	Status(name string) (exists, running, auto bool, err error)
	// Stop para o serviço e os que dependem dele, e espera; devolve os que estavam rodando, na
	// ordem de religar (o serviço primeiro).
	Stop(ctx context.Context, name string) (stopped []string, err error)
	Start(ctx context.Context, name string) error
}

type windowsSystem struct {
	root     string // C:\Windows
	spool    string // a pasta da fila de impressão
	services services
	sleep    func(time.Duration)
}

func (w windowsSystem) exe(name string) string { return filepath.Join(w.root, "System32", name) }

// windowsEssential: os serviços que o atendimento espera de pé. Só os que estão configurados
// para iniciar sozinhos: o que o administrador desligou fica desligado.
var windowsEssential = []string{"BFE", "mpssvc", "Dhcp", "Dnscache", "nsi", "NlaSvc", "LanmanWorkstation", "LanmanServer", "Netlogon",
	"EventLog", "ProfSvc", "Winmgmt", "W32Time", "Spooler", "AudioEndpointBuilder", "Audiosrv", "WlanSvc", "CryptSvc"}

func (w windowsSystem) fix(ctx context.Context, f *Fixer, id string) (string, error) {
	switch id {
	case jobs.QuickFixDNS:
		if _, err := f.Run.Run(ctx, w.exe("ipconfig.exe"), "/flushdns"); err != nil {
			return "", err
		}
		detail := "cache de DNS limpo"
		if _, err := f.Run.Run(ctx, w.exe("ipconfig.exe"), "/registerdns"); err == nil {
			detail += "; o nome da máquina foi registrado de novo no DNS"
		}
		return detail, nil
	case jobs.QuickFixPrint:
		return w.print(ctx)
	case jobs.QuickFixClock:
		return w.clock(ctx, f)
	case jobs.QuickFixPolicy:
		if _, err := f.Run.Run(ctx, w.exe("gpupdate.exe"), "/target:computer", "/force", "/wait:120"); err != nil {
			return "", fmt.Errorf("o gpupdate falhou (a máquina alcança o controlador de domínio?): %w", err)
		}
		return "políticas da máquina reaplicadas; as que dependem de reinício ou de novo logon esperam por ele", nil
	case jobs.QuickFixServices:
		return startStopped(windowsEssential, func(name string) (bool, error) {
			exists, running, auto, err := w.services.Status(name)
			if err != nil || !exists || running || !auto {
				return false, err
			}
			return true, w.services.Start(ctx, name)
		})
	case jobs.QuickFixWinUpdate:
		return w.windowsUpdate(ctx)
	}
	return "", ErrNotHere
}

// print: para o spooler, apaga os arquivos da fila (só os .spl e .shd da pasta dela) e inicia.
func (w windowsSystem) print(ctx context.Context) (detail string, err error) {
	stopped, err := w.services.Stop(ctx, "Spooler")
	if err != nil {
		return "", errors.Join(fmt.Errorf("parar a impressão: %w", err), w.restart(ctx, stopped))
	}
	n, left := 0, 0
	entries, err := os.ReadDir(w.spool)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return "", errors.Join(fmt.Errorf("ler a fila: %w", err), w.restart(ctx, orSelf(stopped, "Spooler")))
	}
	for _, e := range entries {
		ext := strings.ToLower(filepath.Ext(e.Name()))
		if !e.Type().IsRegular() || ext != ".spl" && ext != ".shd" {
			continue
		}
		if err := os.Remove(filepath.Join(w.spool, e.Name())); err != nil {
			left++
		} else if ext == ".spl" {
			n++
		}
	}
	if err := w.restart(ctx, orSelf(stopped, "Spooler")); err != nil {
		return "", fmt.Errorf("a fila foi esvaziada, mas a impressão não voltou: %w", err)
	}
	if left > 0 {
		return "", fmt.Errorf("o serviço reiniciou, mas %s da fila não %s", plural(left, "arquivo", "arquivos"), map[bool]string{true: "saiu", false: "saíram"}[left == 1])
	}
	detail = "serviço de impressão reiniciado; fila vazia"
	if n > 0 {
		detail += " (" + plural(n, "trabalho descartado", "trabalhos descartados") + ")"
	}
	return detail, nil
}

func orSelf(l []string, name string) []string {
	if len(l) == 0 {
		return []string{name}
	}
	return l
}

func (w windowsSystem) restart(ctx context.Context, names []string) error {
	var errs []error
	for _, n := range names {
		if err := w.services.Start(ctx, n); err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", n, err))
		}
	}
	return errors.Join(errs...)
}

func (w windowsSystem) clock(ctx context.Context, f *Fixer) (string, error) {
	exists, running, _, err := w.services.Status("W32Time")
	switch {
	case err != nil:
		return "", err
	case !exists:
		return "", errors.New("esta máquina não tem o serviço de hora (W32Time)")
	case !running:
		if err := w.services.Start(ctx, "W32Time"); err != nil {
			return "", fmt.Errorf("iniciar o serviço de hora: %w", err)
		}
	}
	// Logo depois de iniciar, o serviço ainda não tem a fonte: uma segunda tentativa resolve.
	for i := 0; ; i++ {
		_, err = f.Run.Run(ctx, w.exe("w32tm.exe"), "/resync", "/rediscover")
		if err == nil {
			return "relógio sincronizado", nil
		}
		if i == 1 {
			return "", fmt.Errorf("o w32tm não sincronizou (a fonte de hora responde?): %w", err)
		}
		w.sleep(5 * time.Second)
	}
}

// windowsUpdate: a pasta de trabalho do Windows Update vai para o lado (SoftwareDistribution.
// patchd, que substitui a da vez anterior) e o serviço cria outra. Se algo não para, nada muda.
func (w windowsSystem) windowsUpdate(ctx context.Context) (string, error) {
	var stopped []string
	fail := func(what string, err error) (string, error) {
		return "", errors.Join(fmt.Errorf("%s: %w", what, err), w.restart(ctx, stopped))
	}
	for _, s := range []string{"wuauserv", "BITS"} {
		exists, _, _, err := w.services.Status(s)
		if err != nil {
			return fail(s, err)
		}
		if !exists {
			continue
		}
		off, err := w.services.Stop(ctx, s)
		stopped = append(stopped, off...)
		if err != nil {
			return fail("parar o "+s+" (instalando agora?)", err)
		}
	}
	dir := filepath.Join(w.root, "SoftwareDistribution")
	old := dir + ".patchd"
	if fi, err := os.Lstat(dir); err != nil || !fi.IsDir() {
		if errors.Is(err, os.ErrNotExist) {
			if err := w.restart(ctx, stopped); err != nil {
				return "", err
			}
			return "a pasta de trabalho não existia; serviços religados", nil
		}
		return fail("a pasta de trabalho", errors.Join(err, errors.New("não é uma pasta comum")))
	}
	if err := os.RemoveAll(old); err != nil {
		return fail("tirar a pasta guardada da vez anterior", err)
	}
	var err error
	for range 5 { // um arquivo ainda preso logo depois de parar o serviço
		if err = os.Rename(dir, old); err == nil {
			break
		}
		w.sleep(2 * time.Second)
	}
	if err != nil {
		return fail("trocar a pasta de trabalho", err)
	}
	if err := w.restart(ctx, stopped); err != nil {
		return "", fmt.Errorf("a pasta foi trocada, mas um serviço não voltou: %w", err)
	}
	return "pasta de trabalho do Windows Update recriada (a anterior ficou em SoftwareDistribution.patchd); a próxima busca monta tudo de novo e demora mais", nil
}
