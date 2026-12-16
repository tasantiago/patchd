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

// dpkgRemoveCheck lê "${db:Status-Abbrev}|${Essential}|${Priority}" do dpkg-query: instalado
// ("ii"), essencial, e a prioridade (required e important seguram o sistema).
func dpkgRemoveCheck(out string) (installed, essential bool, priority string) {
	parts := strings.Split(strings.TrimSpace(out), "|")
	if len(parts) != 3 {
		return false, false, ""
	}
	return strings.HasPrefix(parts[0], "ii"), strings.EqualFold(strings.TrimSpace(parts[1]), "yes"), strings.ToLower(strings.TrimSpace(parts[2]))
}

// sameName: o nome do job contra o do apt (sem a arquitetura).
func sameName(job, apt string) bool {
	name, _, _ := strings.Cut(job, ":")
	return name == apt
}
