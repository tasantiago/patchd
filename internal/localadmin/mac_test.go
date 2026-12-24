package localadmin

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/tasantiago/patchd/internal/adminpw"
	"github.com/tasantiago/patchd/internal/jobs"
	"github.com/tasantiago/patchd/internal/machinebox"
	"github.com/tasantiago/patchd/internal/protocol"
)

type conta struct {
	uid          string
	senha        string
	admin, token bool
}

// macFalso responde como o id, o dscl, o dseditgroup e o sysadminctl.
type macFalso struct {
	t        *testing.T
	contas   map[string]*conta
	naTela   []string
	surdo    bool   // aceita a troca, e nada muda
	quebrado string // o começo do comando que falha
	pediu    []string
}

func (m *macFalso) exec(_ context.Context, stdin, name string, args ...string) (string, error) {
	linha := name + " " + strings.Join(args, " ")
	m.pediu = append(m.pediu, linha)
	for _, c := range m.contas {
		if c.senha != "" && strings.Contains(linha, c.senha) {
			m.t.Errorf("a senha está nos argumentos: %s", linha)
		}
	}
	if m.quebrado != "" && strings.HasPrefix(linha+"|"+stdin, m.quebrado) {
		return "", errors.New("exit status 1")
	}
	switch {
	case name == macIDPath:
		if c := m.contas[args[1]]; c != nil {
			return c.uid + "\n", nil
		}
		return "id: " + args[1] + ": no such user\n", errors.New("exit status 1")
	case name == dsGroupPath:
		if m.contas[args[3]].admin {
			return "yes " + args[3] + " is a member of admin\n", nil
		}
		return "no " + args[3] + " is NOT a member of admin\n", errors.New("exit status 67")
	case name == sysadminPath:
		if stdin == "" || args[len(args)-1] != "-admin" || args[len(args)-2] != "-" {
			m.t.Errorf("criar: %q", args)
		}
		m.contas[args[1]] = &conta{uid: "502", senha: strings.TrimSuffix(stdin, "\n"), admin: true}
		return "2026-12-23 12:00:00.000 sysadminctl[1:2] Creating user record…\n", nil
	case strings.HasPrefix(linha, dsclPath+" . -read /Users/") && args[3] == "AuthenticationAuthority":
		c := m.contas[strings.TrimPrefix(args[2], "/Users/")]
		if c.token {
			return "AuthenticationAuthority: ;ShadowHash; ;SecureToken; ;Kerberosv5;\n", nil
		}
		return "AuthenticationAuthority: ;ShadowHash; ;Kerberosv5;\n", nil
	}
	if name == osascriptPath {
		return m.openDirectory(stdin, args)
	}
	const abre = "No entry for terminal type \"unknown\";\nusing dumb terminal settings.\n" // o texto do macOS 26, sem terminal
	pedido, ok := strings.CutSuffix(stdin, "\nquit\n")
	f := strings.Fields(pedido)
	if linha != dsclPath+" ." || !ok || len(f) < 3 {
		m.t.Fatalf("comando inesperado: %s (entrada %q)", linha, stdin)
	}
	c := m.contas[strings.TrimPrefix(f[1], "/Users/")]
	switch {
	case f[0] == "authonly" && c.senha == f[2]:
	case f[0] == "authonly":
		return abre + "Authentication for node /Local/Default failed. (-14090, eDSAuthFailed)\nGoodbye\n", nil
	case f[0] == "passwd" && len(f) == 4 && c.senha != f[2]:
		return abre + "<dscl_cmd> DS Error: -14090 (eDSAuthFailed)\npasswd: DS error: eDSAuthFailed\nGoodbye\n", nil
	case f[0] == "passwd" && len(f) == 3 && c.token:
		m.t.Error("tentou, sem a de antes, a senha de uma conta que abre o disco")
		return abre + "Permission denied. Please enter user's old password:<dscl_cmd> DS Error: -14090 (eDSAuthFailed)\npasswd: DS error: eDSAuthFailed\nGoodbye\n", nil
	case f[0] == "passwd":
		if !m.surdo {
			c.senha = f[len(f)-1]
		}
	}
	return abre + "Goodbye\n", nil
}

