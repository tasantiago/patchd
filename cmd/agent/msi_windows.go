package main

import (
	"log/slog"
	"os"
	"path/filepath"
	"strconv"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
	"golang.org/x/sys/windows/svc/mgr"

	"github.com/tasantiago/patchd/internal/platform"
	"github.com/tasantiago/patchd/internal/winpkg"
)

// msiStarted lê o que o instalador passou ao iniciar o serviço (internal/winpkg, ServiceControl): o tipo de janela dele, o processo de quem o
// abriu e o pedido de imagem.
func msiStarted(args []string) msiRun {
	at := func(i int) string {
		if i < len(args) {
			return args[i]
		}
		return ""
	}
	by := msiRun{Image: at(3) != ""} // o primeiro é o nome do serviço
	level, err := strconv.Atoi(at(1))
	if err != nil || level < winpkg.FullUI { // /qn e /qb: ninguém espera uma janela
		return by
	}
	var session uint32
	if pid, err := strconv.ParseUint(at(2), 10, 32); err != nil || windows.ProcessIdToSessionId(uint32(pid), &session) != nil {
		session = windows.WTSGetActiveConsoleSessionId()
	}
	if session != 0 && session != ^uint32(0) {
		by.Tell = func(text string, bad bool) { _ = platform.TellSession(session, winpkg.Product, text, bad) }
	}
	return by
}

// fromInstaller: o que o instalador deixou, se foi ele que iniciou o serviço. args são as opções do serviço.
func fromInstaller(logger *slog.Logger, cfg *agentConfig, args *[]string, started []string) func(error) {
	program := filepath.Dir(installedBinary())
	if winpkg.Left(program) {
		if err := withOwnService(setRecovery); err != nil {
			logger.Warn("o Windows não aceitou o que fazer quando o serviço cai", "error", err)
		}
	}
	first := takeMSI(logger, program, cfg, msiStarted(started), func(ca string) error {
		*args = withoutOption(*args, "ca-file")
		if ca != "" {
			*args = append(*args, "-ca-file", ca)
		}
		return setServiceArgs(*args)
	})
	if err := noteCA(cfg.CAFile); err != nil {
		logger.Warn("a CA em uso não foi anotada: o próximo instalador, mesmo calado, vai pôr a dele", "error", err)
	}
	return first
}

// noteCA anota, na chave do serviço, qual CA ele usa (internal/winpkg, ParamsKey).
func noteCA(file string) error {
	var ca []byte
	if file != "" {
		var err error
		if ca, err = os.ReadFile(file); err != nil { // #nosec G304 G703 -- a CA das opções do próprio serviço
			return err
		}
	}
	mark := winpkg.CAMark(string(ca))
	k, _, err := registry.CreateKey(registry.LOCAL_MACHINE, winpkg.ParamsKey, registry.QUERY_VALUE|registry.SET_VALUE)
	if err != nil {
		return err
	}
	defer k.Close()
	if old, _, err := k.GetStringValue(winpkg.CAValue); err == nil && old == mark {
		return nil
	}
	return k.SetStringValue(winpkg.CAValue, mark)
}

// setServiceArgs troca as opções do serviço, para a próxima partida.
func setServiceArgs(args []string) error {
	return withOwnService(func(s *mgr.Service) error {
		c, err := s.Config()
		if err != nil {
			return err
		}
		c.BinaryPathName = serviceCommandLine(installedBinary(), append([]string{"service", "run"}, args...))
		return s.UpdateConfig(c)
	})
}

func withOwnService(do func(*mgr.Service) error) error {
	m, err := mgr.Connect()
	if err != nil {
		return err
	}
	defer m.Disconnect()
	s, err := m.OpenService(serviceName)
	if err != nil {
		return err
	}
	defer s.Close()
	return do(s)
}
