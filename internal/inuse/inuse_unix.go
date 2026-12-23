//go:build !windows

package inuse

import (
	"os"
	"os/user"
	"path/filepath"
	"strings"
	"syscall"

	"golang.org/x/sys/unix"
)

// probe pergunta ao sistema se a conta pode gravar. Aqui um arquivo aberto não impede outro programa: só a marca conta.
func probe(f *File) { f.Denied = unix.Access(f.Path, unix.W_OK) != nil }

// unreachable: aqui a falta do servidor não se confunde com a do arquivo.
func unreachable(string) bool { return false }

// openHere: o LibreOffice desta conta está aberto? Então a marca dela é de agora, e não de quando ele fechou sozinho.
func openHere() []string {
	l, _ := filepath.Glob("/proc/[0-9]*/comm")
	for _, p := range l {
		b, err := os.ReadFile(p) // #nosec G304 -- o /proc do núcleo
		if err != nil || !strings.HasPrefix(string(b), "soffice.bin") {
			continue
		}
		if fi, err := os.Stat(p); err == nil {
			if st, ok := fi.Sys().(*syscall.Stat_t); ok && int(st.Uid) == os.Getuid() {
				return []string{"LibreOffice"}
			}
		}
	}
	return nil
}

func account() string {
	u, err := user.Current()
	if err != nil {
		return ""
	}
	return u.Username
}

// ownerOf: a marca do Office numa pasta de rede; de quem é, o servidor não conta aqui.
func ownerOf(string) (string, bool) { return "", false }
