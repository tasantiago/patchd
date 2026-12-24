package tempadmin

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/jobs"
)

// linuxFalso responde pelo id, pelo sudo e pelo visudo, lendo as regras da pasta de mentira.
type linuxFalso struct {
	raiz     string
	contas   map[string]string // nome → número
	chefes   []string          // já mandam pelo sudo
	semPrazo bool              // o visudo não conhece o NOTAFTER
	recusa   bool              // o visudo não aceita nada
	surdo    bool              // o sudo não lê o sudoers.d
	mudo     bool
	suse     bool // o sudo pede a senha do root, e a regra vale para todos
	rodou    []string
}

// deFabrica: o que o "sudo -l" do openSUSE responde para qualquer conta.
const deFabrica = "Matching Defaults entries for %[1]s on vm:\n    secure_path=/usr/sbin\\:/usr/bin, always_set_home, env_reset, env_keep=\"LANG LC_ALL\", !insults, targetpw%[2]s\n\n" +
	"Runas and Command-specific defaults for %[1]s:\n    Defaults!/usr/sbin/visudo env_keep+=\"SUDO_EDITOR EDITOR VISUAL\"\n\nUser %[1]s may run the following commands on vm:\n    (ALL) ALL\n"

func (l *linuxFalso) Run(_ context.Context, name string, args ...string) ([]byte, error) {
	l.rodou = append(l.rodou, filepath.Base(name)+" "+strings.Join(args, " "))
	conta := args[len(args)-1]
	switch filepath.Base(name) {
	case "id":
		n, ok := l.contas[conta]
		if !ok {
			return nil, errors.New("id: no such user")
		}
		if args[0] == "-un" {
			return []byte(conta + "\n"), nil
		}
		return []byte(n + "\n"), nil
	case "visudo":
		b, _ := os.ReadFile(conta)
		if fi, err := os.Stat(conta); err != nil || fi.Mode().Perm() != 0o440 && os.PathSeparator == '/' || !strings.Contains(filepath.Base(conta), ".") {
			return nil, errors.New("o rascunho tem de ser 0440, e com ponto no nome")
		}
		if l.recusa || l.semPrazo && strings.Contains(string(b), "NOTAFTER") {
			return nil, errors.New("visudo: exit status 1 (stderr: syntax error)")
		}
		return []byte(conta + ": parsed OK\n"), nil
	case "sudo":
		if l.mudo {
			return nil, errors.New("sudo: unable to open audit system")
		}
		b, err := os.ReadFile(filepath.Join(l.raiz, "etc/sudoers.d", sudoPrefix+l.contas[conta]))
		if l.suse {
			dela := ""
			if strings.Contains(string(b), "\nDefaults:#"+l.contas[conta]+" !targetpw\n#"+l.contas[conta]+" ALL=(ALL:ALL) ") {
				dela = ", !targetpw"
			}
			return []byte(fmt.Sprintf(deFabrica, conta, dela)), nil
		}
		if slices.Contains(l.chefes, conta) || err == nil && !l.surdo {
			return []byte("User " + conta + " may run the following commands on vm:\n    (ALL : ALL) NOTAFTER=20261224153000Z ALL\n"), nil
		}
		return []byte("User " + conta + " is not allowed to run sudo on vm.\n"), errors.New("exit status 1")
	}
	return nil, errors.New("comando inesperado: " + name)
}

func pastas(t *testing.T, nomes ...string) string {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("as regras são gravadas só para leitura, e o Windows não troca um arquivo assim por outro")
	}
	raiz := t.TempDir()
	for _, n := range append([]string{"etc/sudoers.d", "usr/sbin"}, nomes...) {
		if err := os.MkdirAll(filepath.Join(raiz, n), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(raiz, "usr/sbin/visudo"), nil, 0o755); err != nil {
		t.Fatal(err)
	}
	return raiz
}

func le(t *testing.T, partes ...string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(partes...))
	if err != nil {
		return ""
	}
	return string(b)
}

func arquivos(t *testing.T, raiz string) (out []string) {
	t.Helper()
	_ = filepath.WalkDir(filepath.Join(raiz, "etc"), func(p string, d os.DirEntry, _ error) error {
		if !d.IsDir() {
			rel, _ := filepath.Rel(raiz, p)
			out = append(out, filepath.ToSlash(rel))
		}
		return nil
	})
	return out
}

func adminsDe(l *linuxFalso) linuxAdmins {
	s := Sudo{Root: l.raiz, Run: l}
	return linuxAdmins{run: l, system: func(op string, args ...string) error {
		return s.SystemCommand(context.Background(), append([]string{op}, args...))
	}}
}

