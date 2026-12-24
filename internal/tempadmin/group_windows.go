package tempadmin

import (
	"errors"
	"fmt"
	"strings"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

var (
	netapi32   = windows.NewLazySystemDLL("netapi32.dll")
	addMembers = netapi32.NewProc("NetLocalGroupAddMembers")
	delMembers = netapi32.NewProc("NetLocalGroupDelMembers")
	getMembers = netapi32.NewProc("NetLocalGroupGetMembers")
)

const (
	alreadyMember = 1378 // ERROR_MEMBER_IN_ALIAS
	notMember     = 1377 // ERROR_MEMBER_NOT_IN_ALIAS
	noMember      = 1387 // ERROR_NO_SUCH_MEMBER: a conta foi apagada
	maxPreferred  = 0xFFFFFFFF
)

// New monta o guardião. nil: num controlador de domínio, o grupo é o do domínio inteiro.
func New(dir string, warn func(string, ...any)) *Keeper {
	k, err := registry.OpenKey(registry.LOCAL_MACHINE, `SYSTEM\CurrentControlSet\Control\ProductOptions`, registry.QUERY_VALUE)
	if err != nil {
		return nil
	}
	defer k.Close()
	if s, _, err := k.GetStringValue("ProductType"); err != nil || s == "LanmanNT" {
		return nil
	}
	return newKeeper(localAdmins{}, dir, warn)
}

type localAdmins struct{}

// name: o nome do grupo muda com o idioma do Windows; o SID, não.
func (localAdmins) name() (*uint16, error) {
	sid, err := windows.CreateWellKnownSid(windows.WinBuiltinAdministratorsSid)
	if err != nil {
		return nil, err
	}
	group, _, _, err := sid.LookupAccount("")
	if err != nil {
		return nil, fmt.Errorf("nome do grupo de administradores: %w", err)
	}
	return windows.UTF16PtrFromString(group)
}

func (localAdmins) Person(account string) (id, refusal string, err error) {
	if !strings.Contains(account, `\`) { // o Windows procuraria em vários lugares, e podia achar outra pessoa
		return "", "no Windows, a conta vai com o domínio (DOMINIO\\usuario)", nil
	}
	sid, _, kind, err := windows.LookupSID("", account)
	if err != nil {
		return "", "", err
	}
	if kind != windows.SidTypeUser {
		return "", account + " não é a conta de uma pessoa", nil
	}
	return sid.String(), "", nil
}

// member é a LOCALGROUP_MEMBERS_INFO_0.
type member struct{ Sid *windows.SID }

func (g localAdmins) Has(id string) (bool, error) {
	want, err := windows.StringToSid(id)
	if err != nil {
		return false, err
	}
	name, err := g.name()
	if err != nil {
		return false, err
	}
	var buf *byte
	var read, total uint32
	r, _, _ := getMembers.Call(0, uintptr(unsafe.Pointer(name)), 0, uintptr(unsafe.Pointer(&buf)), maxPreferred, uintptr(unsafe.Pointer(&read)), uintptr(unsafe.Pointer(&total)), 0)
	if r != 0 {
		return false, fmt.Errorf("NetLocalGroupGetMembers: erro %d", r)
	}
	defer func() { _ = windows.NetApiBufferFree(buf) }()
	for _, m := range unsafe.Slice((*member)(unsafe.Pointer(buf)), read) {
		if m.Sid != nil && m.Sid.Equals(want) {
			return true, nil
		}
	}
	return false, nil
}

func (g localAdmins) change(proc *windows.LazyProc, id string, fine ...uintptr) error {
	sid, err := windows.StringToSid(id)
	if err != nil {
		return err
	}
	name, err := g.name()
	if err != nil {
		return err
	}
	m := member{Sid: sid}
	r, _, _ := proc.Call(0, uintptr(unsafe.Pointer(name)), 0, uintptr(unsafe.Pointer(&m)), 1)
	if r == 0 {
		return nil
	}
	for _, ok := range fine {
		if r == ok {
			return nil
		}
	}
	if e := windows.Errno(r); e == windows.ERROR_ACCESS_DENIED {
		return errors.New("o Windows recusou: acesso negado")
	}
	return fmt.Errorf("%s: erro %d", proc.Name, r)
}

func (g localAdmins) Add(id string, _ time.Time) error {
	return g.change(addMembers, id, alreadyMember)
}
func (g localAdmins) Remove(id string) error { return g.change(delMembers, id, notMember, noMember) }
