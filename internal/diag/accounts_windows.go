package diag

import (
	"context"
	"fmt"
	"strings"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"

	"github.com/tasantiago/patchd/internal/protocol"
)

var (
	netapi32             = windows.NewLazySystemDLL("netapi32.dll")
	procDsGetDcName      = netapi32.NewProc("DsGetDcNameW")
	procNetUserModalsGet = netapi32.NewProc("NetUserModalsGet")
	winAccounts          = accountBlock(winAccount)
	notInDirectory       = []string{"azuread", "microsoftaccount", "nt authority", "nt service", "window manager", "font driver host"}
)

// userInfo3 é a USER_INFO_3 (lmaccess.h).
type userInfo3 struct {
	Name, Password                            *uint16
	PasswordAge, Priv                         uint32
	HomeDir, Comment                          *uint16
	Flags                                     uint32
	ScriptPath                                *uint16
	AuthFlags                                 uint32
	FullName, UsrComment, Parms, Workstations *uint16
	LastLogon, LastLogoff, AcctExpires        uint32
	MaxStorage, UnitsPerWeek                  uint32
	LogonHours                                *byte
	BadPwCount, NumLogons                     uint32
	LogonServer                               *uint16
	CountryCode, CodePage, UserID, GroupID    uint32
	Profile, HomeDirDrive                     *uint16
	PasswordExpired                           uint32
}

// userModals0 é a USER_MODALS_INFO_0: a política de senha.
type userModals0 struct {
	MinPasswdLen, MaxPasswdAge, MinPasswdAge, ForceLogoff, PasswordHistLen uint32
}

// domainControllerInfo é o começo da DOMAIN_CONTROLLER_INFO.
type domainControllerInfo struct {
	Name *uint16
	rest [64]byte //nolint:unused // o resto da estrutura não é lido
}

// winAccount pergunta a situação da conta: a do domínio, ao controlador, com a conta da máquina (o
// agente roda como SYSTEM; é o que o "net user /domain" faz); a local, à própria máquina.
func winAccount(_ context.Context, c *Collector, account string) (protocol.DiagAccount, error) {
	domain, user, ok := strings.Cut(account, `\`)
	if !ok || user == "" {
		return protocol.DiagAccount{}, errNotHere
	}
	for _, n := range notInDirectory {
		if strings.EqualFold(domain, n) {
			return protocol.DiagAccount{}, errNotHere // a conta mora na nuvem: o controlador não a conhece
		}
	}
	computer, _ := windows.ComputerName()
	local := strings.EqualFold(domain, computer)
	var server *uint16
	if !local {
		s, err := domainController(domain)
		if err != nil {
			return protocol.DiagAccount{}, err
		}
		server = s
	}
	return netUser(server, account, user, local, c.Now())
}

func netUser(server *uint16, account, user string, local bool, now time.Time) (protocol.DiagAccount, error) {
	name, err := windows.UTF16PtrFromString(user)
	if err != nil {
		return protocol.DiagAccount{}, err
	}
	var buf *byte
	if err := windows.NetUserGetInfo(server, name, 3, &buf); err != nil {
		return protocol.DiagAccount{}, fmt.Errorf("a conta não foi lida: %w", err)
	}
	defer func() { _ = windows.NetApiBufferFree(buf) }()
	u := (*userInfo3)(unsafe.Pointer(buf)) // #nosec G103 -- o buffer é da NetUserGetInfo, no nível pedido
	maxAge := uint32(timeqForever)
	var mbuf *byte
	// #nosec G103 -- ponteiros para variáveis locais, só durante a chamada
	if r, _, _ := procNetUserModalsGet.Call(uintptr(unsafe.Pointer(server)), 0, uintptr(unsafe.Pointer(&mbuf))); r == 0 && mbuf != nil {
		maxAge = (*userModals0)(unsafe.Pointer(mbuf)).MaxPasswdAge // #nosec G103 -- idem, nível 0
		_ = windows.NetApiBufferFree(mbuf)
	}
	return netAccount(account, local, u.Flags, u.PasswordExpired, u.PasswordAge, maxAge, u.AcctExpires, now), nil
}

// domainController acha um controlador do domínio ("\\\\DC01").
func domainController(domain string) (*uint16, error) {
	name, err := windows.UTF16PtrFromString(domain)
	if err != nil {
		return nil, err
	}
	var info *domainControllerInfo
	// #nosec G103 -- ponteiros para variáveis locais, só durante a chamada
	r, _, _ := procDsGetDcName.Call(0, uintptr(unsafe.Pointer(name)), 0, 0, 0, uintptr(unsafe.Pointer(&info)))
	if r != 0 || info == nil {
		return nil, fmt.Errorf("nenhum controlador do domínio %s respondeu: %w", domain, windows.Errno(r))
	}
	defer func() { _ = windows.NetApiBufferFree((*byte)(unsafe.Pointer(info))) }() // #nosec G103 -- buffer da DsGetDcName
	return windows.UTF16PtrFromString(windows.UTF16PtrToString(info.Name))
}