func TestAdministradorPorTempoLimitadoNoLinux(t *testing.T) {
	const domingos = `EXEMPLO\rui.lima`
	l := &linuxFalso{raiz: pastas(t, "etc/polkit-1/rules.d"), contas: map[string]string{"ana": "1001", domingos: "702938475", "root": "0", "www-data": "33", "nobody": "65534", "chefe": "1000"}, chefes: []string{"chefe"}}
	g := adminsDe(l)
	for conta, quer := range map[string]string{"ana": "1001 ana", domingos: "702938475 " + domingos, "root": "", "www-data": "", "nobody": "", "ninguem": ""} {
		id, refusal, err := g.Person(conta)
		if err != nil || id != quer || (quer == "") != (refusal != "") {
			t.Errorf("%s: %q %q %v", conta, id, refusal, err)
		}
	}
	agora := time.Date(2026, 12, 24, 15, 0, 0, 0, time.UTC)
	k := newKeeper(g, t.TempDir(), func(string, ...any) {})
	k.now = func() time.Time { return agora }
	faz := func(conta string, minutos int, quer string) {
		t.Helper()
		d, err := k.Do(t.Context(), 7, jobs.TempAdminParams{Account: conta, Minutes: minutos})
		if err != nil {
			d = err.Error()
		}
		if !strings.Contains(d, quer) {
			t.Errorf("%s, %d min: %s; quero %s", conta, minutos, d, quer)
		}
	}
	faz("chefe", 30, "já é administrador deste computador, sem prazo")
	faz("ana", 30, "ana é administrador deste computador por 30 minutos")
	regra := le(t, l.raiz, "etc/sudoers.d/patchd-tempo-1001")
	if !strings.HasSuffix(regra, "\n#1001 ALL=(ALL:ALL) NOTAFTER=20261224153000Z ALL\n") || !strings.HasPrefix(regra, "# patchd: ana é administrador deste computador por tempo limitado, até 24/12/2026 15:30 UTC.\n") {
		t.Errorf("sudo:\n%s", regra)
	}
	if fi, err := os.Stat(filepath.Join(l.raiz, "etc/sudoers.d/patchd-tempo-1001")); err != nil || os.PathSeparator == '/' && fi.Mode().Perm() != 0o440 {
		t.Errorf("permissão: %v %v", fi, err)
	}
	if js := le(t, l.raiz, "etc/polkit-1/rules.d/49-patchd-tempo-1001.rules"); !strings.Contains(js, `subject.user == "ana" && Date.now() < 1798126200000`) || !strings.Contains(js, `return ["unix-user:1001"]`) {
		t.Errorf("polkit:\n%s", js)
	}
	// O prazo novo troca o da regra.
	agora = agora.Add(10 * time.Minute)
	faz("ana", 60, "ana continua administrador por 60 minutos")
	if r := le(t, l.raiz, "etc/sudoers.d/patchd-tempo-1001"); !strings.Contains(r, "NOTAFTER=20261224161000Z") {
		t.Errorf("prazo novo:\n%s", r)
	}
	// A conta do domínio, com barra no nome: a regra é pelo número, e o nome só vai onde tem aspas.
	if d, err := g.Add("702938475 "+domingos, agora), error(nil); d != nil || err != nil {
		t.Fatal(d)
	}
	if js := le(t, l.raiz, "etc/polkit-1/rules.d/49-patchd-tempo-702938475.rules"); !strings.Contains(js, `subject.user == "EXEMPLO\\rui.lima"`) {
		t.Errorf("polkit do domínio:\n%s", js)
	}
	if err := g.Remove("702938475 " + domingos); err != nil {
		t.Fatal(err)
	}
	agora = agora.Add(61 * time.Minute)
	k.Tick()
	if l := arquivos(t, l.raiz); len(l) != 0 {
		t.Errorf("sobrou: %q", l)
	}
	if err := g.Remove("1001 ana"); err != nil {
		t.Errorf("tirar o que já saiu: %v", err)
	}
}

// O que não dá certo não deixa nada para trás.
func TestRegraDoSudoQueNaoValeNaoFica(t *testing.T) {
	for nome, c := range map[string]struct {
		muda func(*linuxFalso)
		quer string
	}{
		"o visudo recusa":               {func(l *linuxFalso) { l.recusa = true }, "o sudo não aceita a regra"},
		"o sudo não lê a pasta":         {func(l *linuxFalso) { l.surdo = true }, "confira se o /etc/sudoers tem a linha @includedir"},
		"o sudo não responde":           {func(l *linuxFalso) { l.mudo = true }, "ver o que ana pode pelo sudo"},
		"sem o visudo":                  {func(l *linuxFalso) { _ = os.Remove(filepath.Join(l.raiz, "usr/sbin/visudo")) }, "falta o visudo"},
		"sem a pasta":                   {func(l *linuxFalso) { _ = os.Remove(filepath.Join(l.raiz, "etc/sudoers.d")) }, "não tem a pasta"},
		"um sudo que não sabe do prazo": {func(l *linuxFalso) { l.semPrazo = true }, ""},
	} {
		l := &linuxFalso{raiz: pastas(t, "etc/polkit-1/rules.d"), contas: map[string]string{"ana": "1001"}}
		c.muda(l)
		err := adminsDe(l).Add("1001 ana", time.Date(2026, 12, 24, 15, 0, 0, 0, time.UTC))
		if c.quer == "" {
			if r := le(t, l.raiz, "etc/sudoers.d/patchd-tempo-1001"); err != nil || !strings.HasSuffix(r, "\n#1001 ALL=(ALL:ALL) ALL\n") {
				t.Errorf("%s: %v\n%s", nome, err, r)
			}
			continue
		}
		if err == nil || !strings.Contains(err.Error(), c.quer) {
			t.Errorf("%s: %v", nome, err)
		}
		if l := arquivos(t, l.raiz); len(l) != 0 {
			t.Errorf("%s: sobrou %q", nome, l)
		}
	}
}

