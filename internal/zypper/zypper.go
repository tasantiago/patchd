// Package zypper conversa com o gerenciador de pacotes do openSUSE e do SUSE (docs/linux.md): o comando sem perguntas e que espera a trava, a
// resposta em XML com os seus recados, e o que quer dizer cada código de saída. O que falta em cada computador e a instalação são com o
// internal/patch; o reparo, com o internal/quickfix. O código não depende do sistema em que compila, para ser testado em qualquer um.
package zypper

import (
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/tasantiago/patchd/internal/jobs"
	"github.com/tasantiago/patchd/internal/platform"
	"github.com/tasantiago/patchd/internal/texto"
)

const (
	Path = "/usr/bin/zypper"
	// Env abre o zypper com a variável que o faz esperar a trava.
	Env = "/usr/bin/env"
	// lockWait: quanto ele espera, em segundos, por quem está com ela. A loja de programas da área de trabalho a larga em cinco minutos parada.
	lockWait = "ZYPP_LOCK_TIMEOUT=330"

	busctl = "/usr/bin/busctl"
)

// Os códigos de saída que não são falha, e os que dizem qual é.
const (
	NoRepos      = 6   // nenhum repositório ligado
	Locked       = 7   // outro programa está instalando
	Reboot       = 102 // terminou, e pede reinício
	Restart      = 103 // terminou, e trocou o próprio zypper
	NotFound     = 104
	RepoSkipped  = 106 // terminou, sem um dos repositórios
	ScriptFailed = 107 // terminou, e o script de um pacote deu erro
)

// Args: os argumentos do Env para o zypper: sem perguntas, esperando a trava.
func Args(args ...string) []string {
	return append([]string{lockWait, Path, "--non-interactive"}, args...)
}

// Code: o código com que o comando saiu; -1: nem chegou a isso.
func Code(err error) int {
	var code interface{ ExitCode() int }
	switch {
	case err == nil:
		return 0
	case errors.As(err, &code):
		return code.ExitCode()
	}
	return -1
}

// Issue é um problema que um aviso corrige (Type "cve": o ID é o da CVE).
type Issue struct {
	Type string `xml:"type,attr"`
	ID   string `xml:"id,attr"`
}

// Update é um aviso (Kind "patch") ou um pacote com versão nova (Kind "package").
type Update struct {
	Kind     string `xml:"kind,attr"`
	Name     string `xml:"name,attr"`
	Edition  string `xml:"edition,attr"`
	Old      string `xml:"edition-old,attr"`
	Arch     string `xml:"arch,attr"`
	Category string `xml:"category,attr"`
	Severity string `xml:"severity,attr"`
	Issued   struct {
		Time string `xml:"time_t,attr"`
	} `xml:"issue-date"`
	Issues []Issue `xml:"issue-list>issue"`
}

type named struct {
	Name string `xml:"name,attr"`
}

// Reply: a resposta do zypper com --xmlout.
type Reply struct {
	Messages []struct {
		Type string `xml:"type,attr"`
		Text string `xml:",chardata"`
	} `xml:"message"`
	// As correções do próprio zypper vêm na primeira lista, e as outras esperam na segunda.
	Updates []Update `xml:"update-status>update-list>update"`
	Blocked []Update `xml:"update-status>blocked-update-list>update"`
	Found   []named  `xml:"search-result>solvable-list>solvable"`
	Locks   []struct {
		Name string `xml:"name"`
		Type string `xml:"type"`
	} `xml:"locks>lock"`
	Install []named `xml:"install-summary>to-install>solvable"`
	Remove  []named `xml:"install-summary>to-remove>solvable"`
	// Prompt: a pergunta que ele faria, com o conflito e as saídas dele.
	Prompt string `xml:"prompt>description"`
}

// Read lê a resposta em XML.
func Read(out []byte) (Reply, error) {
	var r Reply
	if len(strings.TrimSpace(string(out))) == 0 {
		return r, errors.New("o zypper não respondeu nada")
	}
	if err := xml.Unmarshal(out, &r); err != nil {
		return r, fmt.Errorf("a resposta do zypper não se lê: %w", err)
	}
	return r, nil
}

// ErrorText: o que o zypper disse que deu errado, numa linha.
func (r Reply) ErrorText() string {
	var out []string
	for _, m := range r.Messages {
		if m.Type == "error" {
			out = append(out, strings.Join(strings.Fields(m.Text), " "))
		}
	}
	return texto.Clip(strings.Join(out, " "), 300)
}

var owner = regexp.MustCompile(`locked by the application with pid ([0-9]+) \(([^)]*)\)`)

