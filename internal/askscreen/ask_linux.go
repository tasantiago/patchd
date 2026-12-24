package askscreen

import (
	"context"
	"os"
	"os/user"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
)

// Ask mostra a pergunta na tela de quem está na sessão gráfica e devolve se a resposta foi
// Sim e quem estava lá.
func (a *Asker) Ask(ctx context.Context, title, text string) (bool, string, error) {
	return a.askLinux(ctx, title, text)
}

// Available diz se a máquina tem como perguntar (o zenity e o runuser).
func (a *Asker) Available() bool { return a.first(a.Zenity) != "" && a.first(a.Runuser) != "" }

// CanTell diz se a máquina tem como mostrar um recado.
func (a *Asker) CanTell() bool {
	return a.first(a.Runuser) != "" && a.first(slices.Concat(a.Zenity, a.Kdialog, a.Notify)) != ""
}

// homeOf: a pasta pessoal pelo /etc/passwd (contas locais; as do domínio, pelo NSS).
func homeOf(uid string) string {
	u, err := user.LookupId(uid)
	if err != nil {
		return ""
	}
	return u.HomeDir
}

func consoleUser(context.Context) (string, error) { return "", ErrNoUser }
func uidOf(string) (string, error)                { return "", ErrNoUser }

// sessionX: o DISPLAY e o XAUTHORITY do ambiente de um processo do usuário (o agente é root e lê o
// /proc/<pid>/environ), para o X11 do SDDM, do LightDM e afins, que guardam o cookie em
// /tmp/xauth_*, ~/.local/share/sddm ou /var/run/lightdm, e para o XWayland.
func sessionX(uid string) (display, xauthority string) {
	return procX("/proc", uid, func(p string) (uint32, bool) {
		fi, err := os.Stat(p)
		if err != nil {
			return 0, false
		}
		st, ok := fi.Sys().(*syscall.Stat_t)
		if !ok {
			return 0, false
		}
		return st.Uid, true
	})
}

// procX procura, entre os processos do uid, o primeiro com XAUTHORITY no ambiente que
// aponte para um arquivo que existe, e diz também o DISPLAY dele.
func procX(proc, uid string, owner func(path string) (uint32, bool)) (display, xauthority string) {
	want, err := strconv.ParseUint(uid, 10, 32)
	if err != nil {
		return "", ""
	}
	entries, err := os.ReadDir(proc)
	if err != nil {
		return "", ""
	}
	for _, e := range entries {
		if _, err := strconv.Atoi(e.Name()); err != nil {
			continue
		}
		dir := filepath.Join(proc, e.Name())
		if u, ok := owner(dir); !ok || uint64(u) != want {
			continue
		}
		b, err := os.ReadFile(filepath.Join(dir, "environ")) // #nosec G304 -- /proc/<pid>/environ
		if err != nil {
			continue
		}
		if x := xauthFromEnviron(b); x != "" {
			if _, err := os.Stat(x); err == nil { // #nosec G703 -- só confere se existe; o caminho (absoluto, sem controle) vai ao zenity que roda como o próprio usuário
				return displayFromEnviron(b), x
			}
		}
	}
	return "", ""
}

// Tell mostra um recado na tela de quem está na sessão gráfica, sem esperar que o fechem.
func (a *Asker) Tell(ctx context.Context, title, text string) (string, error) {
	return a.tellLinux(ctx, title, text)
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