// No openSUSE, o "sudo -l" diz que qualquer conta pode tudo, mas o sudo pede a senha do root: a pessoa não é administradora ainda, e a
// regra dela precisa dizer que a senha é a própria.
func TestAdministradorPorTempoNoOpenSUSE(t *testing.T) {
	l := &linuxFalso{raiz: pastas(t, "etc/polkit-1/rules.d"), contas: map[string]string{"ana": "1001"}, suse: true}
	g := adminsDe(l)
	if ja, err := g.Has("1001 ana"); ja || err != nil {
		t.Fatalf("sem regra nenhuma: %v %v", ja, err)
	}
	if err := g.Add("1001 ana", time.Date(2026, 12, 24, 15, 0, 0, 0, time.UTC)); err != nil {
		t.Fatal(err)
	}
	if r := le(t, l.raiz, "etc/sudoers.d/patchd-tempo-1001"); !strings.HasSuffix(r, "\nDefaults:#1001 !targetpw\n#1001 ALL=(ALL:ALL) NOTAFTER=20261224150000Z ALL\n") {
		t.Errorf("a regra:\n%s", r)
	}
	if ja, err := g.Has("1001 ana"); !ja || err != nil {
		t.Errorf("com a regra: %v %v", ja, err)
	}
	if err := g.Remove("1001 ana"); err != nil {
		t.Fatal(err)
	}
	if ja, _ := g.Has("1001 ana"); ja {
		t.Error("continua depois de tirar")
	}
}

// O polkit do Ubuntu 22.04 não lê JavaScript: a lista de administradores repete os que já valiam, junta quem tem o prazo, e some com o último.
func TestPolkitAntigo(t *testing.T) {
	l := &linuxFalso{raiz: pastas(t, polkitList), contas: map[string]string{"ana": "1001", "rui": "1002"}}
	for n, texto := range map[string]string{"50-localauthority.conf": "[Configuration]\nAdminIdentities=unix-user:0\n", "51-ubuntu-admin.conf": "# x\n[Configuration]\nAdminIdentities=unix-group:sudo;unix-group:admin\n"} {
		if err := os.WriteFile(filepath.Join(l.raiz, polkitList, n), []byte(texto), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	g, ate := adminsDe(l), time.Date(2026, 12, 24, 15, 0, 0, 0, time.UTC)
	lista := func(quer string) {
		t.Helper()
		if s := le(t, l.raiz, polkitList, TimedList); (quer == "") != (s == "") || !strings.HasSuffix(s, quer) {
			t.Errorf("tem %q; quero %q", s, quer)
		}
	}
	for id, quer := range map[string]string{"1001 ana": "unix-user:1001"} {
		if err := g.Add(id, ate); err != nil {
			t.Fatal(err)
		}
		lista("AdminIdentities=unix-group:sudo;unix-group:admin;" + quer + "\n")
	}
	if err := g.Add("1002 rui", ate); err != nil {
		t.Fatal(err)
	}
	lista("AdminIdentities=unix-group:sudo;unix-group:admin;unix-user:1001;unix-user:1002\n")
	if err := g.Remove("1001 ana"); err != nil {
		t.Fatal(err)
	}
	lista("AdminIdentities=unix-group:sudo;unix-group:admin;unix-user:1002\n")
	if err := g.Remove("1002 rui"); err != nil {
		t.Fatal(err)
	}
	lista("")
}

func TestSubcomandoDoAdministradorPorTempo(t *testing.T) {
	s := Sudo{Root: pastas(t), Run: &linuxFalso{}}
	for _, args := range [][]string{nil, {"dar"}, {"dar", "0", "root", "1"}, {"dar", "999", "x", "1"}, {"dar", "1001", "", "1"}, {"dar", "1001", "a\nb", "1"}, {"dar", "1001", "ana", "amanhã"}, {"dar", "x", "ana", "1"},
		{"tirar", "1001", "mais"}, {"apagar", "1001"}, {"tirar", "../../x"}} {
		if err := s.SystemCommand(t.Context(), args); err == nil {
			t.Errorf("aceitou %q", args)
		}
	}
}

func TestQuemMandaPeloSudo(t *testing.T) {
	for linha, quer := range map[string]bool{"    (ALL : ALL) ALL": true, "    (ALL) ALL": true, "    (ALL) NOPASSWD: ALL": true, "    (ALL : ALL) NOTAFTER=20261224153000Z ALL": true, "    (root) ALL": true,
		"    (ALL : ALL) NOPASSWD: /usr/bin/apt": false, "    (root) /usr/bin/systemctl restart cups": false, "    (ana) ALL": false, "User ana is not allowed to run sudo on vm.": false} {
		if sudoAll.MatchString(linha) != quer {
			t.Errorf("%q", linha)
		}
	}
}