// Repo é um repositório que não respondeu, como o zypper o cita: [apelido|endereço].
type Repo struct{ Alias, URL string }

var (
	cited = regexp.MustCompile(`\[([^|\]\s][^|\]]*)\|([^\]]*)\]`)
	// distro: os que trazem os pacotes e as correções da própria distribuição. O nome que aparece na lista não serve: o instalador o escreve no idioma
	// do computador.
	distro = regexp.MustCompile(`(?i)(?:^|:)repo-(?:oss|update|sle-update|backports-update)\||^SUSE_|\|https?://[^/|]*\.suse\.com/|\|https?://[^/|]*opensuse\.org/(?:[^|]*/)?(?:update|repo/oss)(?:/|$)`)
)

// Skipped: os repositórios que ficaram de fora da resposta.
func (r Reply) Skipped() (out []Repo) {
	for _, m := range r.Messages {
		if m.Type != "error" {
			continue
		}
		for _, s := range cited.FindAllStringSubmatch(m.Text, -1) {
			if repo := (Repo{s[1], s[2]}); !slices.Contains(out, repo) {
				out = append(out, repo)
			}
		}
	}
	return out
}

// Distro: o repositório é da própria distribuição.
func (r Repo) Distro() bool { return distro.MatchString(r.Alias + "|" + r.URL) }

// Query roda uma consulta, com as listas que o computador já tem, e lê a resposta. O erro só vem quando ela não vale: um repositório de fora que não
// respondeu não é um; o da própria distribuição é, porque sem ele "nada falta" seria mentira.
func Query(ctx context.Context, run platform.Runner, args ...string) (Reply, error) {
	out, err := run.Run(ctx, Env, Args(append([]string{"--quiet", "--xmlout", "--no-refresh"}, args...)...)...)
	r, bad := Read(out)
	switch code := Code(err); {
	case code == Locked:
		return r, Busy(r.ErrorText() + " " + err.Error())
	case bad != nil && err != nil:
		return r, err
	case bad != nil:
		return r, bad
	case code == RepoSkipped:
		for _, repo := range r.Skipped() {
			if repo.Distro() {
				return r, fmt.Errorf("um repositório da própria distribuição não respondeu: %s", r.trouble())
			}
		}
	case code != 0 && code != NotFound:
		if text := r.ErrorText(); text != "" {
			return r, errors.New(text)
		}
		return r, err
	}
	return r, nil
}

// Busy: quem está com a trava, pela mensagem do zypper.
func Busy(text string) error {
	if m := owner.FindStringSubmatch(text); m != nil {
		return fmt.Errorf("%w: outro programa está usando o gerenciador de pacotes há mais de 5 minutos: %s (processo %s)", jobs.ErrRetry, m[2], m[1])
	}
	return fmt.Errorf("%w: outra instalação está em andamento neste computador há mais de 5 minutos", jobs.ErrRetry)
}

// Refresh renova as listas de todos os repositórios. dead: os que não responderam, com o motivo; as listas de antes deles continuam valendo.
func Refresh(run func(cmd ...string) ([]byte, error)) (dead, err error) {
	out, err := run(append([]string{Env}, Args("--quiet", "--xmlout", "refresh")...)...)
	if err == nil {
		return nil, nil
	}
	r, _ := Read(out)
	if Code(err) == Locked {
		return nil, Busy(r.ErrorText() + " " + err.Error())
	}
	why := r.trouble()
	if Code(err) == NoRepos {
		why = "nenhum repositório está ligado neste computador (no terminal, zypper lr mostra a lista)"
	}
	if why == "" {
		why = texto.Clip(strings.Join(strings.Fields(err.Error()), " "), 300)
	}
	return fmt.Errorf("as listas de pacotes não foram renovadas por inteiro, e pode faltar o que saiu agora: %s", why), nil
}

// AskPackageKit pede à loja de programas da área de trabalho que largue a trava, como o próprio zypper faz quando alguém o usa num terminal. Ela só
// larga se não estiver no meio de nada; sem ela no ar, nada acontece.
func AskPackageKit(ctx context.Context, run platform.Runner) {
	_, _ = run.Run(ctx, busctl, "--system", "--auto-start=no", "--timeout=5", "call", "org.freedesktop.PackageKit", "/org/freedesktop/PackageKit",
		"org.freedesktop.PackageKit", "SuggestDaemonQuit")
}

var (
	curlSays = regexp.MustCompile(`(?m)^\s*Error message:\s*(\S[^\n]*)$`)
	history  = regexp.MustCompile(`(?m)^ - (?:\[[^\]]*\] )?([^\n]+)$`)
)

