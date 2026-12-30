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
	levelFlags       = 1008 // USER_INFO_1008: só as opções da conta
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
	name, flags, err := localAccount(func(u userInfo20) bool { return u.UserID == adminRID })
	if err == nil && name == "" {
		err = errors.New("este computador não tem a conta de administrador de fábrica")
	}
	return name, flags&ufAccountDisable != 0, err
}

// localAccount: a primeira conta local que is aceita, com as opções dela. name "": nenhuma.
func localAccount(is func(userInfo20) bool) (name string, flags uint32, err error) {
	var buf *byte
	var n, total uint32
	if err := windows.NetUserEnum(nil, 20, filterNormal, &buf, maxPreferred, &n, &total, nil); err != nil {
		return "", 0, fmt.Errorf("contas locais: %w", err)
	}
	defer func() { _ = windows.NetApiBufferFree(buf) }()
	for _, u := range unsafe.Slice((*userInfo20)(unsafe.Pointer(buf)), n) {
		if is(u) {
			return windows.UTF16PtrToString(u.Name), u.Flags, nil
		}
	}
	return "", 0, nil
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

// NewSwitch cuida da conta de fábrica ligada para um atendimento.
func NewSwitch(dir string, warn func(string, ...any)) *Switch {
	s := newSwitch(dir, warn)
	s.refusal, s.account = Refusal, builtin
	s.turn = func(on bool) error { return turnAccount(func(u userInfo20) bool { return u.UserID == adminRID }, on) }
	return s
}

// turnAccount liga ou desliga a conta que is aceita. As outras opções dela (a senha que não vence, por exemplo) ficam como estão.
func turnAccount(is func(userInfo20) bool, on bool) error {
	account, flags, err := localAccount(is)
	if err != nil {
		return err
	}
	if account == "" {
		return errors.New("a conta não existe neste computador")
	}
	name, err := windows.UTF16PtrFromString(account)
	if err != nil {
		return err
	}
	info := struct{ Flags uint32 }{flags | ufAccountDisable}
	if on {
		info.Flags = flags &^ ufAccountDisable
	}
	if r, _, _ := procNetUserSetInfo.Call(0, uintptr(unsafe.Pointer(name)), levelFlags, uintptr(unsafe.Pointer(&info)), 0); r != 0 {
		return fmt.Errorf("o Windows recusou (NetUserSetInfo: erro %d)", r)
	}
	return nil
}
