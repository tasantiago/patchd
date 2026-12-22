package quickfix

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
	"golang.org/x/sys/windows/svc"
	"golang.org/x/sys/windows/svc/mgr"
)

const serviceWait = 60 * time.Second

func newSystem() system {
	root := os.Getenv("SystemRoot")
	if root == "" {
		root = `C:\Windows`
	}
	return windowsSystem{root: root, spool: spoolDir(root), services: scm{}, sleep: time.Sleep}
}

// spoolDir: a pasta da fila, como o spooler a lê do Registro (só administrador muda).
func spoolDir(root string) string {
	k, err := registry.OpenKey(registry.LOCAL_MACHINE, `SYSTEM\CurrentControlSet\Control\Print\Printers`, registry.QUERY_VALUE)
	if err == nil {
		defer k.Close()
		if v, _, err := k.GetStringValue("DefaultSpoolDirectory"); err == nil {
			if v, err = registry.ExpandString(v); err == nil && filepath.IsAbs(v) {
				return v
			}
		}
	}
	return filepath.Join(root, "System32", "spool", "PRINTERS")
}

// scm fala com o gerenciador de serviços, pedindo de cada serviço só os direitos que usa.
type scm struct{}

func open(name string, access uint32) (*mgr.Service, error) {
	m, err := windows.OpenSCManager(nil, nil, windows.SC_MANAGER_CONNECT)
	if err != nil {
		return nil, fmt.Errorf("gerenciador de serviços: %w", err)
	}
	defer windows.CloseServiceHandle(m)
	n, err := windows.UTF16PtrFromString(name)
	if err != nil {
		return nil, err
	}
	h, err := windows.OpenService(m, n, access)
	if err != nil {
		return nil, err
	}
	return &mgr.Service{Name: name, Handle: h}, nil
}

func (scm) Status(name string) (exists, running, auto bool, err error) {
	s, err := open(name, windows.SERVICE_QUERY_STATUS|windows.SERVICE_QUERY_CONFIG)
	if errors.Is(err, windows.ERROR_SERVICE_DOES_NOT_EXIST) {
		return false, false, false, nil
	}
	if err != nil {
		return false, false, false, err
	}
	defer s.Close()
	st, err := s.Query()
	if err != nil {
		return true, false, false, err
	}
	c, err := s.Config()
	return true, st.State != svc.Stopped, c.StartType == mgr.StartAutomatic, err
}

func wait(ctx context.Context, s *mgr.Service, want svc.State) error {
	end := time.Now().Add(serviceWait)
	for {
		st, err := s.Query()
		if err != nil {
			return err
		}
		if st.State == want {
			return nil
		}
		if want == svc.Running && st.State == svc.Stopped {
			return fmt.Errorf("parou logo depois de iniciar (código %d)", st.Win32ExitCode)
		}
		if time.Now().After(end) {
			return fmt.Errorf("não chegou ao estado esperado em %s", serviceWait)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(300 * time.Millisecond):
		}
	}
}

func (x scm) Stop(ctx context.Context, name string) (stopped []string, err error) {
	s, err := open(name, windows.SERVICE_STOP|windows.SERVICE_QUERY_STATUS|windows.SERVICE_ENUMERATE_DEPENDENTS)
	if err != nil {
		return nil, err
	}
	defer s.Close()
	st, err := s.Query()
	if err != nil || st.State == svc.Stopped {
		return nil, err
	}
	deps, err := s.ListDependentServices(svc.Active)
	if err != nil {
		return nil, fmt.Errorf("listar os que dependem dele: %w", err)
	}
	for _, d := range deps { // o Windows devolve na ordem de parar
		off, err := x.Stop(ctx, d)
		stopped = append(off, stopped...) // religa na ordem inversa
		if err != nil {
			return stopped, fmt.Errorf("%s: %w", d, err)
		}
	}
	if _, err := s.Control(svc.Stop); err != nil && !errors.Is(err, windows.ERROR_SERVICE_NOT_ACTIVE) {
		return stopped, err
	}
	stopped = append([]string{name}, stopped...)
	return stopped, wait(ctx, s, svc.Stopped)
}

func (scm) Start(ctx context.Context, name string) error {
	s, err := open(name, windows.SERVICE_START|windows.SERVICE_QUERY_STATUS)
	if err != nil {
		return err
	}
	defer s.Close()
	if err := s.Start(); err != nil && !errors.Is(err, windows.ERROR_SERVICE_ALREADY_RUNNING) {
		return err
	}
	return wait(ctx, s, svc.Running)
}