// openDirectory faz o que o script pede, com os valores que ele leva em JSON.
func (m *macFalso) openDirectory(script string, args []string) (string, error) {
	linha, resto, _ := strings.Cut(script, ";\n")
	var p struct{ Account, Old, Pw string }
	valores, ok := strings.CutPrefix(linha, "const P = ")
	if err := json.Unmarshal([]byte(valores), &p); !ok || err != nil || resto != odScript || !slices.Equal(args, []string{"-l", "JavaScript", "-"}) {
		m.t.Fatalf("o script mudou: %v %q %q", err, args, linha)
	}
	c := m.contas[p.Account]
	switch {
	case c == nil:
		return "sem a conta\n", nil
	case c.senha != p.Old:
		return "Credentials could not be verified, username or password is invalid.\n", nil
	case p.Pw != "" && !m.surdo:
		c.senha = p.Pw
	}
	return "feito\n", nil
}

func (m *macFalso) mac() macSupport {
	return macSupport{exec: m.exec, users: func(context.Context) (l []protocol.LoggedUser, err error) {
		if m.quebrado == "quem" {
			return nil, errors.New("sem resposta")
		}
		for _, c := range m.naTela {
			l = append(l, protocol.LoggedUser{Account: c})
		}
		return l, nil
	}}
}

