package main

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	shell32                   = windows.NewLazySystemDLL("shell32.dll")
	procShellExecuteExW       = shell32.NewProc("ShellExecuteExW")
	setupKernel32             = windows.NewLazySystemDLL("kernel32.dll")
	procGetConsoleProcessList = setupKernel32.NewProc("GetConsoleProcessList")
	procFreeConsole           = setupKernel32.NewProc("FreeConsole")
	procSetConsoleTitleW      = setupKernel32.NewProc("SetConsoleTitleW")
)

// setupTitle: o nome da janela.
const setupTitle = "Agente da equipe de TI"

func newSetupUI(quiet bool, out io.Writer) setupUI {
	ui := setupUI{Quiet: quiet || !someoneThere(), Out: out, Elevate: elevateSelf, Tell: func(string, bool) {},
		Admin: isAdmin}
	if !ui.Quiet {
		_, _, _ = procSetConsoleTitleW.Call(uintptr(unsafe.Pointer(windows.StringToUTF16Ptr(setupTitle))))
		ui.Tell = tellOnScreen
	}
	return ui
}

// isAdmin: elevado, e com o grupo Administradores valendo. O "Executar como usuário comum" tira o grupo e deixa o processo dizendo que é elevado.
func isAdmin() bool {
	sid, err := windows.CreateWellKnownSid(windows.WinBuiltinAdministratorsSid)
	if err != nil {
		return false
	}
	member, err := windows.Token(0).IsMember(sid)
	return err == nil && member && windows.GetCurrentProcessToken().IsElevated()
}

// someoneThere: o processo está na área de trabalho de alguém. O serviço, o script de inicialização da GPO e o PsExec -s rodam na sessão 0, onde uma
// janela esperaria para sempre.
func someoneThere() bool {
	var session uint32
	return windows.ProcessIdToSessionId(windows.GetCurrentProcessId(), &session) == nil && session != 0
}

func tellOnScreen(text string, bad bool) {
	icon := uint32(windows.MB_ICONINFORMATION)
	if bad {
		icon = windows.MB_ICONERROR
	}
	_, _ = windows.MessageBox(0, windows.StringToUTF16Ptr(strings.ReplaceAll(text, "\x00", " ")), windows.StringToUTF16Ptr(setupTitle), icon|windows.MB_SETFOREGROUND|windows.MB_TOPMOST)
}

// shellExecuteInfo é o SHELLEXECUTEINFOW.
type shellExecuteInfo struct {
	size       uint32
	mask       uint32
	hwnd       windows.Handle
	verb       *uint16
	file       *uint16
	parameters *uint16
	directory  *uint16
	show       int32
	instApp    windows.Handle
	idList     uintptr
	class      *uint16
	keyClass   windows.Handle
	hotKey     uint32
	icon       windows.Handle
	process    windows.Handle
}

const (
	seeMaskNoCloseProcess = 0x40  // devolve o processo, para esperar por ele
	seeMaskNoAsync        = 0x100 // termina de abrir antes de voltar
	seeMaskNoUI           = 0x400 // o erro volta para cá, e não numa janela do Windows
)

// elevateSelf abre este arquivo como administrador (a pergunta do Windows) e espera terminar.
func elevateSelf() (int, error) {
	self, err := os.Executable()
	if err != nil {
		return 0, err
	}
	closeOwnConsole() // daqui em diante, a janela é a da outra abertura
	if onNetwork(self) {
		// A conta de administrador pode não enxergar a unidade mapeada nem a pasta da rede de quem abriu.
		dir, err := os.MkdirTemp("", "patchd-")
		if err != nil {
			return 0, err
		}
		defer os.RemoveAll(dir)
		local := filepath.Join(dir, filepath.Base(self))
		if err := copyFile(self, local); err != nil {
			return 0, fmt.Errorf("copiar o instalador da rede: %w", err)
		}
		self = local
	}
	file, err := windows.UTF16PtrFromString(self)
	if err != nil {
		return 0, err
	}
	info := shellExecuteInfo{mask: seeMaskNoCloseProcess | seeMaskNoAsync | seeMaskNoUI, verb: windows.StringToUTF16Ptr("runas"), file: file,
		parameters: windows.StringToUTF16Ptr(elevatedArg), show: windows.SW_SHOWNORMAL}
	info.size = uint32(unsafe.Sizeof(info))
	if ok, _, err := procShellExecuteExW.Call(uintptr(unsafe.Pointer(&info))); ok == 0 {
		switch {
		case errors.Is(err, windows.ERROR_CANCELLED):
			return 0, errElevationRefused
		case errors.Is(err, windows.ERROR_ACCESS_DISABLED_BY_POLICY): // UAC: "negar automaticamente" ao usuário comum
			return 0, errElevationBlocked
		}
		return 0, err
	}
	if info.process == 0 {
		return 0, errors.New("o Windows não devolveu o processo")
	}
	defer func() { _ = windows.CloseHandle(info.process) }()
	if _, err := windows.WaitForSingleObject(info.process, windows.INFINITE); err != nil {
		return 0, err
	}
	var code uint32
	if err := windows.GetExitCodeProcess(info.process, &code); err != nil {
		return 0, err
	}
	return int(code), nil // #nosec G115 -- os códigos de saída são pequenos
}

// closeOwnConsole fecha a janela preta que o Windows abriu para os dois cliques. A de quem digitou o comando tem outro dono, e fica.
func closeOwnConsole() {
	var ids [4]uint32
	if n, _, _ := procGetConsoleProcessList.Call(uintptr(unsafe.Pointer(&ids[0])), uintptr(len(ids))); n == 1 {
		_, _, _ = procFreeConsole.Call()
	}
}

// onNetwork: o arquivo está numa pasta ou numa unidade da rede.
func onNetwork(path string) bool {
	if strings.HasPrefix(path, `\\`) {
		return true
	}
	root, err := windows.UTF16PtrFromString(filepath.VolumeName(path) + `\`)
	return err == nil && windows.GetDriveType(root) == windows.DRIVE_REMOTE
}

func copyFile(from, to string) error {
	in, err := os.Open(from) // #nosec G304 -- o próprio executável
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(to, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o700) // #nosec G302 G304 -- numa pasta nova, só de quem abriu
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		_ = out.Close()
		return err
	}
	return out.Close()
}
