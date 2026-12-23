package installomator

import (
	"bytes"
	"cmp"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

// Label é um rótulo do Installomator e o aplicativo que ele instala, como aparece no Mac.
type Label struct {
	ID, App string
	// WhileOpen: quem escreveu o rótulo diz que o programa pode ser trocado aberto (uma VPN que roda sempre).
	WhileOpen bool
}

var (
	labelLine = regexp.MustCompile(`^([a-z0-9_-]{1,64})(\||\))`)
	labelApp  = regexp.MustCompile(`(?m)^\s*appName="([^"$` + "`" + `]+)"`)
	labelName = regexp.MustCompile(`(?m)^\s*name="([^"$` + "`" + `]+)"`)
	labelType = regexp.MustCompile(`(?m)^\s*type="([^"]*)"`)
	labelNone = regexp.MustCompile(`(?m)^\s*blockingProcesses=\(\s*"?NONE"?\s*\)`)
)

// ReadLabels lê os rótulos do script do cache, conferido pelo SHA-256 (quem lê é o painel, para sugerir o rótulo de um programa).
func ReadLabels(dir string, s Script) ([]Label, error) {
	if _, err := Check(dir, s); err != nil {
		return nil, fmt.Errorf("o Installomator %s do cache: %w", s.Version, err)
	}
	b, err := os.ReadFile(filepath.Join(dir, FileName(s.SHA256))) // #nosec G304 -- nome = SHA-256 conferido
	if err != nil {
		return nil, err
	}
	return Labels(b), nil
}

// Labels tira do script os rótulos que dizem o nome do aplicativo. O script é um "case" do zsh, com um bloco por rótulo:
//
//	firefoxpkg|\
//	firefoxpkg-latest)
//	    name="Firefox"
//	    type="pkg"
//	    …
//	    ;;
//
// Nada é executado. Ficam de fora o rótulo cujo nome o script calcula na hora e o que só chama a ferramenta de atualização do
// fabricante, que o patchd não usa.
func Labels(script []byte) []Label {
	_, rest, ok := bytes.Cut(script, []byte("\ncase $label in\n"))
	if !ok {
		return nil
	}
	var out []Label
	var ids, body []string
	inside := false
	for line := range strings.Lines(string(rest)) {
		if !inside {
			if strings.HasPrefix(line, "*)") { // o fim da lista: o rótulo que não existe
				break
			}
			if m := labelLine.FindStringSubmatch(line); m != nil {
				ids, inside = append(ids, m[1]), m[2] == ")"
			}
			continue
		}
		if !strings.HasPrefix(strings.TrimSpace(line), ";;") {
			body = append(body, line)
			continue
		}
		if text := strings.Join(body, ""); appOf(text) != "" {
			for _, id := range ids {
				out = append(out, Label{ID: id, App: appOf(text), WhileOpen: labelNone.MatchString(text)})
			}
		}
		ids, body, inside = nil, nil, false
	}
	slices.SortFunc(out, func(x, y Label) int { return cmp.Compare(x.ID, y.ID) })
	return out
}

// appOf: o nome do aplicativo de um bloco; "" quando ele não serve.
func appOf(body string) string {
	if m := labelType.FindStringSubmatch(body); m != nil && m[1] == "updateronly" {
		return ""
	}
	m := labelApp.FindStringSubmatch(body)
	if m == nil {
		m = labelName.FindStringSubmatch(body)
	}
	if m == nil {
		return ""
	}
	return strings.TrimSpace(strings.TrimSuffix(m[1], ".app"))
}

// AppKey junta os nomes que são o mesmo no Mac: sem diferença de maiúsculas, e sem a marca de direção que o WhatsApp põe no dele.
func AppKey(name string) string {
	name = strings.Map(func(r rune) rune {
		if r == '\u200e' || r == '\u200f' {
			return -1
		}
		return r
	}, name)
	return strings.ToLower(strings.Join(strings.Fields(name), " "))
}

// ByApp junta os rótulos por aplicativo (AppKey), o mais provável primeiro: o que tem o nome do programa, e depois o mais curto.
// O Firefox tem nove: o comum, o ESR, um por idioma.
func ByApp(labels []Label) map[string][]string {
	out := map[string][]string{}
	for _, l := range labels {
		k := AppKey(l.App)
		out[k] = append(out[k], l.ID)
	}
	for k, ids := range out {
		plain := strings.Map(func(r rune) rune {
			if r >= 'a' && r <= 'z' || r >= '0' && r <= '9' {
				return r
			}
			return -1
		}, k)
		slices.SortFunc(ids, func(x, y string) int {
			return cmp.Or(-cmp.Compare(b2i(x == plain), b2i(y == plain)), cmp.Compare(len(x), len(y)), cmp.Compare(x, y))
		})
		out[k] = slices.Compact(ids)
	}
	return out
}

func b2i(b bool) int {
	if b {
		return 1
	}
	return 0
}