func TestContaDeSuporteDoMac(t *testing.T) {
	nova, velha, incerta := adminpw.Generate(), adminpw.Generate(), adminpw.Generate()
	const deGente = `Suporte é "2026" 'dois' \ $x </script>`
	suporte := func(muda func(*conta)) map[string]*conta {
		c := &conta{uid: "501", senha: velha, admin: true}
		if muda != nil {
			muda(c)
		}
		return map[string]*conta{"suporte": c}
	}
	for nome, c := range map[string]struct {
		m      macFalso
		antes  []string
		diz    string // a resposta, ou o erro
		recusa bool
		troca  bool // a senha nova vale no fim
	}{
		"não existe: cria":                     {macFalso{contas: map[string]*conta{}}, nil, "conta suporte criada, administradora", false, true},
		"com a de antes":                       {macFalso{contas: suporte(nil)}, []string{velha}, "senha de suporte trocada", false, true},
		"com a de antes, e abre o disco":       {macFalso{contas: suporte(func(c *conta) { c.token = true })}, []string{velha}, "senha de suporte trocada", false, true},
		"a mais nova não valeu, a outra sim":   {macFalso{contas: suporte(func(c *conta) { c.token = true })}, []string{incerta, velha}, "senha de suporte trocada", false, true},
		"já existia, e o patchd assume":        {macFalso{contas: suporte(nil)}, nil, "o patchd assumiu a conta suporte", false, true},
		"alguém trocou à mão":                  {macFalso{contas: suporte(func(c *conta) { c.senha = "outra" })}, []string{velha}, "o patchd assumiu a conta suporte", false, true},
		"abre o disco, sem a de antes":         {macFalso{contas: suporte(func(c *conta) { c.token = true })}, nil, "abre o disco deste Mac", true, false},
		"abre o disco, e trocaram à mão":       {macFalso{contas: suporte(func(c *conta) { c.token, c.senha = true, "outra" })}, []string{velha}, "abre o disco deste Mac", true, false},
		"é de uma pessoa":                      {macFalso{contas: suporte(func(c *conta) { c.admin = false })}, nil, "não é administradora", true, false},
		"é do sistema":                         {macFalso{contas: suporte(func(c *conta) { c.uid = "78" })}, nil, "conta do sistema", true, false},
		"está na tela":                         {macFalso{contas: suporte(nil), naTela: []string{"ana.souza", "Suporte"}}, []string{velha}, "sessão aberta", true, false},
		"não sabe quem está na tela":           {macFalso{contas: suporte(nil), quebrado: "quem"}, []string{velha}, "sem resposta", true, false},
		"não leu a conta":                      {macFalso{contas: suporte(nil), quebrado: dsclPath + " . -read"}, nil, "não deu para ler a conta", true, false},
		"o macOS aceitou, e não mudou":         {macFalso{contas: suporte(nil), surdo: true}, []string{velha}, "não abre a conta suporte", false, false},
		"o macOS aceitou assumir, e não mudou": {macFalso{contas: suporte(nil), surdo: true}, nil, "não abre a conta suporte", false, false},
		"assume com a que uma pessoa escolheu": {macFalso{contas: suporte(func(c *conta) { c.token, c.senha = true, deGente })}, []string{incerta, deGente}, "senha de suporte trocada", false, true},
		"a que a pessoa escolheu não é esta":   {macFalso{contas: suporte(func(c *conta) { c.token, c.senha = true, "outra" })}, []string{deGente}, "abre o disco deste Mac", true, false},
		"o macOS aceitou a dela, e não mudou":  {macFalso{contas: suporte(func(c *conta) { c.senha = deGente }), surdo: true}, []string{deGente}, "não abre a conta suporte", false, false},
		"o OpenDirectory não roda":             {macFalso{contas: suporte(func(c *conta) { c.token, c.senha = true, deGente }), quebrado: osascriptPath}, []string{deGente}, "abre o disco deste Mac", true, false},
		"não criou":                            {macFalso{contas: map[string]*conta{}, quebrado: sysadminPath}, nil, "não foi criada", false, false},
	} {
		m := c.m
		m.t = t
		d, err := m.mac().set(t.Context(), "suporte", nova, c.antes)
		texto := d
		if err != nil {
			texto = err.Error()
		}
		if !strings.Contains(texto, c.diz) || (err == nil) != c.troca || errors.Is(err, jobs.ErrRefused) != c.recusa || strings.Contains(texto, nova) || strings.Contains(texto, velha) || strings.Contains(texto, deGente) {
			t.Errorf("%s: %q %v", nome, d, err)
		}
		if s := m.contas["suporte"]; c.troca != (s != nil && s.senha == nova) {
			t.Errorf("%s: a senha nova vale? %+v", nome, s)
		}
		if openDirectory := slices.Contains(m.pediu, osascriptPath+" -l JavaScript -"); openDirectory != slices.Contains(c.antes, deGente) {
			t.Errorf("%s: o OpenDirectory é só para a senha que uma pessoa escolheu: %q", nome, m.pediu)
		}
	}
	m := macFalso{t: t, contas: suporte(nil)}
	for nome, erra := range map[string]func() (string, error){
		"conta":        func() (string, error) { return m.mac().set(t.Context(), "Ana Souza", nova, nil) },
		"root":         func() (string, error) { return m.mac().set(t.Context(), "root", nova, nil) },
		"senha nova":   func() (string, error) { return m.mac().set(t.Context(), "suporte", "x y\nquit", nil) },
		"senha antiga": func() (string, error) { return m.mac().set(t.Context(), "suporte", nova, []string{"a\nb"}) },
	} {
		if _, err := erra(); !errors.Is(err, jobs.ErrRefused) || len(m.pediu) > 0 {
			t.Errorf("%s fora do formato: %v; pediu %q", nome, err, m.pediu)
		}
	}
	// Quem vem de fora do pacote só confere uma senha: o que não é do formato não chega ao dscl.
	for _, c := range [][2]string{{"Ana Souza", velha}, {"root", velha}, {"suporte", "x y\nquit"}} {
		if m.mac().valid(t.Context(), c[0], c[1]) == nil || len(m.pediu) > 0 {
			t.Errorf("%q fora do formato; pediu %q", c, m.pediu)
		}
	}
	if m.mac().valid(t.Context(), "suporte", velha) != nil || m.mac().valid(t.Context(), "suporte", nova) == nil {
		t.Error("a que vale não valeu, ou a outra valeu")
	}
}

