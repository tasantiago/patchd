package macsession

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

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

// Fechar com educação: pede em cada sessão, espera um minuto, e só conta quem recebeu o pedido.
func TestFecharDeDentro(t *testing.T) {
	const app = "/Applications/Leitor.app"
	pessoas := []Session{{"ana.souza", "501", true}, {"rui.lima", "502", false}}
	for _, c := range []struct {
		nome     string
		some     int    // em qual olhada o de rui.lima some; 0 nunca
		reabre   bool   // um serviço o reabre com outro número
		quebrado string // a sessão em que o pedido ou a olhada falha
		ainda    int
		falha    bool
		esperou  time.Duration
		fechou   []Session // onde abrir de novo depois
	}{
		{"fecham na hora", 1, false, "", 0, false, 0, pessoas},
		{"um demora", 4, false, "", 0, false, 6 * time.Second, pessoas},
		{"um não fecha", 0, false, "", 1, false, time.Minute, pessoas[:1]},
		{"reabre sozinho", 1, true, "", 0, false, 0, pessoas},
		{"o pedido não chega", 1, false, "502 true", 0, true, 0, pessoas[:1]},
		{"a olhada falha", 1, false, "502 false", 0, true, 0, pessoas},
		{"só um estava com ele aberto", 1, false, "501 nada", 0, false, 0, pessoas[1:]},
	} {
		olhadas, pediu, esperou := 0, 0, time.Duration(0)
		m := Mac{Run: comando(func(_ string, args []string) (string, error) {
			uid, js := args[1], args[len(args)-1]
			pede := strings.Contains(js, "CLOSE = true")
			if c.quebrado == fmt.Sprintf("%s %t", uid, pede) {
				return "", errors.New("falhou")
			}
			lista := []App{{"com.exemplo.leitor", "Leitor", app, 100}}
			if c.quebrado == uid+" nada" {
				if pede {
					pediu++
				}
				return "[]", nil
			}
			if uid == "502" {
				lista[0].PID = 200
			}
			if pede {
				pediu++
			} else if uid == "501" {
				lista = nil // o dela fecha na hora
			} else if olhadas++; c.some > 0 && olhadas >= c.some {
				if lista = nil; c.reabre {
					lista = []App{{"com.exemplo.leitor", "Leitor", app, 300}}
				}
			}
			b, err := json.Marshal(lista)
			return string(b), err
		})}
		fechou, ainda, err := m.CloseInside(t.Context(), pessoas, app, func(_ context.Context, d time.Duration) bool { esperou += d; return true })
		if len(ainda) != c.ainda || (err != nil) != c.falha || esperou != c.esperou || !c.falha && pediu != 2 {
			t.Errorf("%s: ainda %+v, erro %v, esperou %s, pediu %d", c.nome, ainda, err, esperou, pediu)
		}
		if !slices.Equal(fechou, c.fechou) {
			t.Errorf("%s: fechou em %+v", c.nome, fechou)
		}
	}

	ctx, cancela := context.WithCancel(t.Context())
	m := Mac{Run: comando(func(string, []string) (string, error) {
		return `[{"id":"x","name":"Leitor","path":"/Applications/Leitor.app","pid":7}]`, nil
	})}
	if fechou, ainda, err := m.CloseInside(ctx, pessoas, app, func(context.Context, time.Duration) bool { cancela(); return false }); !errors.Is(err, context.Canceled) || ainda != nil || fechou != nil {
		t.Errorf("o agente parou no meio: %+v %+v %v", fechou, ainda, err)
	}

	// Abrir de novo: na sessão da pessoa, com a conta dela, sem passar à frente do que ela faz.
	var comando1 string
	m.Run = comando(func(name string, args []string) (string, error) {
		comando1 = name + " " + strings.Join(args, "|")
		return "", nil
	})
	if err := m.Open(t.Context(), pessoas[1], app); err != nil || comando1 != "/bin/launchctl asuser|502|/usr/bin/sudo|-u|#502|/usr/bin/open|-g|"+app {
		t.Errorf("abrir: %q %v", comando1, err)
	}
	if comando1 = ""; m.Open(t.Context(), Session{Account: "x", UID: "501; rm"}, app) == nil || comando1 != "" {
		t.Errorf("sessão que não é uma: %q", comando1)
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
