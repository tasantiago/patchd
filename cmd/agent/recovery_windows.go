package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"time"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/svc"
	"golang.org/x/sys/windows/svc/mgr"

	"github.com/tasantiago/patchd/internal/platform"
	"github.com/tasantiago/patchd/internal/recovery"
	"github.com/tasantiago/patchd/internal/wevt"
)

// A recuperação no Windows é um serviço à parte, e não uma tarefa agendada: aparece em services.msc ao lado do agente, com nome e descrição, e quem administra o
// computador o para como a qualquer outro. O executável é o publicado, byte a byte, na pasta "recuperacao" ao lado do agente. Enquanto o serviço roda, o Windows não
// deixa apagar essa cópia.

const recoveryEvery = time.Minute

func recoveryBinary() string {
	return filepath.Join(filepath.Dir(installedBinary()), "recuperacao", filepath.Base(installedBinary()))
}

func recoveryLog(dataDir string, stderr io.Writer) (io.Writer, func(), error) {
	if !isServiceProcess() {
		return stderr, func() {}, nil
	}
	return rotatingLogAs(dataDir, "recovery.log")
}

func recoveryLoop(logger *slog.Logger, cfg agentConfig, args []string) int {
	k := newKeeper(cfg, args, logger, recoveryEvery)
	loop := func(ctx context.Context, _ []string) int {
		logger.Info("recuperação do agente iniciada")
		last := ""
		for {
			said := ""
			if err := recoveryStep(ctx, k, cfg, logger); err != nil && ctx.Err() == nil {
				if said = err.Error(); said != last { // o mesmo erro a cada minuto encheria o log
					logger.Error("recuperação do agente", "erro", err)
				}
			}
			last = said
			if k.Sleep(ctx, recoveryEvery); ctx.Err() != nil {
				return exitOK
			}
		}
	}
	if !isServiceProcess() { // no terminal: uma olhada só
		if err := recoveryStep(context.Background(), k, cfg, logger); err != nil {
			logger.Error("recuperação do agente", "erro", err)
			return exitRuntime
		}
		return exitOK
	}
	if err := svc.Run(recoveryName, &handler{logger: logger, loop: loop}); err != nil {
		logger.Error("gerenciador de serviços", "error", err)
		return exitRuntime
	}
	return exitOK
}

// withService abre o serviço. found = false: ele não existe.
func withService(name string, do func(*mgr.Mgr, *mgr.Service) error) (found bool, err error) {
	m, err := mgr.Connect()
	if err != nil {
		return false, err
	}
	defer m.Disconnect()
	s, err := m.OpenService(name)
	if errors.Is(err, windows.ERROR_SERVICE_DOES_NOT_EXIST) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	defer s.Close()
	return true, do(m, s)
}

func recoveryState(args []string) (exists, current bool, err error) {
	found, err := withService(recoveryName, func(_ *mgr.Mgr, s *mgr.Service) error {
		c, err := s.Config()
		if err != nil {
			return err
		}
		st, err := s.Query()
		current = c.BinaryPathName == serviceCommandLine(recoveryBinary(), recoveryArgs(args)) && c.StartType == mgr.StartAutomatic &&
			(st.State == svc.Running || st.State == svc.StartPending)
		return err
	})
	if err != nil || !found {
		return false, false, err
	}
	same, err := sameExecutable(recoveryBinary())
	return true, current && same, err
}

func installRecovery(args []string) error {
	m, err := mgr.Connect()
	if err != nil {
		return err
	}
	defer m.Disconnect()
	s, err := m.OpenService(recoveryName)
	switch {
	case err == nil:
		defer s.Close()
		if err := stopService(s); err != nil {
			return err
		}
	case !errors.Is(err, windows.ERROR_SERVICE_DOES_NOT_EXIST):
		return err
	}
	bin := recoveryBinary()
	if err := copyBinary(bin); err != nil {
		return err
	}
	want := mgr.Config{DisplayName: "patchd recovery", Description: recoveryText, StartType: mgr.StartAutomatic, DelayedAutoStart: true}
	if s == nil {
		if s, err = m.CreateService(recoveryName, bin, want, recoveryArgs(args)...); err != nil {
			return err
		}
		defer s.Close()
	} else {
		c, err := s.Config()
		if err != nil {
			return err
		}
		c.BinaryPathName, c.DisplayName, c.Description = serviceCommandLine(bin, recoveryArgs(args)), want.DisplayName, want.Description
		c.StartType, c.DelayedAutoStart = want.StartType, want.DelayedAutoStart
		if err := s.UpdateConfig(c); err != nil {
			return err
		}
	}
	return errors.Join(setRecovery(s), s.Start())
}

func installRecoveryHere(args []string) error { return installRecovery(args) }

// stopService pede a parada e espera.
func stopService(s *mgr.Service) error {
	for deadline := time.Now().Add(stopGrace + 15*time.Second); ; time.Sleep(300 * time.Millisecond) {
		st, err := s.Query()
		if err != nil || st.State == svc.Stopped {
			return err
		}
		if st.State != svc.StopPending {
			_, _ = s.Control(svc.Stop) // iniciando, ele ainda não aceita; tenta de novo
		}
		if time.Now().After(deadline) {
			return errors.New("o serviço não parou a tempo")
		}
	}
}