// O pedido do Mac traz a conta e a senha de antes; o do Windows, nenhuma das duas. Um não serve para o outro.
func TestPedidoDoMac(t *testing.T) {
	priv, _ := machinebox.Generate()
	pub, _ := machinebox.Public(priv)
	fecha := func(proposito, pw string) string {
		b, _ := machinebox.Seal(pub, proposito, []byte(pw))
		return base64.StdEncoding.EncodeToString(b)
	}
	nova, velha := adminpw.Generate(), adminpw.Generate()
	var recebeu []string
	r := Runner{BoxKeyID: machinebox.KeyID(pub), Open: func(p string, s []byte) ([]byte, error) { return machinebox.Open(priv, p, s) }, Refusal: func() string { return "" },
		Set: func(pw string) (string, bool, error) {
			recebeu = append(recebeu, "windows")
			return "Administrador", false, nil
		},
		SetSupport: func(_ context.Context, account, pw string, old []string) (string, error) {
			recebeu = append(append(recebeu, account, pw), old...)
			return "feito", nil
		}}
	p := jobs.LocalAdminParams{Guard: 1, BoxKey: machinebox.KeyID(pub), New: fecha(adminpw.PurposeMachine, nova), Account: "suporte", Old: []string{fecha(adminpw.PurposeMachine, velha)}}
	if d, err := r.Run(t.Context(), 1, p); err != nil || d != "feito" || !slices.Equal(recebeu, []string{"suporte", nova, velha}) {
		t.Errorf("%q %v %q", d, err, recebeu)
	}
	recebeu = nil
	doWindows, aberta := p, p
	doWindows.Account, doWindows.Old = "", nil
	aberta.Old = []string{fecha(machinebox.PurposeBIOS, velha)}
	noWindows := r
	noWindows.SetSupport = nil
	for nome, f := range map[string]func() (string, error){
		"o do Windows, num Mac":            func() (string, error) { return r.Run(t.Context(), 1, doWindows) },
		"o do Mac, num Windows":            func() (string, error) { return noWindows.Run(t.Context(), 1, p) },
		"a de antes é de outra finalidade": func() (string, error) { return r.Run(t.Context(), 1, aberta) },
	} {
		if _, err := f(); !errors.Is(err, jobs.ErrRefused) || len(recebeu) > 0 {
			t.Errorf("%s: %v %q", nome, err, recebeu)
		}
	}
}

// O dscl sai com 0 mesmo quando falha: quem diz é o texto. E, quando a conta não nasce, a resposta traz a última linha do comando.
func TestOQueOMacOSResponde(t *testing.T) {
	for texto, falhou := range map[string]bool{
		"":        false,
		"Goodbye": false,
		"New Password: Permission denied. Please enter user's old password:": true,
		"<dscl_cmd> DS Error: -14090 (eDSAuthFailed)":                        true,
		"<dscl_cmd> DS Error: -14120 (eDSPermissionError)\nGoodbye":          true,
		"Authentication for node /Local/Default failed. (-14090)":            true,
	} {
		m := macSupport{exec: func(context.Context, string, string, ...string) (string, error) { return texto, nil }}
		if err := m.dscl(t.Context(), "x"); (err != nil) != falhou {
			t.Errorf("%q: %v", texto, err)
		}
	}
	m := macSupport{exec: func(_ context.Context, _, name string, _ ...string) (string, error) {
		if name == sysadminPath {
			return "Creating user record…\n### Error: -14120\n", nil
		}
		return "", errors.New("exit status 1")
	}}
	if _, err := m.set(t.Context(), "suporte", adminpw.Generate(), nil); err == nil || !strings.Contains(err.Error(), "não foi criada: ### Error: -14120") {
		t.Errorf("a conta não nasceu: %v", err)
	}
}

// O macOS confere a de hoje e recusa a troca: o motivo aparece, e a senha não.
func TestOpenDirectoryRecusa(t *testing.T) {
	const deGente = "senha da equipe"
	m := macSupport{exec: func(_ context.Context, stdin, name string, _ ...string) (string, error) {
		if name == osascriptPath && strings.Contains(stdin, `"pw":""`) {
			return "feito\n", nil
		}
		return "Password does not meet policy.\n", nil
	}}
	if !m.opens(t.Context(), "suporte", deGente) {
		t.Fatal("a de hoje vale")
	}
	if err := m.change(t.Context(), "suporte", deGente, adminpw.Generate()); err == nil || !strings.Contains(err.Error(), "does not meet policy") || strings.Contains(err.Error(), deGente) {
		t.Errorf("%v", err)
	}
	mac := macFalso{t: t, contas: map[string]*conta{"suporte": {uid: "501", senha: deGente, admin: true, token: true}}}
	inteiro := mac.mac()
	inteiro.exec = func(ctx context.Context, stdin, name string, args ...string) (string, error) {
		if name == osascriptPath {
			return m.exec(ctx, stdin, name)
		}
		return mac.exec(ctx, stdin, name, args...)
	}
	if d, err := inteiro.set(t.Context(), "suporte", adminpw.Generate(), []string{deGente}); err == nil || !strings.Contains(err.Error(), "does not meet policy") {
		t.Errorf("o motivo do macOS se perdeu: %q %v", d, err)
	}
}
