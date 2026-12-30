package localadmin

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/adminpw"
	"github.com/tasantiago/patchd/internal/jobs"
	"github.com/tasantiago/patchd/internal/protocol"
)

// saida é um comando que terminou com erro, como o *exec.ExitError.
type saida int

func (s saida) Error() string { return "exit status diferente de zero" }
func (s saida) ExitCode() int { return int(s) }

// linuxDeMentira responde como o useradd, o usermod, o chpasswd, o sudo e o conferidor do PAM, mexendo nos arquivos de uma pasta.
type linuxDeMentira struct {
	t        *testing.T
	raiz     string
	dominio  []string // contas que só o domínio conhece
	mandam   []string // grupos que dão o sudo
	senhas   map[string]string
	quebrado string // o programa que falha
	surdo    bool   // aceita a troca, e nada muda
	pamNao   bool   // o conferidor não aceita a senha
	semLer   bool   // o sudo não lê a pasta sudoers.d
	suse     bool   // o sudo pede a senha do root, e a regra vale para todos
	pediu    []string
}

func (l *linuxDeMentira) arquivo(nome string) string { return filepath.Join(l.raiz, "etc", nome) }

func (l *linuxDeMentira) le(nome string) string {
	b, err := os.ReadFile(l.arquivo(nome))
	if err != nil {
		l.t.Fatal(err)
	}
	return string(b)
}

func (l *linuxDeMentira) grava(nome, texto string) {
	l.t.Helper()
	if err := os.MkdirAll(filepath.Dir(l.arquivo(nome)), 0o755); err != nil {
		l.t.Fatal(err)
	}
	if err := os.WriteFile(l.arquivo(nome), []byte(texto), 0o600); err != nil {
		l.t.Fatal(err)
	}
}

func (l *linuxDeMentira) anota(nome string, args []string) error {
	linha := filepath.Base(nome) + " " + strings.Join(args, " ")
	l.pediu = append(l.pediu, linha)
	for _, s := range l.senhas {
		if s != "" && strings.Contains(linha, s) {
			l.t.Errorf("a senha está nos argumentos: %s", linha)
		}
	}
	if l.quebrado != "" && strings.HasPrefix(linha, l.quebrado) {
		return errors.New("exit status 1 (stderr: " + l.quebrado + ": não deu)")
	}
	return nil
}

// campo troca um campo da linha da conta.
func (l *linuxDeMentira) campo(arquivo, conta string, n int, valor string) {
	l.t.Helper()
	texto := ""
	for linha := range strings.Lines(l.le(arquivo)) {
		if f := strings.Split(strings.TrimSuffix(linha, "\n"), ":"); f[0] == conta {
			f[n] = valor
			linha = strings.Join(f, ":") + "\n"
		}
		texto += linha
	}
	l.grava(arquivo, texto)
}

// manda: o grupo, ou a regra só dela, dá o sudo à conta.
func (l *linuxDeMentira) manda(conta string) bool {
	for linha := range strings.Lines(l.le("group")) {
		f := strings.Split(strings.TrimSpace(linha), ":")
		if slices.Contains(l.mandam, f[0]) && slices.Contains(strings.Split(f[3], ","), conta) {
			return true
		}
	}
	b, _ := os.ReadFile(l.arquivo("sudoers.d/patchd-suporte"))
	return !l.semLer && strings.Contains(string(b), "\n"+conta+" ALL=(ALL:ALL) ALL\n")
}

