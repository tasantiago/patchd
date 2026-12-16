package telaremota

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"

	"github.com/tasantiago/patchd/internal/jobs"
)

// O lado do serviço (sessão 0): a pergunta na tela de quem está logado e o auxiliar aberto
// na sessão dele, com o token do próprio serviço (SYSTEM). Só um processo da sessão do
// usuário vê a tela dele; com o SYSTEM, vê também a tela do UAC e a de bloqueio, e o
// Windows deixa o clique chegar às janelas elevadas.

var (
	wtsapi32           = windows.NewLazySystemDLL("wtsapi32.dll")
	procWTSSendMessage = wtsapi32.NewProc("WTSSendMessageW")
	// WTSQuerySessionInformationW: quem está na sessão (para o resultado dizer quem respondeu).
	procWTSQuerySessionInformation = wtsapi32.NewProc("WTSQuerySessionInformationW")
)

// As classes do WTSQuerySessionInformation (WTS_INFO_CLASS).
const (
	wtsUserName   = 5
	wtsDomainName = 7
)

// ErrNoUser: ninguém logado na máquina (só a tela de login): a Tela remota não abre.
var ErrNoUser = errors.New("ninguém logado na máquina: a Tela remota precisa de alguém para aceitar")

const (
	mbYesNo         = 0x00000004
	mbIconQuestion  = 0x00000020
	mbDefButton2    = 0x00000100
	mbSystemModal   = 0x00001000
	mbSetForeground = 0x00010000
	mbTopmost       = 0x00040000
	idYes           = 6
	askSeconds      = 60
)

// activeUserSession: a sessão do console com alguém logado; sem ela, a primeira sessão ativa
// (área de trabalho remota) com alguém.
func activeUserSession() (uint32, error) {
	hasUser := func(id uint32) bool {
		var t windows.Token
		if windows.WTSQueryUserToken(id, &t) != nil {
			return false
		}
		_ = t.Close()
		return true
	}
	if id := windows.WTSGetActiveConsoleSessionId(); id != 0xFFFFFFFF && hasUser(id) {
		return id, nil
	}
	var infos *windows.WTS_SESSION_INFO
	var n uint32
	if err := windows.WTSEnumerateSessions(0, 0, 1, &infos, &n); err != nil {
		return 0, fmt.Errorf("listar as sessões: %w", err)
	}
	defer windows.WTSFreeMemory(uintptr(unsafe.Pointer(infos)))
	for _, s := range unsafe.Slice(infos, n) {
		if s.State == windows.WTSActive && s.SessionID != 0 && hasUser(s.SessionID) {
			return s.SessionID, nil
		}
	}
	return 0, ErrNoUser
}

// AskOnScreen mostra a pergunta na tela de quem está logado (por cima de tudo, "Não" como
// padrão) e espera a resposta por até 1 minuto. Sem resposta: não.
func AskOnScreen(ctx context.Context, p jobs.ScreenParams) (bool, error) {
	what := "VER"
	if p.Mode == jobs.ScreenControl {
		what = "VER E CONTROLAR (mouse e teclado)"
	}
	text := fmt.Sprintf("%s, do suporte, quer %s a tela deste computador.\n\nMotivo: %s\n\n"+
		"Vale até as %s. Enquanto durar, um aviso fica no alto da tela, com o botão Encerrar.\n\n"+
		"Permitir? (sem resposta em 1 minuto, o pedido é recusado)", p.By, what, p.Reason, p.Until.Local().Format("15:04"))
	ok, _, err := AskText(ctx, "patchd: pedido para ver a sua tela", text)
	return ok, err
}

