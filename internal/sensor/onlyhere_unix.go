//go:build !windows

package sensor

import (
	"os"
	"path/filepath"
	"runtime"
	"syscall"
)

// linuxSystem: o que uma instalação do Linux traz na raiz. O que não está aqui, alguém criou.
var linuxSystem = []string{"bin", "boot", "dev", "etc", "home", "lib", "lib32", "lib64", "libx32", "lost+found", "media", "mnt", "opt", "proc", "root", "run", "sbin", "snap", "srv", "sys", "tmp", "usr", "var",
	"bin.usr-is-merged", "lib.usr-is-merged", "sbin.usr-is-merged", "cdrom", "afs", "sysroot", "ostree", "swapfile", "swap.img", "nix"}

// macSystem: idem, no macOS.
var macSystem = []string{"applications", "library", "system", "users", "volumes", "bin", "sbin", "usr", "cores", "etc", "home", "opt", "private", "tmp", "var", "dev", "net", "network"}

// dataRoots: onde os dados de um servidor costumam ficar.
var dataRoots = []string{"/srv", "/var/www", "/var/lib/mysql", "/var/lib/postgresql", "/var/lib/pgsql", "/var/lib/docker/volumes"}

func roots() []Root {
	if runtime.GOOS == "darwin" {
		return []Root{{Path: "/Users/Shared", Whole: true}, {Path: "/", Skip: macSystem}}
	}
	out := []Root{{Path: "/", Skip: linuxSystem}}
	for _, p := range dataRoots {
		out = append(out, Root{Path: p, Whole: true})
	}
	return out
}

// otherDevice: path está em outro sistema de arquivos que base.
func otherDevice(path, base string) bool {
	dev := func(p string) (uint64, bool) {
		info, err := os.Lstat(filepath.Clean(p))
		if err != nil {
			return 0, false
		}
		st, ok := info.Sys().(*syscall.Stat_t)
		if !ok {
			return 0, false
		}
		return uint64(st.Dev), true // #nosec G115 -- o tipo de Dev muda com o sistema; só se compara
	}
	a, ok := dev(path)
	b, okb := dev(base)
	return ok && okb && a != b
}