func (l *linuxDeMentira) Run(_ context.Context, nome string, args ...string) ([]byte, error) {
	if err := l.anota(nome, args); err != nil {
		return nil, err
	}
	conta := args[len(args)-1]
	switch filepath.Base(nome) {
	case "getent":
		if slices.Contains(l.dominio, conta) {
			return []byte(conta + ":*:702938475:702938475::/home/" + conta + ":/bin/bash\n"), nil
		}
		return nil, saida(2)
	case "useradd":
		if strings.Contains(l.le("group"), "\n"+conta+":") && !slices.Contains(args, "-N") {
			return nil, errors.New("useradd: exit status 9 (stderr: useradd: group " + conta + " exists - if you want to add this user to that group, use -g.)")
		}
		uid := "1002"
		if i := slices.Index(args, "-u"); i >= 0 {
			uid = args[i+1]
		}
		l.grava("passwd", l.le("passwd")+conta+":x:"+uid+":"+uid+":Suporte de TI:/home/"+conta+":/bin/bash\n")
		l.grava("shadow", l.le("shadow")+conta+":!:20811:0:99999:7:::\n")
	case "usermod":
		if i := slices.Index([]string{"-s", "-e"}, args[0]); i >= 0 { // o terminal e a validade
			l.campo([]string{"passwd", "shadow"}[i], conta, []int{6, 7}[i], args[1])
			return nil, nil
		}
		texto := ""
		for linha := range strings.Lines(l.le("group")) {
			if f := strings.Split(strings.TrimSpace(linha), ":"); f[0] == args[1] {
				linha = strings.Join(f[:3], ":") + ":" + strings.Trim(f[3]+","+conta, ",") + "\n"
			}
			texto += linha
		}
		l.grava("group", texto)
	case "userdel":
		for _, nome := range []string{"passwd", "shadow"} {
			texto := ""
			for linha := range strings.Lines(l.le(nome)) {
				if !strings.HasPrefix(linha, conta+":") {
					texto += linha
				}
			}
			l.grava(nome, texto)
		}
	case "sudo":
		if l.suse {
			b, _ := os.ReadFile(l.arquivo("sudoers.d/patchd-suporte"))
			dela := ""
			if strings.Contains(string(b), "\nDefaults:"+conta+" !targetpw\n"+conta+" ALL=(ALL:ALL) ALL\n") {
				dela = ", !targetpw"
			}
			return []byte("Matching Defaults entries for " + conta + " on note:\n    env_reset, !insults, targetpw" + dela + "\n\nUser " + conta + " may run the following commands on note:\n    (ALL) ALL\n"), nil
		}
		if l.manda(conta) {
			return []byte("User " + conta + " may run the following commands on note:\n    (ALL : ALL) ALL\n"), nil
		}
		return []byte("User " + conta + " is not allowed to run sudo on note.\n"), nil
	default:
		l.t.Fatalf("comando inesperado: %s %q", nome, args)
	}
	return nil, nil
}

func (l *linuxDeMentira) entrada(_ context.Context, stdin, nome string, args ...string) (string, error) {
	if err := l.anota(nome, args); err != nil {
		return "uma linha\n" + l.quebrado + ": não deu\n", err
	}
	switch filepath.Base(nome) {
	case "chpasswd":
		conta, senha, ok := strings.Cut(strings.TrimSuffix(stdin, "\n"), ":")
		if !ok || !strings.HasSuffix(stdin, "\n") {
			l.t.Errorf("entrada do chpasswd: %q", stdin)
		}
		if l.surdo {
			return "", nil
		}
		l.senhas[conta] = senha
		texto := ""
		for linha := range strings.Lines(l.le("shadow")) {
			if f := strings.Split(strings.TrimSpace(linha), ":"); f[0] == conta {
				f[1] = "$y$j9T$" + string(rune('a'+len(l.pediu))) + "$resumo"
				linha = strings.Join(f, ":") + "\n"
			}
			texto += linha
		}
		l.grava("shadow", texto)
	case "unix_chkpwd":
		if len(args) != 2 || args[1] != "nonull" || !strings.HasSuffix(stdin, "\x00") {
			l.t.Errorf("conferidor: %q %q", args, stdin)
		}
		if l.pamNao || l.senhas[args[0]]+"\x00" != stdin {
			return "", saida(7)
		}
	case "sh":
		destino := args[len(args)-2]
		modo := map[bool]string{true: "0440", false: "0644"}[destino == supportRule] // o sudo exige; o polkit não é o root, e precisa ler
		if !slices.Equal(args, []string{"-c", writeScript, "sh", destino, modo}) {
			l.t.Errorf("sh: %q", args)
		}
		l.grava(strings.TrimPrefix(destino, "/etc/"), stdin)
	default:
		l.t.Fatalf("comando inesperado: %s %q", nome, args)
	}
	return "", nil
}

// novoLinux: o ana é uma pessoa, o rui já manda no computador e o www-data é do sistema. O root nasceu sem senha.
func novoLinux(t *testing.T, grupo string) (*linuxDeMentira, linuxSupport) {
	t.Helper()
	l := &linuxDeMentira{t: t, raiz: t.TempDir(), senhas: map[string]string{}, mandam: []string{grupo}}
	l.grava("passwd", "root:x:0:0:root:/root:/bin/bash\nwww-data:x:33:33::/var/www:/usr/sbin/nologin\nana:x:1000:1000:Ana:/home/ana:/bin/bash\nrui:x:1001:1001:Rui:/home/rui:/bin/bash\nnobody:x:65534:65534::/:/usr/sbin/nologin\n")
	l.grava("shadow", "root:!:20811:0:99999:7:::\nwww-data:*:20811:0:99999:7:::\nana:$y$ana:20811:0:99999:7:::\nrui:$y$rui:20811:0:99999:7:::\n")
	l.grava("group", "root:x:0:\n"+grupo+":x:27:rui\nana:x:1000:\n")
	l.grava("sudoers", "")
	for _, p := range []string{chpasswdPath, linuxSudo, linuxBash, "/usr/sbin/unix_chkpwd"} {
		l.grava(filepath.Join("..", p), "")
	}
	return l, linuxSupport{root: l.raiz, run: l, input: l.entrada, now: func() time.Time { return time.Date(2026, 12, 24, 12, 0, 0, 0, time.UTC) }}
}

