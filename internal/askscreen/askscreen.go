// Package askscreen mostra uma pergunta de Sim ou Não na tela de quem está logado, a partir do
// agente (root), no Linux e no macOS: o equivalente da caixa do Windows (WTSSendMessage, em
// internal/telaremota) para o pedido do suporte (docs/terminal.md, "Pelo Telegram, com a
// permissão do usuário"). "Não" é o padrão, e sem resposta no prazo a resposta é não.
//
//   - Linux: a sessão gráfica ativa e local do systemd-logind (/run/systemd/sessions), e o
//     zenity como o dono dela (runuser), com o DISPLAY, o Wayland e o D-Bus dessa sessão. Sem
//     zenity, não pergunta (o kdialog deixa o "Sim" como padrão: não serve).
//   - macOS: o dono do /dev/console e o osascript (display dialog) na sessão dele
//     (launchctl asuser + sudo -u).
//
// Os textos vão como argumentos, nunca por um shell; no osascript, escapados como texto do
// AppleScript; no zenity, sem marcação (--no-markup).
package askscreen

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/tasantiago/patchd/internal/platform"
)

// Wait: quanto a pergunta fica na tela.
const Wait = 60 * time.Second

// ErrNoUser: ninguém na tela (só a tela de login, ou só sessões remotas).
var ErrNoUser = errors.New("ninguém logado na tela da máquina: a pergunta precisa de alguém para responder")

// ErrNoDialog: a máquina não tem como mostrar a pergunta (Linux sem zenity).
var ErrNoDialog = errors.New("a máquina não tem o zenity (o programa que mostra a pergunta na tela): instale o pacote zenity")

// Asker faz a pergunta. Os campos são os caminhos do sistema; os testes os trocam.
type Asker struct {
	Run platform.Runner
	// Linux
	SessionsDir string   // /run/systemd/sessions
	RuntimeDir  string   // /run/user
	Runuser     []string // candidatos ao runuser
	Zenity      []string // candidatos ao zenity
	Exists      func(path string) bool
	HomeOf      func(uid string) string // a pasta pessoal (o .Xauthority do X11)
	// SessionX: o DISPLAY e o XAUTHORITY do ambiente dos processos do usuário (o SDDM e o LightDM
	// guardam o cookie do X11 fora dos lugares de sempre; no Wayland, o logind não sabe o DISPLAY do
	// XWayland, e o cookie dele tem um nome sorteado); "" se não achar.
	SessionX func(uid string) (display, xauthority string)
	// macOS
	ConsoleUser func(ctx context.Context) (string, error) // o dono do /dev/console
	UIDOf       func(user string) (string, error)
}

// New: o Asker com os caminhos de verdade.
func New() *Asker {
	return &Asker{
		Run:         platform.ExecRunner{Timeout: Wait + 15*time.Second},
		SessionsDir: "/run/systemd/sessions",
		RuntimeDir:  "/run/user",
		Runuser:     []string{"/usr/sbin/runuser", "/sbin/runuser", "/usr/bin/runuser"},
		Zenity:      []string{"/usr/bin/zenity", "/usr/local/bin/zenity"},
		Exists:      func(p string) bool { _, err := os.Stat(p); return err == nil },
		HomeOf:      homeOf,
		SessionX:    sessionX,
		ConsoleUser: consoleUser,
		UIDOf:       uidOf,
	}
}

// session: a sessão gráfica de quem está na tela.
type session struct {
	User, UID, Display, Type string
}

// linuxSession acha a sessão gráfica ativa e local nos arquivos do logind.
func linuxSession(dir string) (session, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return session{}, fmt.Errorf("ler as sessões do systemd-logind: %w", err)
	}
	var found []session
	for _, e := range entries {
		// Só os arquivos da sessão: o logind deixa ali também o FIFO <id>.ref de cada sessão,
		// e ler um FIFO trava até o logout.
		if !e.Type().IsRegular() || strings.Contains(e.Name(), ".") {
			continue
		}
		b, err := os.ReadFile(path.Join(dir, e.Name())) // #nosec G304 -- arquivos da pasta fixa do logind
		if err != nil {
			continue
		}
		kv := map[string]string{}
		sc := bufio.NewScanner(strings.NewReader(string(b)))
		for sc.Scan() {
			if k, v, ok := strings.Cut(sc.Text(), "="); ok {
				kv[k] = v
			}
		}
		if kv["CLASS"] != "user" || kv["ACTIVE"] != "1" || kv["REMOTE"] == "1" || kv["STATE"] == "closing" ||
			(kv["TYPE"] != "x11" && kv["TYPE"] != "wayland") || !validUser(kv["USER"]) || !validUID(kv["UID"]) {
			continue
		}
		found = append(found, session{User: kv["USER"], UID: kv["UID"], Display: kv["DISPLAY"], Type: kv["TYPE"]})
	}
	if len(found) == 0 {
		return session{}, ErrNoUser
	}
	// Mais de uma ativa (assentos diferentes): a de menor DISPLAY, de forma estável.
	slices.SortFunc(found, func(a, b session) int { return strings.Compare(a.Display+a.UID, b.Display+b.UID) })
	return found[0], nil
}