// trouble: que repositórios não responderam, e por quê, numa frase:
//
//	[morto|http://repo.exemplo.invalid/programa] Failed to retrieve new repository metadata.
//	History:
//	 - [|] Error trying to read from 'http://repo.exemplo.invalid/programa'
//	 - Download (curl) error for 'http://repo.exemplo.invalid/programa/content':
//	   Error code: Connection failed
//	   Error message: Could not resolve host: repo.exemplo.invalid
func (r Reply) trouble() string {
	var out []string
	for _, m := range r.Messages {
		if m.Type != "error" {
			continue
		}
		at := cited.FindStringSubmatchIndex(m.Text)
		if at == nil {
			continue
		}
		text := m.Text[at[1]:]
		why, _, _ := strings.Cut(strings.TrimSpace(text), "\n")
		if l := history.FindAllStringSubmatch(text, -1); len(l) > 0 {
			why = l[len(l)-1][1]
		}
		if l := curlSays.FindAllStringSubmatch(text, -1); len(l) > 0 {
			why = l[len(l)-1][1]
		}
		if s := m.Text[at[2]:at[3]] + ": " + strings.TrimSpace(why); !slices.Contains(out, s) {
			out = append(out, s)
		}
	}
	return texto.Clip(strings.Join(out, "; "), 300)
}

// Outcome separa a falha do que só tem um recado: instalou e pede reinício, instalou com o script de um pacote reclamando, ou deixou de fora um
// repositório.
func Outcome(out string, err error) (note string, failed error) {
	switch code := Code(err); code {
	case 0, Reboot, Restart, RepoSkipped:
		return "", nil
	case ScriptFailed:
		return "o script de instalação de um dos pacotes deu erro (veja /var/log/zypp/history)", nil
	case Locked:
		return "", Busy(out + " " + err.Error())
	default:
		why, removes := Problem(out)
		switch {
		case len(removes) > 0:
			return "", fmt.Errorf("%w: para isso o zypper teria de tirar %s, e nada foi mudado (%s). Decida com quem usa o computador e, se for isso, faça pelo terminal", jobs.ErrRefused, strings.Join(removes, ", "), why)
		case why != "":
			return "", fmt.Errorf("o zypper não achou como fazer: %s", why)
		}
		return "", fmt.Errorf("zypper: %w", err)
	}
}

// Problem: por que o zypper não achou como fazer o pedido, na linha em que ele diz, e os pacotes que ele tiraria para conseguir, na primeira saída que
// oferece. O motivo vem na mesma linha ou, quando ele detalha, nas seguintes:
//
//	Problem: 1: the installed postfix-3.8.4-150600.3.3.1.x86_64 conflicts with 'exim' provided by the to be installed exim-4.98.2-bp156.5.1.x86_64
//	 Solution 1: deinstallation of postfix-3.8.4-150600.3.3.1.x86_64
//	 Solution 2: do not install exim-4.98.2-bp156.5.1.x86_64
//
//	Problem: 1: Detailed information:
//	- the installed postfix-3.11.7-160000.1.1.x86_64 conflicts with 'exim' provided by the to be installed exim-4.98.2-bp160.2.1.x86_64
func Problem(out string) (why string, removes []string) {
	first, detailed := true, false
	for line := range strings.Lines(out) {
		line = strings.TrimSpace(line)
		if rest, ok := strings.CutPrefix(line, "Problem: "); ok && why == "" {
			why = strings.TrimLeft(rest, "0123456789: ")
			if detailed = strings.HasPrefix(why, "Detailed information:"); detailed {
				why = ""
			}
			continue
		}
		if rest, ok := strings.CutPrefix(line, "- "); ok && detailed && why == "" {
			why = rest
		}
		if strings.HasPrefix(line, "Solution 2:") {
			first = false
		}
		if _, name, ok := strings.Cut(line, "deinstallation of "); ok && first {
			if m := nevra.FindStringSubmatch(name); m != nil {
				name = m[1]
			}
			removes = append(removes, name)
		}
	}
	return texto.Clip(why, 250), removes
}

// nevra: nome-versão-release.arquitetura.
var nevra = regexp.MustCompile(`^(.+)-[^-]+-[^-]+\.[a-z0-9_]+$`)

// Done: o resumo do que mudou ("2 packages to upgrade, 1 new."), do texto do zypper.
func Done(out string) string {
	for line := range strings.Lines(out) {
		line = strings.TrimSpace(line)
		if line == "Nothing to do." || count.MatchString(line) {
			return line
		}
	}
	return ""
}

var count = regexp.MustCompile(`^[0-9]+ (?:new )?packages? to [a-z ,0-9.]+$`)