func TestContaDeSuporteNoLinux(t *testing.T) {
	pw := adminpw.Generate()
	troca := func(s linuxSupport, conta string) (string, error) { return s.set(t.Context(), conta, pw, nil) }

	l, s := novoLinux(t, "sudo")
	if s.refusal() != "" {
		t.Fatalf("recusa: %q", s.refusal())
	}
	if d, err := troca(s, "suporte"); err != nil || d != "conta suporte criada, administradora" || l.senhas["suporte"] != pw || !l.manda("suporte") {
		t.Fatalf("criar: %q %v", d, err)
	}
	if quer := []string{"getent passwd suporte", "useradd -m -c Suporte de TI -s /bin/bash suporte", "usermod -aG sudo suporte", "sudo -n -l -U suporte", "chpasswd ", "unix_chkpwd suporte nonull"}; !slices.Equal(l.pediu, quer) {
		t.Errorf("os passos: %q", l.pediu)
	}
	l.pediu = nil
	if d, err := troca(s, "suporte"); err != nil || d != "senha de suporte trocada" || slices.ContainsFunc(l.pediu, func(p string) bool { return strings.HasPrefix(p, "user") }) {
		t.Errorf("de novo: %q %v %q", d, err, l.pediu)
	}
	if d, err := troca(s, "rui"); err != nil || d != "senha de rui trocada" || l.senhas["rui"] != pw {
		t.Errorf("assumir a que já manda: %q %v", d, err)
	}
	if d, err := troca(s, "root"); err != nil || d != "senha de root trocada" || l.senhas["root"] != pw {
		t.Errorf("o root sem senha: %q %v", d, err)
	}

	l, s = novoLinux(t, "wheel")
	if d, err := troca(s, "suporte"); err != nil || !slices.Contains(l.pediu, "usermod -aG wheel suporte") || slices.Contains(l.pediu, "usermod -aG sudo suporte") {
		t.Errorf("no Red Hat: %q %v %q", d, err, l.pediu)
	}
	l, s = novoLinux(t, "wheel")
	l.mandam = nil // o grupo existe, e não dá nada
	if d, err := troca(s, "suporte"); err != nil || !l.manda("suporte") || !strings.HasPrefix(l.le("sudoers.d/patchd-suporte"), "# patchd: ") {
		t.Errorf("com a regra só dela: %q %v", d, err)
	}
	l, s = novoLinux(t, "wheel")
	l.suse = true // a conta nova é administradora com a própria senha, e as outras continuam como eram
	if d, err := troca(s, "suporte"); err != nil || d != "conta suporte criada, administradora" || !strings.Contains(l.le("sudoers.d/patchd-suporte"), "\nDefaults:suporte !targetpw\nsuporte ALL=(ALL:ALL) ALL\n") {
		t.Errorf("no openSUSE: %q %v", d, err)
	}
	if d, err := troca(s, "suporte"); err != nil || d != "senha de suporte trocada" {
		t.Errorf("no openSUSE, de novo: %q %v", d, err)
	}
	l, s = novoLinux(t, "sudo")
	l.grava("group", l.le("group")+"suporte:x:1500:\n")
	if _, err := troca(s, "suporte"); err != nil || !slices.Contains(l.pediu, "useradd -m -c Suporte de TI -s /bin/bash -N suporte") {
		t.Errorf("com um grupo do mesmo nome: %v %q", err, l.pediu)
	}
}