// validUser: o nome vai só como argumento (nunca por um shell); o do domínio pelo winbind
// (EXEMPLO\ana.souza) e pelo sssd (ana.souza@exemplo.local) vale.
func validUser(u string) bool {
	if u == "" || len(u) > 64 || strings.HasPrefix(u, "-") {
		return false
	}
	return !strings.ContainsFunc(u, func(r rune) bool { return r <= ' ' || r == '/' || r == 0x7f })
}

func validUID(s string) bool {
	n, err := strconv.ParseUint(s, 10, 32)
	return err == nil && n > 0 // root (0) não é "quem está na tela"
}

func validDisplay(d string) bool {
	if !strings.HasPrefix(d, ":") || len(d) > 12 {
		return false
	}
	return !strings.ContainsFunc(d[1:], func(r rune) bool { return (r < '0' || r > '9') && r != '.' })
}

func (a *Asker) first(paths []string) string {
	for _, p := range paths {
		if a.Exists(p) {
			return p
		}
	}
	return ""
}

// sessionArgs: os argumentos do runuser que rodam um programa como o dono da sessão, no ambiente dela.
func (a *Asker) sessionArgs(s session) []string {
	run := path.Join(a.RuntimeDir, s.UID)
	env := []string{"LC_ALL=C.UTF-8", "LANG=C.UTF-8", "XDG_RUNTIME_DIR=" + run, "DBUS_SESSION_BUS_ADDRESS=unix:path=" + path.Join(run, "bus")}
	display, found, cookie := s.Display, "", ""
	if a.SessionX != nil {
		found, cookie = a.SessionX(s.UID)
	}
	if !validDisplay(display) { // Wayland: o XWayland, para o que ainda fala X11
		if display = found; !validDisplay(display) {
			display = ":0"
		}
	}
	env = append(env, "DISPLAY="+display)
	if s.Type == "wayland" {
		for _, w := range []string{"wayland-0", "wayland-1"} {
			if a.Exists(path.Join(run, w)) {
				env = append(env, "WAYLAND_DISPLAY="+w)
				break
			}
		}
	}
	// O X11 precisa do cookie: o do ambiente da sessão, o do GDM, ou o .Xauthority da pasta
	// pessoal.
	var xauth []string
	if cookie != "" {
		xauth = append(xauth, cookie)
	}
	xauth = append(xauth, path.Join(run, "gdm", "Xauthority"))
	if home := a.HomeOf(s.UID); home != "" {
		xauth = append(xauth, path.Join(home, ".Xauthority"))
	}
	for _, x := range xauth {
		if a.Exists(x) {
			env = append(env, "XAUTHORITY="+x)
			break
		}
	}
	return append([]string{"-u", s.User, "--", "/usr/bin/env"}, env...)
}

// linuxCommand: o runuser com o zenity, no ambiente da sessão.
func (a *Asker) linuxCommand(s session, zenity, title, text string) []string {
	return append(a.sessionArgs(s), zenity, "--question", "--no-markup", "--default-cancel",
		"--title", title, "--text", text, "--ok-label", "Sim", "--cancel-label", "Não",
		"--timeout", strconv.Itoa(int(Wait/time.Second)), "--width", "460")
}

// zenityAnswer: a saída 0 do zenity é sim; 1 (Não ou janela fechada) e 5 (o prazo) são não
// de quem está na tela. A janela que nem abriu (sem acesso à tela, o runuser sem o usuário)
// também sai com 1, mas diz no stderr: aí é erro, não recusa, e ninguém é dado como quem
// recusou.
func zenityAnswer(err error) (bool, error) {
	if err == nil {
		return true, nil
	}
	var ee *exec.ExitError
	stderr := err.Error() // o runner põe o nome do programa na frente e o stderr no fim
	if i := strings.Index(stderr, "(stderr: "); i >= 0 {
		stderr = stderr[i:]
	}
	if errors.As(err, &ee) && (ee.ExitCode() == 1 || ee.ExitCode() == 5) &&
		!strings.Contains(stderr, "annot open display") && !strings.Contains(stderr, "runuser:") {
		return false, nil
	}
	return false, fmt.Errorf("a janela não abriu na tela: %w", err)
}

