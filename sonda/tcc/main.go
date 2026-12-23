// tcc: o que um serviço do root, sem nenhuma permissão concedida, consegue num Mac. Roda pelo launchd e escreve num arquivo.
package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

func main() {
	f, _ := os.Create(os.Args[1])
	defer f.Close()
	diz := func(nome string, err error, extra ...any) {
		if err != nil {
			fmt.Fprintf(f, "NAO  %s: %v %v\n", nome, err, extra)
		} else {
			fmt.Fprintf(f, "sim  %s %v\n", nome, extra)
		}
	}
	abre := func(p string) error {
		h, err := os.Open(p)
		if err == nil {
			_, err = h.Read(make([]byte, 16))
			h.Close()
		}
		return err
	}
	lista := func(p string) (int, error) { l, err := os.ReadDir(p); return len(l), err }
	diz("ler o TCC.db do sistema", abre("/Library/Application Support/com.apple.TCC/TCC.db"))
	for _, d := range []string{"Desktop", "Documents", "Downloads", "Library/Mail", "Library/Safari", "Library/Containers", "Library/Caches", "Library/Application Support"} {
		n, err := lista("/Users/runner/" + d)
		diz("listar ~/"+d, err, n)
	}
	n, err := lista("/Library/Caches")
	diz("listar /Library/Caches", err, n)
	for _, app := range os.Args[2:] {
		alvo := filepath.Join(app, "Contents", "patchd-teste")
		err := os.WriteFile(alvo, []byte("x"), 0o644)
		diz("escrever dentro de "+app, err)
		_ = os.Remove(alvo)
		novo := filepath.Join(filepath.Dir(app), ".patchd-teste-"+filepath.Base(app))
		err = os.Rename(app, novo)
		diz("mudar o nome de "+app, err)
		if err == nil {
			_ = os.Rename(novo, app)
		}
	}
	roda := func(nome string, args ...string) {
		out, err := exec.Command(nome, args...).CombinedOutput()
		diz(strings.Join(append([]string{filepath.Base(nome)}, args...), " "), err, strings.Join(strings.Fields(string(out)), " "))
	}
	roda("/usr/bin/id")
	roda("/usr/bin/dscl", ".", "-create", "/Users/_tcc_teste")
	roda("/usr/bin/dscl", ".", "-delete", "/Users/_tcc_teste")
	roda("/usr/sbin/sysadminctl", "-addUser", "tcc-teste", "-password", "Zk4w-9rTq-mmPL-22xy")
	roda("/usr/sbin/dseditgroup", "-o", "edit", "-a", "tcc-teste", "-t", "user", "admin")
	roda("/usr/sbin/sysadminctl", "-deleteUser", "tcc-teste")
	roda("/usr/bin/fdesetup", "status")
	roda("/usr/sbin/systemsetup", "-getremotelogin")
	roda("/usr/bin/defaults", "write", "/Library/Preferences/com.apple.patchd-teste", "x", "-int", "1")
	roda("/bin/rm", "-f", "/Library/Preferences/com.apple.patchd-teste.plist")
	roda("/usr/libexec/ApplicationFirewall/socketfilterfw", "--getglobalstate")
	roda("/usr/bin/log", "show", "--last", "1m", "--predicate", "process == \"nada\"", "--style", "compact")
	fmt.Fprintln(f, "FIM")
}