func TestContaDeSuporteNoLinuxRecusa(t *testing.T) {
	pw := adminpw.Generate()
	for _, c := range []struct {
		nome, conta, diz string
		muda             func(*linuxDeMentira)
	}{
		{"a de uma pessoa", "ana", "não é administradora: pode ser de uma pessoa", nil},
		{"a do sistema", "www-data", "conta do sistema", nil},
		{"no openSUSE, a de qualquer um", "ana", "pede a senha do root", func(l *linuxDeMentira) { l.suse = true }},
		{"a nobody", "nobody", "fora do formato", nil},
		{"com espaço", "ana souza", "fora do formato", nil},
		{"a do domínio", "suporte", "não é deste computador", func(l *linuxDeMentira) { l.dominio = []string{"suporte"} }},
		{"sem o sudo, criar", "suporte", "não tem o sudo", func(l *linuxDeMentira) { _ = os.Remove(filepath.Join(l.raiz, linuxSudo)) }},
		{"sem o sudo, assumir", "rui", "não tem o sudo", func(l *linuxDeMentira) { _ = os.Remove(filepath.Join(l.raiz, linuxSudo)) }},
		{"o sudo não responde", "rui", "não deu para ver se a conta rui", func(l *linuxDeMentira) { l.quebrado = "sudo" }},
		{"sem as contas", "rui", "não deu para ler as contas", func(l *linuxDeMentira) { _ = os.Remove(l.arquivo("passwd")) }},
	} {
		l, s := novoLinux(t, "sudo")
		if c.muda != nil {
			c.muda(l)
		}
		_, err := s.set(t.Context(), c.conta, pw, nil)
		if !errors.Is(err, jobs.ErrRefused) || !strings.Contains(err.Error(), c.diz) {
			t.Errorf("%s: %v", c.nome, err)
		}
		if len(l.senhas) != 0 || slices.ContainsFunc(l.pediu, func(p string) bool { return strings.HasPrefix(p, "useradd") }) {
			t.Errorf("%s: mexeu em algo: %q", c.nome, l.pediu)
		}
	}
	_, s := novoLinux(t, "sudo")
	if _, err := s.set(t.Context(), "suporte", "Senha-escolhida-1", nil); !errors.Is(err, jobs.ErrRefused) {
		t.Errorf("senha escolhida por alguém: %v", err)
	}
	s.root = t.TempDir()
	if s.refusal() == "" {
		t.Error("um sistema sem o chpasswd não pode anunciar")
	}
}

// O que falhou de verdade é falha, e nada fica pela metade; o que já trocou não pode virar falha, ou a guarda diria que a de antes vale.
func TestContaDeSuporteNoLinuxQuandoFalha(t *testing.T) {
	pw := adminpw.Generate()
	falha := func(nome, conta, diz string, muda func(*linuxDeMentira)) *linuxDeMentira {
		t.Helper()
		l, s := novoLinux(t, "sudo")
		muda(l)
		if d, err := s.set(t.Context(), conta, pw, nil); err == nil || errors.Is(err, jobs.ErrRefused) || !strings.Contains(err.Error(), diz) || strings.Contains(err.Error(), pw) {
			t.Errorf("%s: %q %v", nome, d, err)
		}
		return l
	}
	falha("o useradd falha", "suporte", "a conta suporte não foi criada", func(l *linuxDeMentira) { l.quebrado = "useradd" })
	falha("o chpasswd falha", "rui", "a senha da conta rui não mudou: chpasswd: não deu", func(l *linuxDeMentira) { l.quebrado = "chpasswd" })
	falha("o chpasswd não troca", "rui", "não mudou, embora", func(l *linuxDeMentira) { l.surdo = true })
	for nome, muda := range map[string]func(*linuxDeMentira){
		"o usermod falha":            func(l *linuxDeMentira) { l.quebrado = "usermod" },
		"o sudo não lê a pasta":      func(l *linuxDeMentira) { l.mandam, l.semLer = nil, true },
		"a regra não pôde ser posta": func(l *linuxDeMentira) { l.mandam, l.quebrado = nil, "sh" },
	} {
		if l := falha(nome, "suporte", "", muda); strings.Contains(l.le("passwd"), "suporte") {
			t.Errorf("%s: a conta sem poder nenhum ficou no computador", nome)
		}
	}

	l, s := novoLinux(t, "sudo")
	l.pamNao = true
	if d, err := s.set(t.Context(), "rui", pw, nil); err != nil || !strings.Contains(d, "senha de rui trocada (o sistema trocou, mas a conferência não a aceitou") {
		t.Errorf("a conferência diz não: %q %v", d, err)
	}
	l, s = novoLinux(t, "sudo")
	l.quebrado = "unix_chkpwd" // o conferidor não rodou: não quer dizer nada
	if d, err := s.set(t.Context(), "rui", pw, nil); err != nil || d != "senha de rui trocada" {
		t.Errorf("sem o conferidor: %q %v", d, err)
	}
	for dia, vencida := range map[string]bool{"20811": true, "30000": false, "": false, "x": false} { // 20811 é 24/12/2026
		l, s = novoLinux(t, "sudo")
		l.grava("shadow", "rui:$y$rui:20000:0:99999:7::"+dia+":\n")
		if d, err := s.set(t.Context(), "rui", pw, nil); err != nil || strings.Contains(d, "vencida") != vencida {
			t.Errorf("vence em %q: %q %v", dia, d, err)
		}
	}
}

func TestNomeDaContaDeSuporteDoLinux(t *testing.T) {
	for nome, vale := range map[string]bool{"root": true, "suporte": true, "ti_2": true, "nobody": false, "daemon": false, "Suporte": false, "": false, "a": false, "-x": false, "a:b": false, "ana\n": false} {
		if protocol.ValidLinuxSupport(nome) != vale {
			t.Errorf("%q: %v", nome, !vale)
		}
	}
	if protocol.ValidMacSupport("root") {
		t.Error("no Mac, o root não é conta de suporte")
	}
}
