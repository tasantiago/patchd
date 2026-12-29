package main

import (
	"fmt"
	"os/exec"
	"strings"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

func priv() {
	var t windows.Token
	_ = windows.OpenProcessToken(windows.CurrentProcess(), windows.TOKEN_ADJUST_PRIVILEGES|windows.TOKEN_QUERY, &t)
	var l windows.LUID
	_ = windows.LookupPrivilegeValue(nil, windows.StringToUTF16Ptr("SeSystemEnvironmentPrivilege"), &l)
	p := windows.Tokenprivileges{PrivilegeCount: 1}
	p.Privileges[0] = windows.LUIDAndAttributes{Luid: l, Attributes: windows.SE_PRIVILEGE_ENABLED}
	_ = windows.AdjustTokenPrivileges(t, false, &p, 0, nil, nil)
}

func ler(n string) string {
	b := make([]byte, 16)
	r, _, err := windows.NewLazySystemDLL("kernel32.dll").NewProc("GetFirmwareEnvironmentVariableW").Call(uintptr(unsafe.Pointer(windows.StringToUTF16Ptr(n))),
		uintptr(unsafe.Pointer(windows.StringToUTF16Ptr("{8be4df61-93ca-11d2-aa0d-00e098032b8c}"))), uintptr(unsafe.Pointer(&b[0])), 16)
	if r == 0 {
		return "nada (" + err.Error() + ")"
	}
	return fmt.Sprintf("%x", b[:r])
}

func main() {
	priv()
	sd := `C:\Windows\System32\shutdown.exe`
	fmt.Println("FATO aceita:", ler("OsIndicationsSupported"), "| recado no inicio:", ler("OsIndications"))
	bios := "patchd (job 1): este computador vai reiniciar em 10 minuto(s) e parar na tela da BIOS, para o atendimento da TI. Salve seu trabalho."
	ops := "patchd (job 2): este computador vai reiniciar em 10 minuto(s) e parar nas opções de inicialização, para o atendimento da TI. Salve seu trabalho."
	for _, a := range [][]string{
		{"/r", "/fw", "/t", "600", "/d", "p:2:4", "/c", bios}, {"/r", "/fw", "/t", "600", "/d", "p:2:4", "/c", bios}, {"/a"}, {"/a", "/fw"},
		{"/r", "/fw", "/t", "600", "/d", "p:2:4", "/c", bios}, {"/a", "/fw"}, {"/r", "/t", "600"}, {"/a", "/fw"},
		{"/r", "/o", "/t", "600", "/d", "p:2:4", "/c", ops}, {"/a"}, {"/r", "/o", "/t", "600"}, {"/a"}, {"/r", "/o", "/f", "/t", "600", "/d", "p:2:4", "/c", ops}, {"/a"},
		{"/r", "/o", "/t", "600", "/d", "p:2:17", "/c", "patchd"}, {"/a"},
	} {
		out, err := exec.Command(sd, a...).CombinedOutput()
		fmt.Printf("FATO %-60.60s => %v %s | recado: %s\n", strings.Join(a, " "), err, strings.TrimSpace(string(out)), ler("OsIndications"))
		time.Sleep(time.Second)
	}
}
