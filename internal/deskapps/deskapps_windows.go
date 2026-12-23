package deskapps

import (
	"context"
	"errors"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"

	"github.com/tasantiago/patchd/internal/platform"
)

var (
	user32        = windows.NewLazySystemDLL("user32.dll")
	procIsHung    = user32.NewProc("IsHungAppWindow")
	procGetText   = user32.NewProc("GetWindowTextW")
	procGetWindow = user32.NewProc("GetWindow")
	procPost      = user32.NewProc("PostMessageW")
	procGhostOf   = user32.NewProc("GhostWindowFromHungWindow") // não documentada: a cópia que o Windows mostra no lugar da travada
)

const (
	gwOwner    = 4
	wmClose    = 0x0010
	maxWindows = 2000
	closeWait  = 8 * time.Second
	killWait   = 5 * time.Second
	closeCheck = 200 * time.Millisecond
)

// O Windows chama a mesma função para cada janela; uma lista por vez.
var (
	listing  sync.Mutex
	found    []windows.HWND
	collectW = sync.OnceValue(func() uintptr {
		return windows.NewCallback(func(h windows.HWND, _ uintptr) uintptr {
			if len(found) >= maxWindows {
				return 0
			}
			found = append(found, h)
			return 1
		})
	})
)

// live é a janela no Windows.
type live struct {
	window
	handle uintptr
	pid    uint32
}

// windowsOpen: as janelas com título, sem dona, que a pessoa vê.
func windowsOpen() ([]live, error) {
	listing.Lock()
	found = nil
	err := windows.EnumWindows(collectW(), nil)
	list := found
	found = nil
	listing.Unlock()
	if err != nil && len(list) == 0 {
		return nil, err
	}
	names := map[uint32]string{}
	var out []live
	for _, h := range list {
		hung, _, _ := procIsHung.Call(uintptr(h))
		if !windows.IsWindowVisible(h) && (hung == 0 || !ghosted(h)) {
			continue
		}
		if owner, _, _ := procGetWindow.Call(uintptr(h), gwOwner); owner != 0 {
			continue
		}
		title := titleOf(h)
		if title == "" {
			continue
		}
		var pid uint32
		if _, err := windows.GetWindowThreadProcessId(h, &pid); err != nil || pid == 0 {
			continue
		}
		exe, ok := names[pid]
		if !ok {
			exe = exeOf(pid)
			names[pid] = exe
		}
		out = append(out, live{window{exe: exe, title: title, hung: hung != 0}, uintptr(h), pid})
	}
	return out, nil
}

func ghosted(h windows.HWND) bool {
	if procGhostOf.Find() != nil {
		return false
	}
	g, _, _ := procGhostOf.Call(uintptr(h))
	return g != 0
}

// titleOf lê o título guardado: não pergunta à janela, e por isso não trava junto com ela.
func titleOf(h windows.HWND) string {
	buf := make([]uint16, 256)
	n, _, _ := procGetText.Call(uintptr(h), uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf))) // #nosec G103 -- a API pede o endereço do texto
	return windows.UTF16ToString(buf[:min(int(n), len(buf))])                                    // #nosec G115 -- até 255
}

func exeOf(pid uint32) string {
	h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, pid)
	if err != nil {
		return ""
	}
	defer windows.CloseHandle(h)
	buf := make([]uint16, 1024)
	n := uint32(len(buf)) // #nosec G115 -- tamanho fixo
	if err := windows.QueryFullProcessImageName(h, 0, &buf[0], &n); err != nil {
		return ""
	}
	return filepath.Base(windows.UTF16ToString(buf[:n]))
}

// Open: os programas com janela na tela da pessoa, os travados na frente.
func Open() ([]App, error) {
	list, err := windowsOpen()
	if err != nil {
		return nil, err
	}
	all := make([]window, 0, len(list))
	for _, w := range list {
		all = append(all, w.window)
	}
	return group(all), nil
}

func windowsOf(exe string) ([]live, error) {
	list, err := windowsOpen()
	return slices.DeleteFunc(list, func(w live) bool { return !strings.EqualFold(w.exe, exe) }), err
}

// Close pede ao programa que feche, como o X da janela: ele ainda pergunta se é para salvar.
func Close(ctx context.Context, exe string) error {
	if !Closable(exe) {
		return ErrNotOpen
	}
	list, err := windowsOf(exe)
	if err != nil {
		return err
	}
	if len(list) == 0 {
		return ErrNotOpen
	}
	sent := false
	for _, w := range list {
		r, _, err := procPost.Call(w.handle, wmClose, 0, 0)
		if r != 0 {
			sent = true
		} else if errors.Is(err, windows.ERROR_ACCESS_DENIED) && !sent {
			return ErrElevated
		}
	}
	return gone(ctx, closeWait, func() bool {
		list, err := windowsOf(exe)
		return err == nil && len(list) == 0
	})
}

// Kill encerra à força os processos do programa que têm uma janela travada, e só eles: o que não foi salvo se
// perde. O que voltou a responder no meio do caminho fica como está.
func Kill(ctx context.Context, exe string) error {
	if !Closable(exe) {
		return ErrNotOpen
	}
	list, err := windowsOf(exe)
	if err != nil {
		return err
	}
	if len(list) == 0 {
		return ErrNotOpen
	}
	var pids []uint32
	for _, w := range list {
		if w.hung && !slices.Contains(pids, w.pid) {
			pids = append(pids, w.pid)
		}
	}
	if len(pids) == 0 {
		return ErrAnswered
	}
	for _, pid := range pids {
		if err := platform.KillProcess(pid, exe); errors.Is(err, windows.ERROR_ACCESS_DENIED) {
			return ErrElevated
		} else if err != nil {
			return err
		}
	}
	return gone(ctx, killWait, func() bool {
		list, err := windowsOf(exe)
		return err == nil && !slices.ContainsFunc(list, func(w live) bool { return slices.Contains(pids, w.pid) })
	})
}

func gone(ctx context.Context, wait time.Duration, done func() bool) error {
	for end := time.Now().Add(wait); time.Now().Before(end); {
		if done() {
			return nil
		}
		select {
		case <-ctx.Done():
			return ErrStillOpen
		case <-time.After(closeCheck):
		}
	}
	return ErrStillOpen
}
