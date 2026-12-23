// Package macsession conversa com a sessão gráfica das pessoas num Mac, a partir do agente (root): quais programas estão
// abertos, e fechá-los com educação. Tudo pelo osascript do próprio sistema, dentro da sessão (launchctl asuser), com
// chamadas que não passam pelas permissões de Automação nem de Acessibilidade (docs/macos.md). O código não depende do
// sistema em que compila, para ser testado em qualquer um.
package macsession

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/tasantiago/patchd/internal/platform"
	"github.com/tasantiago/patchd/internal/protocol"
)

const (
	launchctlPath = "/bin/launchctl"
	sudoPath      = "/usr/bin/sudo"
	osascriptPath = "/usr/bin/osascript"
	idPath        = "/usr/bin/id"
	openPath      = "/usr/bin/open"
)

// Session é a sessão gráfica de uma pessoa.
type Session struct {
	Account, UID string
	Active       bool // é a que está na tela; as outras ficaram abertas na troca rápida de usuário
}

// App é um programa aberto, dos que têm janela e ícone no Dock.
type App struct {
	ID   string `json:"id"` // o bundle: com.apple.TextEdit
	Name string `json:"name"`
	Path string `json:"path"`
	PID  int    `json:"pid"`
}

// Mac é o sistema; os testes trocam os dois.
type Mac struct {
	Run   platform.Runner
	Users func(ctx context.Context) ([]protocol.LoggedUser, error)
}

var (
	uidPattern     = regexp.MustCompile(`^[0-9]{1,10}$`)
	accountPattern = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9_.@+\\-]{0,254}$`)
	bundlePattern  = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,254}$`)
)

// Sessions lista as sessões gráficas abertas, a da tela primeiro. Vazia: só a tela de entrada.
func (m Mac) Sessions(ctx context.Context) ([]Session, error) {
	users, err := m.Users(ctx)
	if err != nil {
		return nil, err
	}
	var out []Session
	for _, u := range users {
		if u.Session != protocol.SessionConsole || !accountPattern.MatchString(u.Account) {
			continue
		}
		b, err := m.Run.Run(ctx, idPath, "-u", u.Account)
		if err != nil {
			return nil, fmt.Errorf("achar o número da conta %s: %w", u.Account, err)
		}
		uid := strings.TrimSpace(string(b))
		if !uidPattern.MatchString(uid) || uid == "0" {
			continue
		}
		s := Session{Account: u.Account, UID: uid, Active: u.Active}
		if s.Active {
			out = append([]Session{s}, out...)
		} else {
			out = append(out, s)
		}
	}
	return out, nil
}

// script roda um trecho de JavaScript (JXA) na sessão s e devolve o que ele escreveu.
func (m Mac) script(ctx context.Context, s Session, js string) (string, error) {
	if !uidPattern.MatchString(s.UID) {
		return "", errors.New("sessão sem o número da conta")
	}
	out, err := m.Run.Run(ctx, launchctlPath, "asuser", s.UID, sudoPath, "-u", "#"+s.UID, osascriptPath, "-l", "JavaScript", "-e", js)
	return strings.TrimSpace(string(out)), err
}

// appsScript lista os programas com ícone no Dock; com INSIDE, os que rodam de dentro desse aplicativo, com ícone ou sem. Com
// CLOSE, pede a cada um que feche, como o Encerrar do menu: quem tem algo por salvar pergunta à pessoa e continua aberto. O
// Finder não fecha.
const appsScript = `ObjC.import('AppKit');
const out = [], root = INSIDE.normalize();
for (const a of ObjC.unwrap($.NSWorkspace.sharedWorkspace.runningApplications)) {
	const id = ObjC.unwrap(a.bundleIdentifier) || '', path = a.bundleURL.isNil() ? '' : ObjC.unwrap(a.bundleURL.path);
	if (id === 'com.apple.finder') continue;
	if (root ? (path.normalize() + '/').indexOf(root + '/') !== 0 : a.activationPolicy != 0 || (ONLY.length && ONLY.indexOf(id) < 0)) continue;
	if (CLOSE) a.terminate;
	out.push({id: id, name: ObjC.unwrap(a.localizedName) || id, path: path, pid: a.processIdentifier});
}
JSON.stringify(out);`

func (m Mac) apps(ctx context.Context, s Session, ask bool, inside string, only []string) ([]App, error) {
	if only == nil {
		only = []string{}
	}
	for _, id := range only {
		if !bundlePattern.MatchString(id) {
			return nil, fmt.Errorf("identificador de programa fora do formato: %q", id)
		}
	}
	ids, err := json.Marshal(only)
	if err != nil {
		return nil, err
	}
	root, err := json.Marshal(inside)
	if err != nil {
		return nil, err
	}
	out, err := m.script(ctx, s, fmt.Sprintf("const ONLY = %s, INSIDE = %s, CLOSE = %t;\n%s", ids, root, ask, appsScript))
	if err != nil {
		return nil, fmt.Errorf("ver os programas abertos de %s: %w", s.Account, err)
	}
	var list []App
	if err := json.Unmarshal([]byte(out), &list); err != nil {
		return nil, fmt.Errorf("ver os programas abertos de %s: resposta que não entendi", s.Account)
	}
	return list, nil
}

