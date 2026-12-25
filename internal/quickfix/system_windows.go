package quickfix

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
	"golang.org/x/sys/windows/svc"
	"golang.org/x/sys/windows/svc/mgr"

	"github.com/tasantiago/patchd/internal/inuse"
)

const serviceWait = 60 * time.Second

func newSystem() system {
	root := os.Getenv("SystemRoot")
	if root == "" {
		root = `C:\Windows`
	}
	return windowsSystem{root: root, spool: spoolDir(root), services: scm{}, sleep: time.Sleep, reg: hklm{}, guestOff: disableGuest, lock: lockSessions, holders: inuse.Holders}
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

// hklm grava no HKEY_LOCAL_MACHINE, na visão de 64 bits.
type hklm struct{}

func (hklm) with(key string, access uint32, fn func(registry.Key) error) error {
	k, err := registry.OpenKey(registry.LOCAL_MACHINE, key, access|registry.WOW64_64KEY)
	if err != nil {
		return err
	}
	defer k.Close()
	return fn(k)
}

func (h hklm) Dword(key, name string) (v uint64, ok bool) {
	err := h.with(key, registry.QUERY_VALUE, func(k registry.Key) (err error) { v, _, err = k.GetIntegerValue(name); return err })
	return v, err == nil
}

func (h hklm) SetDword(key, name string, value uint32) error {
	return h.with(key, registry.SET_VALUE, func(k registry.Key) error { return k.SetDWordValue(name, value) })
}

func (h hklm) SetString(key, name, value string) error {
	return h.with(key, registry.SET_VALUE, func(k registry.Key) error { return k.SetStringValue(name, value) })
}

func (h hklm) Delete(key, name string) error {
	err := h.with(key, registry.SET_VALUE, func(k registry.Key) error { return k.DeleteValue(name) })
	if errors.Is(err, registry.ErrNotExist) {
		return nil
	}
	return err
}

var (
	netapi32           = windows.NewLazySystemDLL("netapi32.dll")
	procNetUserSetInfo = netapi32.NewProc("NetUserSetInfo")
)

// userInfo20 é o USER_INFO_20.
type userInfo20 struct {
	Name, FullName, Comment *uint16
	Flags, UserID           uint32
}

const (
	guestRID         = 501
	ufAccountDisable = 0x2
	filterNormal     = 0x2
	maxPreferred     = 0xFFFFFFFF
	levelFlags       = 1008 // USER_INFO_1008: só as opções da conta
)

// disableGuest desativa a conta convidado, achada pelo RID.
func disableGuest() error {
	var buf *byte
	var n, total uint32
	if err := windows.NetUserEnum(nil, 20, filterNormal, &buf, maxPreferred, &n, &total, nil); err != nil {
		return fmt.Errorf("contas locais: %w", err)
	}
	defer func() { _ = windows.NetApiBufferFree(buf) }()
	for _, u := range unsafe.Slice((*userInfo20)(unsafe.Pointer(buf)), n) {
		if u.UserID != guestRID {
			continue
		}
		flags := u.Flags | ufAccountDisable
		r, _, _ := procNetUserSetInfo.Call(0, uintptr(unsafe.Pointer(u.Name)), levelFlags, uintptr(unsafe.Pointer(&flags)), 0)
		if r != 0 {
			return fmt.Errorf("NetUserSetInfo: erro %d", r)
		}
		return nil
	}
	return errors.New("esta máquina não tem a conta convidado")
}
