package localadmin

import (
	"context"
	"errors"
	"fmt"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"

	"github.com/tasantiago/patchd/internal/protocol"
)

const (
	// Supported: o Windows tem a conta de fábrica.
	Supported = true
	// Capability: o que o agente anuncia.
	Capability = protocol.CapabilityLocalAdmin
)

// SetSupport: só no Mac e no Linux.
var SetSupport func(ctx context.Context, account, pw string, old []string) (string, error)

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
	adminRID         = 500
	ufAccountDisable = 0x2
	filterNormal     = 0x2
	maxPreferred     = 0xFFFFFFFF
	levelPassword    = 1003 // USER_INFO_1003: só a senha
	tooShort         = 2245 // NERR_PasswordTooShort: a política de senha do computador recusou
)

// Refusal: quem não troca. No controlador de domínio, o RID 500 é o administrador do domínio inteiro. Com
// o LAPS da Microsoft, os dois trocariam a senha um do outro.
func Refusal() string {
	if s, ok := str(`SYSTEM\CurrentControlSet\Control\ProductOptions`, "ProductType"); ok && s == "LanmanNT" {
		return "este computador é um controlador de domínio: a conta de fábrica dele é a do domínio"
	}
	if v, ok := dword(`SOFTWARE\Policies\Microsoft Services\AdmPwd`, "AdmPwdEnabled"); ok && v == 1 {
		return "o LAPS da Microsoft já cuida da senha deste computador"
	}
	for _, k := range []string{`SOFTWARE\Microsoft\Policies\LAPS`, `SOFTWARE\Microsoft\Windows\CurrentVersion\Policies\LAPS`} {
		if v, ok := dword(k, "BackupDirectory"); ok && (v == 1 || v == 2) {
			return "o LAPS da Microsoft já cuida da senha deste computador"
		}
	}
	return ""
}

func open(key string) (registry.Key, bool) {
	k, err := registry.OpenKey(registry.LOCAL_MACHINE, key, registry.QUERY_VALUE|registry.WOW64_64KEY)
	return k, err == nil
}

func dword(key, name string) (uint64, bool) {
	k, ok := open(key)
	if !ok {
		return 0, false
	}
	defer k.Close()
	v, _, err := k.GetIntegerValue(name)
	return v, err == nil
}

func str(key, name string) (string, bool) {
	k, ok := open(key)
	if !ok {
		return "", false
	}
	defer k.Close()
	v, _, err := k.GetStringValue(name)
	return v, err == nil
}

// builtin acha a conta de fábrica pelo RID: o nome muda com o idioma, e a instituição pode tê-lo trocado.
func builtin() (name string, off bool, err error) {
	var buf *byte
	var n, total uint32
	if err := windows.NetUserEnum(nil, 20, filterNormal, &buf, maxPreferred, &n, &total, nil); err != nil {
		return "", false, fmt.Errorf("contas locais: %w", err)
	}
	defer func() { _ = windows.NetApiBufferFree(buf) }()
	for _, u := range unsafe.Slice((*userInfo20)(unsafe.Pointer(buf)), n) {
		if u.UserID == adminRID {
			return windows.UTF16PtrToString(u.Name), u.Flags&ufAccountDisable != 0, nil
		}
	}
	return "", false, errors.New("este computador não tem a conta de administrador de fábrica")
}

// Set troca a senha da conta de fábrica, sem precisar da anterior.
func Set(pw string) (account string, off bool, err error) {
	account, off, err = builtin()
	if err != nil {
		return "", false, err
	}
	return account, off, setPassword(account, pw)
}

func setPassword(account, pw string) error {
	name, err := windows.UTF16PtrFromString(account)
	if err != nil {
		return err
	}
	secret, err := windows.UTF16FromString(pw)
	if err != nil {
		return errors.New("a senha não pôde ser lida")
	}
	defer clear(secret)
	info := struct{ Password *uint16 }{&secret[0]}
	r, _, _ := procNetUserSetInfo.Call(0, uintptr(unsafe.Pointer(name)), levelPassword, uintptr(unsafe.Pointer(&info)), 0)
	switch r {
	case 0:
		return nil
	case tooShort:
		return errors.New("a política de senhas deste computador recusou a senha sorteada")
	}
	return fmt.Errorf("o Windows recusou a troca (NetUserSetInfo: erro %d)", r)
}