// AskText mostra a pergunta (Sim ou Não, "Não" como padrão, por cima de tudo) na tela de
// quem está logado e espera até 1 minuto; who é a conta dessa sessão (DOMINIO\usuario).
// Sem resposta: não.
func AskText(ctx context.Context, title, text string) (ok bool, who string, err error) {
	sid, err := activeUserSession()
	if err != nil {
		return false, "", err
	}
	who = sessionUser(sid)
	t16, err := windows.UTF16FromString(title)
	if err != nil {
		return false, who, err
	}
	m16, err := windows.UTF16FromString(text)
	if err != nil {
		return false, who, err
	}
	type answer struct {
		resp uint32
		err  error
	}
	ch := make(chan answer, 1)
	go func() {
		var resp uint32
		r, _, e := procWTSSendMessage.Call(0, uintptr(sid),
			uintptr(unsafe.Pointer(&t16[0])), uintptr((len(t16)-1)*2),
			uintptr(unsafe.Pointer(&m16[0])), uintptr((len(m16)-1)*2),
			mbYesNo|mbIconQuestion|mbDefButton2|mbSystemModal|mbSetForeground|mbTopmost, askSeconds,
			uintptr(unsafe.Pointer(&resp)), 1)
		if r == 0 {
			ch <- answer{err: fmt.Errorf("mostrar a pergunta na tela: %w", e)}
			return
		}
		ch <- answer{resp: resp}
	}()
	select {
	case a := <-ch:
		return a.err == nil && a.resp == idYes, who, a.err
	case <-ctx.Done():
		return false, who, nil
	}
}

