//go:build !windows

package bait

import (
	"os"
	"syscall"
)

// own entrega a isca ao dono da pasta: o programa malicioso roda com a conta dele, e precisa
// conseguir mexer nela para o agente perceber.
func own(root *os.Root, name string, h Home) error { return root.Lchown(name, h.UID, h.GID) }

func hide(string) {} // a pasta aparece: o nome diz o que ela é

// OwnerOf: o dono da pasta de um usuário.
func OwnerOf(dir string) (uid, gid int, ok bool) {
	i, err := os.Lstat(dir)
	if err != nil || !i.IsDir() {
		return 0, 0, false
	}
	s, ok := i.Sys().(*syscall.Stat_t)
	if !ok {
		return 0, 0, false
	}
	return int(s.Uid), int(s.Gid), true
}
