package localadmin

import (
	"testing"
	"unsafe"

	"golang.org/x/sys/windows"

	"github.com/tasantiago/patchd/internal/adminpw"
)

// userInfo1 é o USER_INFO_1.
type userInfo1 struct {
	Name, Password    *uint16
	PasswordAge, Priv uint32
	HomeDir, Comment  *uint16
	Flags             uint32
	ScriptPath        *uint16
}

// O Windows de verdade aceita a senha sorteada e a chamada como a fazemos, numa conta só do teste. A de
// fábrica só é lida: a senha dela não muda na máquina de quem roda o teste.
func TestSenhaNoWindowsDeVerdade(t *testing.T) {
	if name, off, err := builtin(); err != nil || name == "" {
		t.Errorf("a conta de fábrica: %q %v %v", name, off, err)
	}
	t.Logf("recusa: %q", Refusal())
	if !windows.GetCurrentProcessToken().IsElevated() {
		t.Skip("precisa de administrador")
	}
	const conta = "patchd-teste-lap"
	name, _ := windows.UTF16PtrFromString(conta)
	first, _ := windows.UTF16PtrFromString(adminpw.Generate())
	u := userInfo1{Name: name, Password: first, Priv: 1, Flags: 0x1 | 0x200}
	if r, _, _ := netapi32.NewProc("NetUserAdd").Call(0, 1, uintptr(unsafe.Pointer(&u)), 0); r != 0 {
		t.Skipf("não deu para criar a conta do teste: %d", r)
	}
	t.Cleanup(func() { netapi32.NewProc("NetUserDel").Call(0, uintptr(unsafe.Pointer(name))) })
	pw := adminpw.Generate()
	if err := setPassword(conta, pw); err != nil {
		t.Fatal(err)
	}
	if !entra(t, conta, pw) {
		t.Error("a senha posta não entra")
	}
	if entra(t, conta, adminpw.Generate()) {
		t.Error("outra senha entra")
	}
}

func entra(t *testing.T, conta, pw string) bool {
	t.Helper()
	n, _ := windows.UTF16PtrFromString(conta)
	d, _ := windows.UTF16PtrFromString(".")
	p, _ := windows.UTF16PtrFromString(pw)
	var tok windows.Token
	r, _, _ := windows.NewLazySystemDLL("advapi32.dll").NewProc("LogonUserW").Call(uintptr(unsafe.Pointer(n)), uintptr(unsafe.Pointer(d)),
		uintptr(unsafe.Pointer(p)), 3, 0, uintptr(unsafe.Pointer(&tok))) // 3: logon de rede
	if r != 0 {
		_ = tok.Close()
	}
	return r != 0
}