func removeRecovery() error {
	found, err := withService(recoveryName, func(_ *mgr.Mgr, s *mgr.Service) error {
		return errors.Join(stopService(s), s.Delete())
	})
	if err != nil {
		return err
	}
	if found {
		if m, err := mgr.Connect(); err == nil {
			waitServiceGone(m, recoveryName, 30*time.Second)
			_ = m.Disconnect()
		}
	}
	bin := recoveryBinary()
	for range 20 { // o processo leva um instante para soltar o arquivo
		if err = os.Remove(bin); err == nil || errors.Is(err, fs.ErrNotExist) {
			err = nil
			break
		}
		time.Sleep(500 * time.Millisecond)
	}
	_ = os.Remove(filepath.Dir(bin)) // só sai se estiver vazia
	return err
}

func removeRecoveryHere() error { return removeRecovery() }

type windowsRecovery struct{ args []string }

func newRecoveryHost(_ agentConfig, args []string) recovery.Host { return windowsRecovery{args} }

func (h windowsRecovery) Look(context.Context) (recovery.Service, error) {
	var s recovery.Service
	switch fi, err := os.Stat(installedBinary()); {
	case err == nil:
		s.Program = fi.Mode().IsRegular() && fi.Size() > 0
	case !errors.Is(err, fs.ErrNotExist) && !errors.Is(err, windows.ERROR_VIRUS_INFECTED) && !errors.Is(err, windows.ERROR_VIRUS_DELETED):
		return s, err
	}
	var err error
	s.Installed, err = withService(serviceName, func(_ *mgr.Mgr, srv *mgr.Service) error {
		c, err := srv.Config()
		if err != nil {
			return err
		}
		st, err := srv.Query()
		s.Enabled = c.StartType == mgr.StartAutomatic
		s.Running = st.State == svc.Running
		s.Busy = st.State == svc.StartPending || st.State == svc.StopPending
		return err
	})
	return s, err
}

func (h windowsRecovery) PutProgram(context.Context) error { return copyBinary(installedBinary()) }
func (h windowsRecovery) Version(context.Context) string   { return installedVersion() }

func (h windowsRecovery) Create(context.Context) error {
	m, err := mgr.Connect()
	if err != nil {
		return err
	}
	defer m.Disconnect()
	s, err := createAgentService(m, h.args)
	if err != nil {
		return err
	}
	defer s.Close()
	return setRecovery(s)
}

func (h windowsRecovery) Enable(context.Context) error {
	_, err := withService(serviceName, func(_ *mgr.Mgr, s *mgr.Service) error {
		c, err := s.Config()
		if err != nil {
			return err
		}
		c.StartType, c.DelayedAutoStart = mgr.StartAutomatic, true
		return errors.Join(s.UpdateConfig(c), setRecovery(s))
	})
	return err
}

func (h windowsRecovery) Start(context.Context) error { return serviceStart() }

// Kill encerra o processo do agente que travou, ou que vai ser trocado, e espera o Windows saber.
func (h windowsRecovery) Kill(context.Context) error {
	_, err := withService(serviceName, func(_ *mgr.Mgr, s *mgr.Service) error {
		st, err := s.Query()
		if err != nil || st.State == svc.Stopped || st.ProcessId == 0 {
			return err
		}
		p, err := windows.OpenProcess(windows.PROCESS_TERMINATE, false, st.ProcessId)
		if err != nil {
			return err
		}
		defer windows.CloseHandle(p)
		if err := windows.TerminateProcess(p, 1); err != nil {
			return err
		}
		for range 50 {
			if st, err = s.Query(); err != nil || st.State == svc.Stopped {
				return err
			}
			time.Sleep(300 * time.Millisecond)
		}
		return errors.New("o processo não terminou")
	})
	return err
}

// Why: o que o Windows registrou sobre o serviço (caiu, ou alguém mudou como ele inicia) e o que o Defender disse do arquivo.
func (h windowsRecovery) Why(ctx context.Context, since time.Time) string {
	ago := time.Since(since)
	if ago <= 0 || ago > 7*24*time.Hour {
		ago = 7 * 24 * time.Hour
	}
	var said []string
	for _, l := range []struct{ log, filter, about string }{
		{"System", "Provider[@Name='Service Control Manager'] and (EventID=7031 or EventID=7034 or EventID=7040)", agentDisplay},
		{"Microsoft-Windows-Windows Defender/Operational", "(EventID=1116 or EventID=1117)", filepath.Base(installedBinary())},
	} {
		q := fmt.Sprintf("*[System[%s and TimeCreated[timediff(@SystemTime) <= %d]]]", l.filter, ago.Milliseconds())
		out, _ := platform.ExecRunner{Timeout: 30 * time.Second}.Run(ctx, filepath.Join(systemDir(), "wevtutil.exe"), "qe", l.log, "/q:"+q, "/f:RenderedXml", "/rd:true", "/c:20", "/uni:true")
		for _, e := range wevt.Parse(wevt.Decode(out)) {
			if strings.Contains(e.Message, l.about) { // o mais novo basta
				said = append(said, strings.Join(strings.Fields(e.Message), " "))
				break
			}
		}
	}
	return strings.Join(said, "; ")
}

func systemDir() string {
	dir, err := windows.GetSystemDirectory()
	if err != nil {
		return `C:\Windows\System32`
	}
	return dir
}

// recoveryPath é onde fica a cópia guardada do agente.
func recoveryPath() string { return recoveryBinary() }