// darwinRefused: o "Não" é o botão de cancelar, e o osascript sai com erro -128 (User
// canceled). Qualquer outro erro é a pergunta que não apareceu.
func darwinRefused(err error) bool {
	var ee *exec.ExitError
	return errors.As(err, &ee) && strings.Contains(err.Error(), "(-128)")
}

// askLinux: a pergunta pelo zenity (zenityAnswer).
func (a *Asker) askLinux(ctx context.Context, title, text string) (bool, string, error) {
	s, err := linuxSession(a.SessionsDir)
	if err != nil {
		return false, "", err
	}
	zenity, runuser := a.first(a.Zenity), a.first(a.Runuser)
	switch {
	case zenity == "":
		return false, s.User, ErrNoDialog
	case runuser == "":
		return false, s.User, errors.New("a máquina não tem o runuser (util-linux)")
	}
	ctx, cancel := context.WithTimeout(ctx, Wait+10*time.Second)
	defer cancel()
	_, err = a.Run.Run(ctx, runuser, a.linuxCommand(s, zenity, title, text)...)
	ok, err := zenityAnswer(err)
	return ok, s.User, err
}

// xauthFromEnviron: o XAUTHORITY de um environ (as variáveis separadas por NUL), só caminho
// absoluto e sem caracteres de controle.
func xauthFromEnviron(b []byte) string {
	for _, kv := range strings.Split(string(b), "\x00") {
		v, ok := strings.CutPrefix(kv, "XAUTHORITY=")
		if !ok {
			continue
		}
		if !path.IsAbs(v) || len(v) > 4096 || strings.ContainsFunc(v, func(r rune) bool { return r < ' ' || r == 0x7f }) {
			return ""
		}
		return v
	}
	return ""
}

// displayFromEnviron: o DISPLAY de um environ, só o de uma tela deste computador.
func displayFromEnviron(b []byte) string {
	for _, kv := range strings.Split(string(b), "\x00") {
		if v, ok := strings.CutPrefix(kv, "DISPLAY="); ok && validDisplay(v) {
			return v
		}
	}
	return ""
}

// appleString: o texto como literal do AppleScript (aspas e barras escapadas; quebras de
// linha viram \n do próprio AppleScript).
func appleString(s string) string {
	r := strings.NewReplacer(`\`, `\\`, `"`, `\"`, "\r", "", "\n", `\n`, "\t", " ")
	return `"` + r.Replace(s) + `"`
}

// darwinScript: o display dialog com "Não" como padrão e como cancelar.
func darwinScript(title, text string) string {
	return fmt.Sprintf(`display dialog %s with title %s buttons {"Não", "Sim"} default button "Não" cancel button "Não" giving up after %d with icon caution`,
		appleString(text), appleString(title), int(Wait/time.Second))
}

// darwinAnswer: a saída do osascript diz o botão e se o prazo acabou.
func darwinAnswer(out string) bool {
	out = strings.TrimSpace(out)
	return strings.Contains(out, "button returned:Sim") && !strings.Contains(out, "gave up:true")
}

// askDarwin: a pergunta pelo osascript, na sessão do dono do /dev/console.
func (a *Asker) askDarwin(ctx context.Context, title, text string) (bool, string, error) {
	user, err := a.ConsoleUser(ctx)
	if err != nil {
		return false, "", err
	}
	if user == "" || user == "root" || user == "loginwindow" || !validUser(user) {
		return false, "", ErrNoUser
	}
	uid, err := a.UIDOf(user)
	if err != nil || !validUID(uid) {
		return false, user, fmt.Errorf("o usuário da tela (%s) sem UID: %v", user, err)
	}
	ctx, cancel := context.WithTimeout(ctx, Wait+10*time.Second)
	defer cancel()
	// LC_ALL também: o runner põe LC_ALL=C, que o sudo do macOS mantém e que vence o LANG; o
	// osascript leria o texto (os acentos, o "Não") como ASCII.
	out, err := a.Run.Run(ctx, "/bin/launchctl", "asuser", uid, "/usr/bin/sudo", "-u", user, "/usr/bin/env",
		"LC_ALL=en_US.UTF-8", "LANG=en_US.UTF-8", "/usr/bin/osascript", "-e", darwinScript(title, text))
	switch {
	case err != nil && darwinRefused(err):
		return false, user, nil
	case err != nil:
		return false, user, fmt.Errorf("a janela não abriu na tela: %w", err)
	}
	return darwinAnswer(string(out)), user, nil
}
