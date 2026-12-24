// Comando da sonda: quais dos programas prontos o apt deste computador oferece.
package main

import (
	"fmt"
	"os/exec"
	"strings"

	"github.com/tasantiago/patchd/internal/thirdparty"
)

func main() {
	m, err := thirdparty.Default()
	if err != nil {
		panic(err)
	}
	tem := func(n string) bool {
		b, _ := exec.Command("/usr/bin/apt-cache", "policy", n).Output()
		return strings.Contains(string(b), "Candidate: ") && !strings.Contains(string(b), "Candidate: (none)")
	}
	var sim, nao []string
	for _, a := range m.LinuxApps() {
		l := a.Install.Linux
		ok := len(l.Apt) > 0
		for _, n := range l.Apt {
			algum := false
			for _, x := range strings.Split(n, "|") {
				algum = algum || tem(strings.TrimSpace(x))
			}
			ok = ok && algum
		}
		if ok {
			sim = append(sim, a.ID)
		} else {
			nao = append(nao, fmt.Sprintf("%s(apt=%v snap=%q flatpak=%q)", a.ID, l.Apt, l.Snap, l.Flatpak))
		}
	}
	fmt.Printf("FATO programas: %d pelo apt; %d não: %s\n", len(sim), len(nao), strings.Join(nao, " "))
}
