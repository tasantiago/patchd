package patch

import (
	"regexp"
	"slices"
	"strings"

	"github.com/tasantiago/patchd/internal/jobs"
)

const aptCachePath = "/usr/bin/apt-cache"

// splitAll junta todas as alternativas de todos os itens, sem repetir.
func splitAll(list []string) []string {
	var out []string
	for _, item := range list {
		for _, n := range jobs.Alternatives(item) {
			if !slices.Contains(out, n) {
				out = append(out, n)
			}
		}
	}
	return out
}

// choose fica com a primeira alternativa oferecida de cada item; missing: os itens de que nenhuma é.
func choose(list []string, offered func(string) bool) (want, missing []string) {
	for _, item := range list {
		alt := jobs.Alternatives(item)
		i := slices.IndexFunc(alt, offered)
		if i < 0 {
			missing = append(missing, strings.Join(alt, " ou "))
			continue
		}
		want = append(want, alt[i])
	}
	return want, missing
}

// aptCandidates lê o apt-cache policy: os pacotes que têm versão para instalar. O que não existe não aparece, e o que só outros citam vem com
// a candidata "(none)".
func aptCandidates(out string) map[string]bool {
	have := map[string]bool{}
	name := ""
	for line := range strings.Lines(out) {
		if n, ok := strings.CutSuffix(strings.TrimRight(line, "\n"), ":"); ok && !strings.HasPrefix(line, " ") {
			name = n
			continue
		}
		if v, ok := strings.CutPrefix(strings.TrimSpace(line), "Candidate:"); ok && name != "" {
			if v = strings.TrimSpace(v); v != "" && v != "(none)" {
				have[name] = true
			}
		}
	}
	return have
}

var remoteName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,99}$`)

func flatpakRemote(name string) bool { return remoteName.MatchString(name) }
