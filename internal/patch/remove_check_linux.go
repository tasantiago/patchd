package patch

import (
	"bufio"
	"strings"
)

// A conferência da remoção de pacote do Linux (remove_linux.go), separada da execução.

// aptRemovals: os pacotes que a simulação do apt-get remove tiraria ("Remv nome [versão]"),
// sem a arquitetura (nome:amd64).
func aptRemovals(out []byte) []string {
	var names []string
	sc := bufio.NewScanner(strings.NewReader(string(out)))
	for sc.Scan() {
		f := strings.Fields(sc.Text())
		if len(f) >= 2 && f[0] == "Remv" {
			name, _, _ := strings.Cut(f[1], ":")
			names = append(names, name)
		}
	}
	return names
}

// dpkgRemoveFormat: o que o dpkg-query diz do pacote, uma linha por registro (o pacote de
// mais de uma arquitetura, como libfoo:amd64 e libfoo:i386, vem em duas).
const dpkgRemoveFormat = "${db:Status-Abbrev}|${Essential}|${Priority}|${Version}\n"

// dpkgState: um registro do dpkg-query no dpkgRemoveFormat.
type dpkgState struct {
	Want, Status byte   // o estado desejado (i, h de retido, r, p, u) e o atual (i, n, c, U, F, H...)
	Essential    bool   // Essential: yes
	Priority     string // required e important seguram o sistema
	Version      string
}

// Installed: instalado por inteiro.
func (s dpkgState) Installed() bool { return s.Status == 'i' }

// Absent: não instalado (ou só a configuração ficou).
func (s dpkgState) Absent() bool { return s.Status == 'n' || s.Status == 'c' }

// dpkgStates lê a saída do dpkg-query no dpkgRemoveFormat.
func dpkgStates(out string) []dpkgState {
	var list []dpkgState
	for _, line := range strings.Split(out, "\n") {
		parts := strings.Split(line, "|")
		if len(parts) != 4 || len(parts[0]) < 2 {
			continue
		}
		list = append(list, dpkgState{Want: parts[0][0], Status: parts[0][1],
			Essential: strings.EqualFold(strings.TrimSpace(parts[1]), "yes"),
			Priority:  strings.ToLower(strings.TrimSpace(parts[2])), Version: strings.TrimSpace(parts[3])})
	}
	return list
}

// rpmRemoveFormat: a versão no formato do inventário ([época:]versão-release), uma linha por
// pacote instalado com o nome (o multilib, como gimp.x86_64 e gimp.i686, vem em duas).
const rpmRemoveFormat = "%{EPOCH}|%{VERSION}-%{RELEASE}|%{ARCH}\n"

// rpmVersions lê a saída do rpm -q no rpmRemoveFormat.
func rpmVersions(out string) []string {
	var list []string
	for _, line := range strings.Split(out, "\n") {
		parts := strings.Split(strings.TrimSpace(line), "|")
		if len(parts) != 3 {
			continue
		}
		evr := parts[1]
		if parts[0] != "" && parts[0] != "(none)" {
			evr = parts[0] + ":" + evr
		}
		list = append(list, evr)
	}
	return list
}

// sameName: o nome do job contra o do apt (sem a arquitetura).
func sameName(job, apt string) bool {
	name, _, _ := strings.Cut(job, ":")
	return name == apt
}
