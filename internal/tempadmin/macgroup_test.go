package tempadmin

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"
)

// macFalso responde como o id e o dseditgroup de um Mac.
type macFalso struct {
	contas  map[string]string
	membros []string
	aninha  string // é administrador por um grupo do domínio
	preso   bool   // aceita a mudança, e não muda
	mudo    string // o começo do pedido a que o dseditgroup não responde
	pediu   []string
}

func (m *macFalso) Run(_ context.Context, name string, args ...string) ([]byte, error) {
	linha := name + " " + strings.Join(args, " ")
	switch {
	case name == "/usr/bin/id":
		n, ok := m.contas[args[1]]
		if !ok {
			return nil, errors.New("id: " + args[1] + ": no such user")
		}
		return []byte(n + "\n"), nil
	case m.mudo != "" && strings.HasPrefix(linha, m.mudo):
		return nil, errors.New("sem resposta")
	case strings.HasPrefix(linha, "/usr/sbin/dseditgroup -o checkmember -m ") && args[4] == "admin":
		if m.contas[args[3]] == "" {
			return nil, errors.New("exit status 64")
		}
		if slices.Contains(m.membros, args[3]) || args[3] == m.aninha {
			return []byte("yes " + args[3] + " is a member of admin\n"), nil
		}
		return []byte("no " + args[3] + " is NOT a member of admin\n"), errors.New("exit status 67")
	}
	m.pediu = append(m.pediu, linha)
	conta := args[3]
	if m.contas[conta] == "" {
		return nil, errors.New("Record was not found.")
	}
	if !m.preso {
		m.membros = slices.DeleteFunc(m.membros, func(c string) bool { return c == conta })
		if args[2] == "-a" {
			m.membros = append(m.membros, conta)
		}
	}
	return nil, nil
}

func TestGrupoDoMac(t *testing.T) {
	m := &macFalso{contas: map[string]string{"ana.souza": "501", "rui.lima": "1702938475", "bia.reis": "2147483647", "root": "0", "Guest": "201", "_www": "70", "nobody": "4294967294"}, membros: []string{"root"}, aninha: "rui.lima"}
	g := macAdmins{run: m}
	for conta, quer := range map[string]string{"ana.souza": "", "rui.lima": "", "bia.reis": "", "root": "não é a conta de uma pessoa", "nobody": "não é a conta de uma pessoa", "Guest": "não é a conta de uma pessoa", "ninguem": "não existe neste Mac", `EXEMPLO\ana.souza`: "sem o domínio"} {
		id, refusal, err := g.Person(conta)
		if err != nil || (quer == "") != (id == conta) || (quer == "") != (refusal == "") || !strings.Contains(refusal, quer) {
			t.Errorf("%s: %q %q %v", conta, id, refusal, err)
		}
	}
	tem := func(conta string, quer bool) {
		t.Helper()
		if ok, err := g.Has(conta); err != nil || ok != quer {
			t.Errorf("%s no grupo: %v, quero %v: %v", conta, ok, quer, err)
		}
	}
	tem("ana.souza", false)
	tem("rui.lima", true) // pelo grupo do domínio
	for range 2 {
		if err := g.Add("ana.souza", time.Time{}); err != nil {
			t.Fatal(err)
		}
	}
	tem("ana.souza", true)
	for range 2 {
		if err := g.Remove("ana.souza"); err != nil {
			t.Fatal(err)
		}
	}
	tem("ana.souza", false)
	if want := []string{"/usr/sbin/dseditgroup -o edit -a ana.souza -t user admin", "/usr/sbin/dseditgroup -o edit -d ana.souza -t user admin"}; m.pediu[0] != want[0] || m.pediu[2] != want[1] || len(m.pediu) != 4 {
		t.Errorf("pediu: %q", m.pediu)
	}
	if err := g.Remove("saiu.da.empresa"); err != nil {
		t.Errorf("a conta apagada não prende o prazo: %v", err)
	}
	if err := g.Remove("rui.lima"); err == nil || !strings.Contains(err.Error(), "não mudou") {
		t.Errorf("continua administrador por outro grupo, e não disse: %v", err)
	}
	m.preso = true
	if err := g.Add("ana.souza", time.Time{}); err == nil || !strings.Contains(err.Error(), "não mudou") {
		t.Errorf("o macOS não mudou o grupo: %v", err)
	}
	for _, m.mudo = range []string{"/usr/sbin/dseditgroup -o checkmember", "/usr/sbin/dseditgroup"} {
		if _, err := g.Has("ana.souza"); err == nil {
			t.Error("sem resposta, e disse que sabe")
		}
		for nome, err := range map[string]error{"pôr": g.Add("ana.souza", time.Time{}), "tirar": g.Remove("ana.souza")} {
			if err == nil || !strings.Contains(err.Error(), "sem resposta") {
				t.Errorf("%s: %v", nome, err)
			}
		}
	}
}
