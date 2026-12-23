package netshare

import (
	"context"
	"errors"
	"slices"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"

	"github.com/tasantiago/patchd/internal/protocol"
)

var procAddConnection = windows.NewLazySystemDLL("mpr.dll").NewProc("WNetAddConnection2W")

// ownShares: as unidades que a conta deste processo mapeou.
func ownShares() ([]Share, error) {
	u, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		return nil, err
	}
	return mapped("", u.User.Sid.String())
}

// ReadOwn confere as unidades de rede da pessoa, com a conta dela.
func ReadOwn(ctx context.Context) ([]Own, error) {
	list, err := ownShares()
	if err != nil && len(list) == 0 {
		return nil, err
	}
	got := check(ctx, list, func(ctx context.Context, s Share) (string, string) {
		ch := make(chan error, 1) // a abertura não aceita prazo: passou dele, termina sozinha depois
		go func() { ch <- readable(s.Path) }()
		select {
		case err := <-ch:
			return problemOf(err)
		case <-ctx.Done():
			return protocol.ShareSlow, ""
		}
	})
	out := make([]Own, len(got))
	for i, s := range got {
		out[i] = Own{DiagShare: s, Off: letterOff(s.Drive)}
	}
	return out, nil
}

func letterOff(drive string) bool {
	p, err := windows.UTF16PtrFromString(drive + `\`)
	return err == nil && windows.GetDriveType(p) == windows.DRIVE_NO_ROOT_DIR
}

type netResource struct {
	Scope, Type, DisplayType, Usage          uint32
	LocalName, RemoteName, Comment, Provider *uint16
}

// Reconnect liga de novo a letra. O caminho não vem de quem chama: sai do que a própria pessoa mapeou.
func Reconnect(drive string) error {
	list, err := ownShares()
	i := slices.IndexFunc(list, func(s Share) bool { return s.Drive == drive })
	if i < 0 {
		return errors.Join(errors.New("a pasta não está mais na lista"), err)
	}
	local, err1 := windows.UTF16PtrFromString(list[i].Drive)
	remote, err2 := windows.UTF16PtrFromString(list[i].Path)
	if err := errors.Join(err1, err2); err != nil {
		return err
	}
	const disk = 1
	nr := netResource{Type: disk, LocalName: local, RemoteName: remote}
	r, _, _ := procAddConnection.Call(uintptr(unsafe.Pointer(&nr)), 0, 0, 0) // #nosec G103 -- a API pede o endereço da estrutura
	switch code := syscall.Errno(r); code {
	case 0, windows.ERROR_ALREADY_ASSIGNED:
		return nil
	default:
		return code
	}
}