// Apps: os programas abertos na sessão; com only, só os desses identificadores.
func (m Mac) Apps(ctx context.Context, s Session, only ...string) ([]App, error) {
	return m.apps(ctx, s, false, "", only)
}

// Quit pede aos programas da sessão que fechem e devolve a quem pediu; com only, só aos desses identificadores. Pedir não é
// fechar: quem chama confere com Apps.
func (m Mac) Quit(ctx context.Context, s Session, only ...string) ([]App, error) {
	return m.apps(ctx, s, true, "", only)
}

// Inside: o que está aberto e roda de dentro do aplicativo app (o caminho dele), também o que só tem ícone na barra de menus.
func (m Mac) Inside(ctx context.Context, s Session, app string) ([]App, error) {
	return m.apps(ctx, s, false, app, nil)
}

// QuitInside pede que feche a tudo o que roda de dentro do aplicativo app.
func (m Mac) QuitInside(ctx context.Context, s Session, app string) ([]App, error) {
	return m.apps(ctx, s, true, app, nil)
}

// O que CloseInside espera depois do pedido, e de quanto em quanto olha.
const (
	closing = time.Minute
	poll    = 2 * time.Second
)

// CloseInside pede que feche tudo o que roda de dentro do aplicativo app, nas sessões people, e espera um minuto. closed: as sessões em
// que ele estava aberto e fechou. still: o que recebeu o pedido e continua aberto, porque quem tem algo por salvar pergunta à pessoa e
// fica. Um serviço pode reabrir o programa; esse outro não tem nada por salvar, e não conta. sleep: falso se ctx acabou antes.
func (m Mac) CloseInside(ctx context.Context, people []Session, app string, sleep func(context.Context, time.Duration) bool) (closed []Session, still []App, err error) {
	asked := map[string][]App{}
	for _, s := range people {
		l, err := m.QuitInside(ctx, s, app)
		if err != nil {
			return closed, nil, err
		}
		if len(l) > 0 {
			asked[s.UID], closed = l, append(closed, s)
		}
	}
	for waited := time.Duration(0); ; waited += poll {
		var gone []Session
		still = nil
		for _, s := range people {
			if asked[s.UID] == nil {
				continue
			}
			l, err := m.Inside(ctx, s, app)
			if err != nil {
				return closed, nil, err
			}
			l = slices.DeleteFunc(l, func(a App) bool {
				return !slices.ContainsFunc(asked[s.UID], func(b App) bool { return a.PID == b.PID })
			})
			if len(l) == 0 {
				gone = append(gone, s)
			}
			still = append(still, l...)
		}
		if len(still) == 0 || waited >= closing {
			return gone, still, nil
		}
		if !sleep(ctx, poll) {
			return gone, nil, ctx.Err()
		}
	}
}

// Open abre o aplicativo app na sessão s, sem passá-lo à frente do que a pessoa está fazendo.
func (m Mac) Open(ctx context.Context, s Session, app string) error {
	if !uidPattern.MatchString(s.UID) {
		return errors.New("sessão sem o número da conta")
	}
	_, err := m.Run.Run(ctx, launchctlPath, "asuser", s.UID, sudoPath, "-u", "#"+s.UID, openPath, "-g", app)
	return err
}

// lockScript bloqueia a tela como o Bloquear Tela do menu Apple. A função é do próprio macOS e não pede permissão.
const lockScript = `ObjC.import('Foundation');
$.NSBundle.bundleWithPath('/System/Library/PrivateFrameworks/login.framework').load;
ObjC.bindFunction('SACLockScreenImmediate', ['int', []]);
$.SACLockScreenImmediate();`

// Lock bloqueia a tela da sessão. Pedir não é bloquear: quem chama confere com Locked.
func (m Mac) Lock(ctx context.Context, s Session) error {
	_, err := m.script(ctx, s, lockScript)
	return err
}

var lockedPattern = regexp.MustCompile(`<key>IOConsoleLocked</key>\s*<(true|false)/>`)

// Locked: a tela está bloqueada, ou na tela de entrada.
func (m Mac) Locked(ctx context.Context) (bool, error) {
	out, err := m.Run.Run(ctx, "/usr/sbin/ioreg", "-n", "Root", "-d1", "-a")
	if err != nil {
		return false, err
	}
	v := lockedPattern.FindSubmatch(out)
	if v == nil {
		return false, errors.New("o macOS não diz se a tela está bloqueada")
	}
	return string(v[1]) == "true", nil
}

// Names: "TextEdit e Pages", para dizer à pessoa e ao painel.
func Names(list []App) string {
	seen := map[string]bool{}
	var names []string
	for _, a := range list {
		if n := strings.TrimSpace(a.Name); n != "" && !seen[n] {
			seen[n] = true
			names = append(names, n)
		}
	}
	switch n := len(names); {
	case n == 0:
		return "um programa"
	case n == 1:
		return names[0]
	case n > 5:
		return strings.Join(names[:5], ", ") + fmt.Sprintf(" e mais %d", n-5)
	default:
		return strings.Join(names[:n-1], ", ") + " e " + names[n-1]
	}
}
