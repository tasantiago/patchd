package pkgstate

import (
	"bytes"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"

	"golang.org/x/sys/unix"
)

func kernelRelease() string {
	var u unix.Utsname
	if unix.Uname(&u) != nil {
		return ""
	}
	return unix.ByteSliceToString(u.Release[:])
}

// locks: os arquivos que quem instala trava. Uma trava some sozinha com o processo: o arquivo parado no disco não quer dizer nada.
var locks = map[string][]string{
	Dpkg: {"/var/lib/dpkg/lock-frontend", "/var/lib/dpkg/lock", "/var/cache/apt/archives/lock", "/var/lib/apt/lists/lock"},
	RPM:  {"/var/lib/rpm/.rpm.lock", "/usr/lib/sysimage/rpm/.rpm.lock"},
}

// pidFiles: o dnf 4 guarda o número do processo num arquivo.
var pidFiles = []string{"/var/lib/dnf/rpmdb_lock.pid", "/var/cache/dnf/metadata_lock.pid", "/var/cache/dnf/download_lock.pid"}

func lockHolder(manager string) *Busy {
	for _, p := range locks[manager] {
		if pid := whoLocks(p); pid > 0 {
			return process(pid)
		}
	}
	if manager == RPM {
		for _, p := range pidFiles {
			b, err := os.ReadFile(p) // #nosec G304 -- caminhos fixos
			if err != nil {
				continue
			}
			if pid, err := strconv.Atoi(strings.TrimSpace(string(b))); err == nil && pid > 0 && pid != os.Getpid() {
				if _, err := os.Stat("/proc/" + strconv.Itoa(pid)); err == nil {
					return process(pid)
				}
			}
		}
	}
	return nil
}

// whoLocks pergunta ao kernel quem travou o arquivo. Só pergunta: não trava nada.
func whoLocks(path string) int {
	f, err := os.OpenFile(path, os.O_RDWR, 0) // #nosec G304 -- caminhos fixos
	if err != nil {
		return 0
	}
	defer f.Close()
	lk := unix.Flock_t{Type: unix.F_WRLCK, Whence: 0}
	if unix.FcntlFlock(f.Fd(), unix.F_GETLK, &lk) != nil || lk.Type == unix.F_UNLCK {
		return 0
	}
	return int(lk.Pid)
}

func process(pid int) *Busy {
	b := &Busy{Name: "outro programa", PID: pid}
	dir := filepath.Join("/proc", strconv.Itoa(pid))
	if raw, err := os.ReadFile(filepath.Join(dir, "cmdline")); err == nil {
		if n := programName(strings.Split(string(bytes.TrimRight(raw, "\x00")), "\x00")); n != "" {
			b.Name = n
		}
	}
	stat, err1 := os.ReadFile(filepath.Join(dir, "stat"))
	up, err2 := os.ReadFile("/proc/uptime")
	if err1 == nil && err2 == nil {
		b.For = processAge(string(stat), string(up))
	}
	return b
}

func bootSpace() *Space {
	var root, boot syscall.Stat_t
	if syscall.Stat("/", &root) != nil || syscall.Stat("/boot", &boot) != nil || root.Dev == boot.Dev {
		return nil
	}
	var s unix.Statfs_t
	if unix.Statfs("/boot", &s) != nil || s.Blocks == 0 {
		return nil
	}
	size := uint64(s.Bsize) // #nosec G115 -- o tamanho do bloco é positivo
	return &Space{Free: s.Bavail * size, Total: s.Blocks * size}
}
