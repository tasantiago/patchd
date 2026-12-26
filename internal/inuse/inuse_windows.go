package inuse

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	rstrtmgr     = windows.NewLazySystemDLL("rstrtmgr.dll")
	procStart    = rstrtmgr.NewProc("RmStartSession")
	procRegister = rstrtmgr.NewProc("RmRegisterResources")
	procList     = rstrtmgr.NewProc("RmGetList")
	procEnd      = rstrtmgr.NewProc("RmEndSession")
)

const noRecall = 0x00100000 // FILE_FLAG_OPEN_NO_RECALL: o que está só na nuvem fica lá

// probe pede para gravar, sem gravar nada: o Windows diz se é a conta, a marca de somente leitura ou outro programa.
func probe(f *File) {
	name, err := windows.UTF16PtrFromString(f.Path)
	if err != nil {
		return
	}
	attrs, err := windows.GetFileAttributes(name)
	if err != nil {
		f.Silent = true
		return
	}
	f.Web = fromWeb(f.Path)
	if attrs&windows.FILE_ATTRIBUTE_READONLY != 0 {
		f.ReadOnly = true
		return
	}
	h, err := windows.CreateFile(name, windows.GENERIC_WRITE, windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE, nil, windows.OPEN_EXISTING, noRecall, 0)
	switch {
	case err == nil:
		_ = windows.CloseHandle(h)
	case errors.Is(err, windows.ERROR_SHARING_VIOLATION), errors.Is(err, windows.ERROR_LOCK_VIOLATION):
		f.Locked = true
		f.Programs = holders(f.Path)
	case errors.Is(err, windows.ERROR_ACCESS_DENIED), errors.Is(err, windows.ERROR_WRITE_PROTECT):
		f.Denied = true
	default:
		f.Silent = true
	}
}

// unreachable: nem a pasta compartilhada responde: o que falta é o servidor, e não o arquivo. O Windows diz "não existe" nos
// dois casos.
func unreachable(path string) bool {
	share := filepath.VolumeName(path)
	if !strings.HasPrefix(share, `\\`) {
		return false
	}
	_, err := os.Stat(share + `\`) // #nosec G304 G703 -- só confere, com a conta da própria pessoa
	return err != nil
}

// fromWeb: a marca que o Windows põe no que foi baixado.
func fromWeb(path string) bool {
	b, _, ok := small(path + ":Zone.Identifier")
	return ok && (strings.Contains(string(b), "ZoneId=3") || strings.Contains(string(b), "ZoneId=4"))
}

// processInfo é o RM_PROCESS_INFO.
type processInfo struct {
	PID         uint32
	Started     windows.Filetime
	App         [256]uint16
	Service     [64]uint16
	Kind        uint32
	Status      uint32
	Session     uint32
	Restartable int32
}

// Holders: os programas deste computador que têm o arquivo aberto agora. Vazio: nenhum, ou o Windows não disse.
func Holders(path string) []string { return holders(path) }

// holders: os programas deste computador que têm o arquivo aberto, pelo Gerenciador de Reinicialização do Windows.
func holders(path string) (out []string) {
	if procStart.Find() != nil {
		return nil
	}
	var session uint32
	key := make([]uint16, 64)
	if r, _, _ := procStart.Call(uintptr(unsafe.Pointer(&session)), 0, uintptr(unsafe.Pointer(&key[0]))); r != 0 { // #nosec G103 -- a API pede os endereços
		return nil
	}
	defer func() { _, _, _ = procEnd.Call(uintptr(session)) }()
	name, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return nil
	}
	if r, _, _ := procRegister.Call(uintptr(session), 1, uintptr(unsafe.Pointer(&name)), 0, 0, 0, 0); r != 0 { // #nosec G103 -- idem
		return nil
	}
	list := make([]processInfo, 16)
	needed, count, reason := uint32(0), uint32(len(list)), uint32(0)                                                                                                                   // #nosec G115 -- tamanho fixo
	r, _, _ := procList.Call(uintptr(session), uintptr(unsafe.Pointer(&needed)), uintptr(unsafe.Pointer(&count)), uintptr(unsafe.Pointer(&list[0])), uintptr(unsafe.Pointer(&reason))) // #nosec G103 -- idem
	if r != 0 {
		return nil
	}
	for _, p := range list[:min(int(count), len(list))] {
		if n := person(windows.UTF16ToString(p.App[:])); n != "" && !slices.Contains(out, n) && len(out) < 4 {
			out = append(out, n)
		}
	}
	return out
}

// openHere: quem está com o arquivo aqui já saiu em holders.
func openHere() []string { return nil }

func account() string { return os.Getenv("USERDOMAIN") + `\` + os.Getenv("USERNAME") }

// ownerOf: quem criou a marca. Numa pasta de rede é a conta de quem abriu o arquivo, e vale mais do que o nome que a pessoa
// deu ao Office.
func ownerOf(path string) (name string, mine bool) {
	sd, err := windows.GetNamedSecurityInfo(filepath.Clean(path), windows.SE_FILE_OBJECT, windows.OWNER_SECURITY_INFORMATION)
	if err != nil {
		return "", false
	}
	sid, _, err := sd.Owner()
	if err != nil || sid == nil {
		return "", false
	}
	if u, err := windows.GetCurrentProcessToken().GetTokenUser(); err == nil && sid.Equals(u.User.Sid) {
		mine = true
	}
	user, domain, kind, err := sid.LookupAccount("")
	if err != nil || kind != windows.SidTypeUser {
		return "", mine
	}
	if domain != "" {
		user = domain + `\` + user
	}
	return person(user), mine
}
