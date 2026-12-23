package macsession

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/tasantiago/patchd/internal/protocol"
)

type comando func(name string, args []string) (string, error)

func (c comando) Run(_ context.Context, name string, args ...string) ([]byte, error) {
	out, err := c(name, args)
	return []byte(out), err
}

func TestSessoes(t *testing.T) {
	m := Mac{Users: func(context.Context) ([]protocol.LoggedUser, error) {
		return []protocol.LoggedUser{{Account: "rui.lima", Session: protocol.SessionConsole}, {Account: "ana.souza", Session: protocol.SessionConsole, Active: true},
			{Account: "suporte", Session: protocol.SessionSSH, Active: true}, {Account: "-u", Session: protocol.SessionConsole, Active: true}, {Account: "root", Session: protocol.SessionConsole}}, nil
	}, Run: comando(func(name string, args []string) (string, error) {
		if name != "/usr/bin/id" {
			t.Fatalf("comando: %s %q", name, args)
		}
		return map[string]string{"ana.souza": "501\n", "rui.lima": "1702938475\n", "root": "0\n"}[args[1]], nil
	})}
	got, err := m.Sessions(t.Context())
	if want := []Session{{"ana.souza", "501", true}, {"rui.lima", "1702938475", false}}; err != nil || !slices.Equal(got, want) {
		t.Errorf("sessões: %+v %v", got, err)
	}
	m.Run = comando(func(string, []string) (string, error) { return "", errors.New("no such user") })
	if _, err := m.Sessions(t.Context()); err == nil {
		t.Error("não achou a conta, e não disse")
	}
}

func TestProgramasDaSessao(t *testing.T) {
	var js string
	resposta := `[{"id":"com.apple.TextEdit","name":"TextEdit","path":"/System/Applications/TextEdit.app","pid":12}]`
	m := Mac{Run: comando(func(name string, args []string) (string, error) {
		if name != "/bin/launchctl" || strings.Join(args[:len(args)-1], " ") != "asuser 501 /usr/bin/sudo -u #501 /usr/bin/osascript -l JavaScript -e" {
			t.Fatalf("comando: %s %q", name, args)
		}
		js = args[len(args)-1]
		return resposta, nil
	})}
	ana := Session{Account: "ana.souza", UID: "501"}
	l, err := m.Apps(t.Context(), ana)
	if err != nil || len(l) != 1 || l[0] != (App{"com.apple.TextEdit", "TextEdit", "/System/Applications/TextEdit.app", 12}) || !strings.HasPrefix(js, `const ONLY = [], INSIDE = "", CLOSE = false;`+"\n") {
		t.Errorf("listar: %+v %v\n%s", l, err, js)
	}
	if _, err := m.Quit(t.Context(), ana, "com.apple.TextEdit", "org.mozilla.firefox"); err != nil || !strings.HasPrefix(js, `const ONLY = ["com.apple.TextEdit","org.mozilla.firefox"], INSIDE = "", CLOSE = true;`) {
		t.Errorf("fechar: %v\n%s", err, js)
	}
	const app = `/Applications/Notas "</script>\ do Rui.app`
	if l, err := m.Inside(t.Context(), ana, app); err != nil || len(l) != 1 || !strings.HasPrefix(js, `const ONLY = [], INSIDE = "/Applications/Notas \"\u003c/script\u003e\\ do Rui.app", CLOSE = false;`) {
		t.Errorf("o que roda de dentro: %+v %v\n%s", l, err, js)
	}
	if _, err := m.QuitInside(t.Context(), ana, "/Applications/X.app"); err != nil || !strings.HasPrefix(js, `const ONLY = [], INSIDE = "/Applications/X.app", CLOSE = true;`) {
		t.Errorf("fechar o que roda de dentro: %v\n%s", err, js)
	}
	js = ""
	if _, err := m.Quit(t.Context(), ana, `x"]; $.exit(0); ["`); err == nil || js != "" {
		t.Errorf("identificador que não é um: %v %q", err, js)
	}
	if _, err := m.Apps(t.Context(), Session{Account: "x", UID: "501; rm"}); err == nil || js != "" {
		t.Errorf("sessão que não é uma: %v %q", err, js)
	}
	if resposta = "erro qualquer"; true {
		if _, err := m.Apps(t.Context(), ana); err == nil || !strings.Contains(err.Error(), "ana.souza") {
			t.Errorf("resposta estranha: %v", err)
		}
	}
}

func TestNomes(t *testing.T) {
	app := func(names ...string) (l []App) {
		for _, n := range names {
			l = append(l, App{Name: n})
		}
		return l
	}
	for quer, l := range map[string][]App{"um programa": app(""), "TextEdit": app("TextEdit", "TextEdit"), "TextEdit e Pages": app("TextEdit", "Pages"),
		"A, B e C": app("A", "B", "C"), "A, B, C, D, E e mais 2": app("A", "B", "C", "D", "E", "F", "G")} {
		if got := Names(l); got != quer {
			t.Errorf("%q, quero %q", got, quer)
		}
	}
}