// sessionUser: DOMINIO\usuario da sessão ("" se não der para saber).
func sessionUser(sid uint32) string {
	query := func(class uint32) string {
		var buf *uint16
		var n uint32
		r, _, _ := procWTSQuerySessionInformation.Call(0, uintptr(sid), uintptr(class), uintptr(unsafe.Pointer(&buf)), uintptr(unsafe.Pointer(&n)))
		if r == 0 || buf == nil {
			return ""
		}
		defer windows.WTSFreeMemory(uintptr(unsafe.Pointer(buf)))
		return windows.UTF16PtrToString(buf)
	}
	user, domain := query(wtsUserName), query(wtsDomainName)
	switch {
	case user == "":
		return ""
	case domain == "":
		return user
	}
	return domain + `\` + user
}

// OpenHelper abre o auxiliar (o próprio executável do agente, com args) na sessão de quem
// está logado, com o token do serviço e os canos de stdin e stdout. Nenhum outro handle do
// agente vai para o auxiliar (a lista de herança é fechada).
func OpenHelper(exe string, args []string) (Source, error) {
	sid, err := activeUserSession()
	if err != nil {
		return nil, err
	}
	var self windows.Token
	if err := windows.OpenProcessToken(windows.CurrentProcess(), windows.TOKEN_DUPLICATE|windows.TOKEN_QUERY|windows.TOKEN_ASSIGN_PRIMARY|
		windows.TOKEN_ADJUST_DEFAULT|windows.TOKEN_ADJUST_SESSIONID, &self); err != nil {
		return nil, fmt.Errorf("token do serviço: %w", err)
	}
	defer self.Close()
	var tok windows.Token
	if err := windows.DuplicateTokenEx(self, windows.MAXIMUM_ALLOWED, nil, windows.SecurityImpersonation, windows.TokenPrimary, &tok); err != nil {
		return nil, fmt.Errorf("duplicar o token: %w", err)
	}
	defer tok.Close()
	if err := windows.SetTokenInformation(tok, windows.TokenSessionId, (*byte)(unsafe.Pointer(&sid)), 4); err != nil {
		return nil, fmt.Errorf("pôr o token na sessão %d: %w", sid, err)
	}

	sa := &windows.SecurityAttributes{Length: uint32(unsafe.Sizeof(windows.SecurityAttributes{})), InheritHandle: 1}
	var inR, inW, outR, outW windows.Handle
	if err := windows.CreatePipe(&inR, &inW, sa, 0); err != nil {
		return nil, err
	}
	if err := windows.CreatePipe(&outR, &outW, sa, 0); err != nil {
		closeAll(inR, inW)
		return nil, err
	}
	nul16, _ := windows.UTF16PtrFromString("NUL")
	nul, err := windows.CreateFile(nul16, windows.GENERIC_WRITE, windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE, sa, windows.OPEN_EXISTING, 0, 0)
	if err != nil {
		closeAll(inR, inW, outR, outW)
		return nil, err
	}
	// As pontas do agente não vão para o filho.
	_ = windows.SetHandleInformation(inW, windows.HANDLE_FLAG_INHERIT, 0)
	_ = windows.SetHandleInformation(outR, windows.HANDLE_FLAG_INHERIT, 0)

	attrs, err := windows.NewProcThreadAttributeList(1)
	if err != nil {
		closeAll(inR, inW, outR, outW, nul)
		return nil, err
	}
	defer attrs.Delete()
	handles := []windows.Handle{inR, outW, nul}
	if err := attrs.Update(windows.PROC_THREAD_ATTRIBUTE_HANDLE_LIST, unsafe.Pointer(&handles[0]), uintptr(len(handles))*unsafe.Sizeof(handles[0])); err != nil {
		closeAll(inR, inW, outR, outW, nul)
		return nil, err
	}
	desktop, _ := windows.UTF16PtrFromString(`winsta0\default`)
	si := windows.StartupInfoEx{
		StartupInfo: windows.StartupInfo{
			Cb: uint32(unsafe.Sizeof(windows.StartupInfoEx{})), Desktop: desktop,
			Flags:    windows.STARTF_USESTDHANDLES | windows.STARTF_USESHOWWINDOW,
			StdInput: inR, StdOutput: outW, StdErr: nul, ShowWindow: windows.SW_HIDE,
		},
		ProcThreadAttributeList: attrs.List(),
	}
	exe16, err := windows.UTF16PtrFromString(exe)
	if err != nil {
		closeAll(inR, inW, outR, outW, nul)
		return nil, err
	}
	cmd16, err := windows.UTF16PtrFromString(windows.ComposeCommandLine(append([]string{exe}, args...)))
	if err != nil {
		closeAll(inR, inW, outR, outW, nul)
		return nil, err
	}
	var pi windows.ProcessInformation
	syscall.ForkLock.Lock() // nenhum outro processo do agente nasce com estes canos
	err = windows.CreateProcessAsUser(tok, exe16, cmd16, nil, nil, true,
		windows.CREATE_NO_WINDOW|windows.EXTENDED_STARTUPINFO_PRESENT|windows.CREATE_UNICODE_ENVIRONMENT, nil, nil, &si.StartupInfo, &pi)
	syscall.ForkLock.Unlock()
	closeAll(inR, outW, nul) // as pontas do filho: agora são dele
	if err != nil {
		closeAll(inW, outR)
		return nil, fmt.Errorf("abrir o auxiliar na sessão %d: %w", sid, err)
	}
	_ = windows.CloseHandle(pi.Thread)
	w := os.NewFile(uintptr(inW), "tela-stdin")
	r := os.NewFile(uintptr(outR), "tela-stdout")
	proc := pi.Process
	end := func() error {
		_ = w.Close()
		if ev, _ := windows.WaitForSingleObject(proc, 3000); ev != windows.WAIT_OBJECT_0 {
			_ = windows.TerminateProcess(proc, 1)
			_, _ = windows.WaitForSingleObject(proc, 2000)
		}
		_ = r.Close()
		return windows.CloseHandle(proc)
	}
	return NewHelperSource(w, r, end), nil
}

func closeAll(hs ...windows.Handle) {
	for _, h := range hs {
		if h != 0 {
			_ = windows.CloseHandle(h)
		}
	}
}

// HelperArgs: a linha de comando do auxiliar (o que o aviso na tela mostra).
func HelperArgs(p jobs.ScreenParams) []string {
	return []string{"tela-auxiliar", "-por", p.By, "-modo", p.Mode, "-ate", p.Until.UTC().Format(time.RFC3339)}
}

// sanitize: o texto do aviso, numa linha.
func sanitize(s string) string {
	return strings.Join(strings.Fields(s), " ")
}
