package uefiboot

import (
	"errors"
	"fmt"
	"io/fs"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	kernel32 = windows.NewLazySystemDLL("kernel32.dll")
	procGet  = kernel32.NewProc("GetFirmwareEnvironmentVariableW")
	procSet  = kernel32.NewProc("SetFirmwareEnvironmentVariableExW")
)

type systemVars struct{}

// System são as variáveis desta placa, pela interface do próprio Windows. Pede o privilégio SeSystemEnvironment, que o serviço do agente tem.
func System() (Vars, error) {
	if err := enablePrivilege("SeSystemEnvironmentPrivilege"); err != nil {
		return nil, err
	}
	return systemVars{}, nil
}

func enablePrivilege(name string) error {
	var tk windows.Token
	if err := windows.OpenProcessToken(windows.CurrentProcess(), windows.TOKEN_ADJUST_PRIVILEGES|windows.TOKEN_QUERY, &tk); err != nil {
		return err
	}
	defer tk.Close()
	n, err := windows.UTF16PtrFromString(name)
	if err != nil {
		return err
	}
	p := windows.Tokenprivileges{PrivilegeCount: 1}
	p.Privileges[0].Attributes = windows.SE_PRIVILEGE_ENABLED
	if err := windows.LookupPrivilegeValue(nil, n, &p.Privileges[0].Luid); err != nil {
		return err
	}
	return windows.AdjustTokenPrivileges(tk, false, &p, 0, nil, nil)
}

func names(name string) (n, g *uint16, err error) {
	if n, err = windows.UTF16PtrFromString(name); err != nil {
		return nil, nil, err
	}
	g, err = windows.UTF16PtrFromString("{" + GUID + "}")
	return n, g, err
}

func varError(what, name string, err error) error {
	if errors.Is(err, windows.ERROR_ENVVAR_NOT_FOUND) {
		return fs.ErrNotExist
	}
	return fmt.Errorf("%s %s na placa: %w", what, name, err)
}

func (systemVars) Read(name string) ([]byte, error) {
	n, g, err := names(name)
	if err != nil {
		return nil, err
	}
	b := make([]byte, 16<<10)
	r, _, err := procGet.Call(uintptr(unsafe.Pointer(n)), uintptr(unsafe.Pointer(g)), uintptr(unsafe.Pointer(&b[0])), uintptr(len(b))) // #nosec G103 -- os ponteiros vivem durante a chamada
	if r == 0 {
		return nil, varError("ler", name, err)
	}
	return b[:min(int(r), len(b))], nil // #nosec G115 -- limitado ao tamanho do buffer
}

func (systemVars) set(name string, p *byte, size int) error {
	n, g, err := names(name)
	if err != nil {
		return err
	}
	if r, _, err := procSet.Call(uintptr(unsafe.Pointer(n)), uintptr(unsafe.Pointer(g)), uintptr(unsafe.Pointer(p)), uintptr(size), Attributes); r == 0 { // #nosec G103 -- idem
		return varError("gravar", name, err)
	}
	return nil
}

func (v systemVars) Write(name string, value []byte) error {
	if len(value) == 0 {
		return errors.New("valor vazio")
	}
	return v.set(name, &value[0], len(value))
}

func (v systemVars) Delete(name string) error {
	var zero byte
	return v.set(name, &zero, 0)
}
